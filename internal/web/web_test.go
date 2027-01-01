package web

import (
	"context"
	"encoding/json"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/print-station/internal/config"
	"github.com/agentic-software-engineers/print-station/internal/fleet"
	"github.com/agentic-software-engineers/print-station/internal/library"
	"github.com/agentic-software-engineers/print-station/internal/library/librarytest"
	"github.com/agentic-software-engineers/print-station/internal/printer"
	"github.com/agentic-software-engineers/print-station/internal/printer/printertest"
	"github.com/agentic-software-engineers/print-station/internal/update"
)

const (
	password   = "a long password"
	accessCode = "12345678"
)

// makers know one printer, whose serial number is its address.
var makers = map[string]fleet.Maker{"bambu": {
	Name: "Bambu Lab",
	Find: func(_ context.Context, p config.Printer) (string, error) {
		if p.AccessCode != accessCode {
			return "", printer.ErrAccess
		}
		return p.Host, nil
	},
	Connect: func(config.Printer) printer.Printer {
		return printertest.New(map[string]string{"/vase.3mf": "no archive"})
	},
}}

// page is a server with one visitor, who keeps the cookies.
type page struct {
	t       *testing.T
	server  *Server
	handler http.Handler
	cookies map[string]string
	token   string
}

func open(t *testing.T, home string) *page {
	t.Helper()
	store, err := config.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	printers, err := fleet.Open(store, makers)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(printers.Close)
	server, err := New(store, printers, library.Open(home+"/files"), update.New("dev"))
	if err != nil {
		t.Fatal(err)
	}
	return &page{t: t, server: server, handler: server.Handler(), cookies: map[string]string{}}
}

// ask sends a request and gives the status and the body of the answer.
func (p *page) ask(method, path, body string) (int, string) {
	p.t.Helper()
	r := httptest.NewRequestWithContext(p.t.Context(), method, path, strings.NewReader(body))
	for name, value := range p.cookies {
		r.AddCookie(&http.Cookie{Name: name, Value: value}) //nolint:gosec // A cookie of a request has no flags.
	}
	if p.token != "" {
		r.Header.Set("Authorization", "Bearer "+p.token)
	}
	w := httptest.NewRecorder()
	p.handler.ServeHTTP(w, r)
	answer := w.Result()
	defer func() { _ = answer.Body.Close() }()
	for _, c := range answer.Cookies() {
		p.cookies[c.Name] = c.Value
	}
	return w.Code, w.Body.String()
}

func (p *page) want(method, path, body string, status int, part string) string {
	p.t.Helper()
	got, answer := p.ask(method, path, body)
	if got != status || !strings.Contains(answer, part) {
		p.t.Fatalf("%s %s = %d %s, want %d with %s", method, path, got, answer, status, part)
	}
	return answer
}

func (p *page) setUp() {
	p.t.Helper()
	p.want("POST", "/api/setup", `{"code":"`+p.server.SetupCode()+`","password":"`+password+`"}`, 200, "")
}

func TestTheSetupNeedsItsCodeAndHappensOnce(t *testing.T) {
	p := open(t, t.TempDir())
	code := p.server.SetupCode()

	p.want("POST", "/api/setup", `{"code":"WRONG","password":"`+password+`"}`, 403, "setup_code")
	p.want("POST", "/api/setup", `{"code":"`+code+`","password":"short"}`, 400, "password_short")
	p.want("GET", "/api/state", "", 200, `"ready":false`)
	p.setUp()
	p.want("GET", "/api/state", "", 200, `"ready":true`)
	p.want("GET", "/api/state", "", 200, `"signedIn":true`)
	p.want("POST", "/api/setup", `{"code":"`+code+`","password":"`+password+`"}`, 409, "setup_done")
	if again := p.server.SetupCode(); again != "" {
		t.Errorf("the setup code is still %q after the setup", again)
	}
}

func TestADeviceStaysSignedInAfterARestart(t *testing.T) {
	home := t.TempDir()
	first := open(t, home)
	first.setUp()

	second := open(t, home)
	second.cookies = first.cookies

	second.want("GET", "/api/printers", "", 200, `"printers":[]`)
	second.want("POST", "/api/logout", "", 200, "")
	second.want("GET", "/api/printers", "", 401, "sign_in")
}

func TestAChangedCookieIsNoSignIn(t *testing.T) {
	p := open(t, t.TempDir())
	p.setUp()
	until, signed, _ := strings.Cut(p.cookies[cookieName], ".")
	for _, value := range []string{"", ".", until, until + ".", until + "0." + signed, "." + signed} {
		p.cookies[cookieName] = value
		p.want("GET", "/api/printers", "", 401, "sign_in")
	}
}

func TestTheSignInStopsAfterTooManyTries(t *testing.T) {
	p := open(t, t.TempDir())
	p.setUp()
	p.want("POST", "/api/login", `{"password":"`+password+`"}`, 200, "")

	for range tries {
		p.want("POST", "/api/login", `{"password":"wrong"}`, 403, "password_wrong")
	}

	p.want("POST", "/api/login", `{"password":"`+password+`"}`, 403, "too_many")
}

func TestPrintersAreAddedAndRemovedWithoutShowingTheirCode(t *testing.T) {
	p := open(t, t.TempDir())
	p.setUp()

	p.want("POST", "/api/printers", `{"type":"bambu","name":"Büro","host":"192.0.2.1","accessCode":"wrong"}`, 403, "printer_access")
	p.want("GET", "/api/state", "", 200, `"makers":[{"type":"bambu","name":"Bambu Lab"}]`)
	p.want("POST", "/api/printers", `{"type":"other","name":"Mini","host":"192.0.2.1","accessCode":"12345678"}`, 400, "printer_maker")
	p.want("POST", "/api/printers", `{"type":"bambu","name":" ","host":"192.0.2.1","accessCode":"12345678"}`, 400, "printer_name")
	p.want("POST", "/api/printers", `{"type":"bambu","name":"Büro","host":"a b","accessCode":"12345678"}`, 400, "printer_host")
	p.want("POST", "/api/printers", `{"type":"bambu","name":"A\nB","host":"192.0.2.1","accessCode":"12345678"}`, 400, "printer_name")
	p.want("POST", "/api/printers", `{"type":"bambu","name":"Mini","host":"192.0.2.1","accessCode":"1234\r\n5678"}`, 400, "printer_code")
	p.want("POST", "/api/printers", `{"type":"bambu","name":"Mini","host":"192.0.2.1","accessCode":" "}`, 400, "printer_code")
	p.want("POST", "/api/printers", `{"type":"bambu","name":"Mini","host":"192.0.2.1","accessCode":"12345678"}`, 201, `"id":"mini"`)
	p.want("POST", "/api/printers", `{"type":"bambu","name":"Again","host":"192.0.2.1","accessCode":"12345678"}`, 201, `"id":"again"`)
	p.want("POST", "/api/printers", `{"type":"bambu","name":"Mini","host":"192.0.2.2","accessCode":"12345678"}`, 201, `"id":"mini-2"`)
	p.want("POST", "/api/printers", `{"type":"bambu","name":"Büro 1","host":"192.0.2.3","accessCode":"12345678"}`, 201, `"id":"buero-1"`)
	if list := p.want("GET", "/api/printers", "", 200, `"state":"idle"`); strings.Contains(list, accessCode) {
		t.Errorf("the list shows the access code: %s", list)
	}
	p.want("GET", "/api/printers/mini/camera", "", 200, "\xff\xd8")
	p.want("DELETE", "/api/printers/mini", "", 200, "")
	p.want("GET", "/api/printers/mini", "", 404, "printer_missing")
	p.want("GET", "/api/printers/mini/camera", "", 404, "printer_missing")
}

func TestTheTokenLooksButChangesNoSettings(t *testing.T) {
	p := open(t, t.TempDir())
	p.setUp()
	p.want("POST", "/api/printers", `{"type":"bambu","name":"Mini","host":"192.0.2.1","accessCode":"12345678"}`, 201, "")
	renew := func() string {
		var got struct{ Token string }
		if err := json.Unmarshal([]byte(p.want("POST", "/api/token", "", 201, "ps_")), &got); err != nil {
			t.Fatal(err)
		}
		return got.Token
	}
	p.want("GET", "/api/token", "", 200, `"exists":false`)
	old, token := renew(), renew()
	p.want("GET", "/api/token", "", 200, `"exists":true`)

	program := &page{t: t, server: p.server, handler: p.handler, cookies: map[string]string{}}
	program.want("GET", "/api/printers", "", 401, "sign_in")
	program.token = old
	program.want("GET", "/api/printers", "", 401, "sign_in")
	program.token = token
	program.want("GET", "/api/printers", "", 200, "mini")
	program.want("GET", "/api/printers/mini", "", 200, "mini")
	program.want("GET", "/api/printers/mini/camera", "", 200, "")
	program.want("POST", "/api/token", "", 401, "sign_in")
	program.want("POST", "/api/printers", `{}`, 401, "sign_in")
	program.want("DELETE", "/api/printers/mini", "", 401, "sign_in")
	program.want("DELETE", "/api/token", "", 401, "sign_in")

	p.want("DELETE", "/api/token", "", 200, "")
	p.want("GET", "/api/token", "", 200, `"exists":false`)
	program.want("GET", "/api/printers", "", 401, "sign_in")
	program.token = ""
	program.want("GET", "/api/printers", "", 401, "sign_in")
}

func TestAProgramBringsAndTakesAwayFiles(t *testing.T) {
	p := open(t, t.TempDir())
	p.want("POST", "/api/files?name=a.3mf", "", 401, "sign_in")
	p.setUp()
	token, hash := newToken()
	if err := p.server.store.Update(func(c *config.Config) error { c.Token = hash; return nil }); err != nil {
		t.Fatal(err)
	}
	p.cookies, p.token = map[string]string{}, token
	sliced := string(librarytest.Archive(t, map[string]string{"Metadata/plate_1.gcode": "G1 X1", "Metadata/plate_1.png": "\x89PNG\r\n\x1a\n"}))

	p.want("POST", "/api/files?name=a.3mf", "no archive", 400, "file_not_sliced")
	var file library.File
	if err := json.Unmarshal([]byte(p.want("POST", "/api/files?name=Little_dragon.3mf", sliced, 201, "Little dragon")), &file); err != nil {
		t.Fatal(err)
	}
	at := "/api/files/" + file.ID
	p.want("GET", "/api/files", "", 200, file.ID)
	p.want("GET", at+"/plates/1/gcode", "", 200, "G1 X1")
	p.want("GET", at+"/plates/1/picture", "", 200, "PNG")
	p.want("GET", at+"/plates/1/filaments", "", 200, `{"filaments":[]}`)
	p.want("GET", at+"/plates/2/gcode", "", 404, "file_missing")
	p.want("GET", at+"/plates/x/picture", "", 404, "file_picture")
	p.want("DELETE", at, "", 200, "")
	p.want("GET", "/api/files", "", 200, `"files":[]`)
}

func TestOnlyAPersonStartsAPrint(t *testing.T) {
	p := open(t, t.TempDir())
	p.setUp()
	p.want("POST", "/api/printers", `{"type":"bambu","name":"Mini","host":"192.0.2.1","accessCode":"12345678"}`, 201, "")
	token, hash := newToken()
	if err := p.server.store.Update(func(c *config.Config) error { c.Token = hash; return nil }); err != nil {
		t.Fatal(err)
	}
	var file library.File
	sliced := string(librarytest.Archive(t, map[string]string{"Metadata/plate_1.gcode": "G1 X1"}))
	if err := json.Unmarshal([]byte(p.want("POST", "/api/files?name=a.3mf", sliced, 201, "")), &file); err != nil {
		t.Fatal(err)
	}
	program := &page{t: t, server: p.server, handler: p.handler, cookies: map[string]string{}, token: token}
	job := `{"file":"` + file.ID + `","plate":1}`

	program.want("GET", "/api/printers/mini/files", "", 200, `"name":"vase"`)
	program.want("POST", "/api/printers/mini/files", `{"path":"/vase.3mf"}`, 400, "file_not_sliced")
	program.want("GET", "/api/printers/mini/files/content?path=/vase.3mf", "", 200, "no archive")
	program.want("GET", "/api/printers/mini/files/content?path=/other.3mf", "", 404, "stored_missing")
	program.want("GET", "/api/printers/mini/space", "", 200, `{"free":5000000}`)
	program.want("GET", "/api/settings", "", 401, "sign_in")
	p.want("GET", "/api/settings", "", 200, `{"heatOne":false}`)
	p.want("PUT", "/api/settings", `{"heatOne":true}`, 200, "")
	p.want("GET", "/api/settings", "", 200, `{"heatOne":true}`)
	program.want("POST", "/api/printers/mini/light", `{"on":true}`, 400, "printer_light")
	program.want("GET", "/api/prints", "", 200, `{"prints":[]}`)
	program.want("POST", "/api/printers/mini/send", job, 200, "")
	program.want("GET", "/api/printers/mini", "", 200, `"state":"idle"`)
	program.want("POST", "/api/printers/mini/print", job, 401, "sign_in")
	program.want("POST", "/api/printers/mini/stop", "", 400, "printer_action")
	p.want("POST", "/api/printers/mini/print", job, 200, "")
	p.want("POST", "/api/printers/mini/print", job, 409, "printer_busy")
	program.want("DELETE", "/api/printers/mini/files?path=/vase.3mf", "", 409, "printer_busy")
	program.want("POST", "/api/printers/mini/pause", "", 200, "")
	program.want("POST", "/api/printers/mini/resume", "", 401, "sign_in")
	p.want("POST", "/api/printers/mini/resume", "", 200, "")
	program.want("POST", "/api/printers/mini/stop", "", 200, "")
	p.want("GET", "/api/printers/mini", "", 200, `"state":"failed"`)
	program.want("DELETE", "/api/printers/mini/files?path=/vase.3mf", "", 200, "")
	if list := p.want("GET", "/api/printers/mini/files", "", 200, ""); strings.Contains(list, "/vase.3mf") {
		t.Errorf("the deleted file is still in the list: %s", list)
	}
}

func TestOnlyAPersonSkipsAPiece(t *testing.T) {
	p := open(t, t.TempDir())
	p.setUp()
	p.want("POST", "/api/printers", `{"type":"bambu","name":"Mini","host":"192.0.2.1","accessCode":"12345678"}`, 201, "")
	token, hash := newToken()
	if err := p.server.store.Update(func(c *config.Config) error { c.Token = hash; return nil }); err != nil {
		t.Fatal(err)
	}
	var file library.File
	if err := json.Unmarshal([]byte(p.want("POST", "/api/files?name=a.3mf", string(librarytest.Pieces(t, 7, 300)), 201, "")), &file); err != nil {
		t.Fatal(err)
	}
	program := &page{t: t, server: p.server, handler: p.handler, cookies: map[string]string{}, token: token}

	p.want("GET", "/api/printers/mini/pieces", "", 400, "printer_action")
	p.want("POST", "/api/printers/mini/print", `{"file":"`+file.ID+`","plate":1}`, 200, "")
	p.want("GET", "/api/printers", "", 200, `"skippable":true`)
	p.want("GET", "/api/printers/mini/pieces", "", 200, `"pieces":[7,300],"width":4,"height":1,"runs":[7,1,0,1,300,1,0,1],"skipped":[]`)
	program.want("GET", "/api/printers/mini/pieces", "", 401, "sign_in")
	program.want("POST", "/api/printers/mini/skip", `{"piece":7}`, 401, "sign_in")
	p.want("POST", "/api/printers/mini/skip", `{"piece":8}`, 404, "piece_missing")
	p.want("POST", "/api/printers/mini/skip", `{"piece":7}`, 200, "")
	p.want("GET", "/api/printers/mini/pieces", "", 200, `"skipped":[7]`)
	p.want("POST", "/api/printers/mini/skip", `{"piece":300}`, 400, "piece_last")
}

func TestTheSettingsHoldNoPasswordAndNoToken(t *testing.T) {
	home := t.TempDir()
	p := open(t, home)
	p.setUp()
	answer := p.want("POST", "/api/token", "", 201, "ps_")

	saved, err := os.ReadFile(home + "/config.json")

	token := regexp.MustCompile(`ps_\w+`).FindString(answer)
	if err != nil || strings.Contains(string(saved), password) || strings.Contains(string(saved), token) {
		t.Errorf("the settings are %s and %v, want neither the password nor the token in them", saved, err)
	}
}

func TestOnlyAPersonUpdates(t *testing.T) {
	p := open(t, t.TempDir())
	p.want("GET", "/api/update", "", 401, "sign_in")
	p.want("POST", "/api/update", "", 401, "sign_in")
	p.setUp()

	p.want("GET", "/api/update", "", 200, `"newer":""`)
	p.want("POST", "/api/update/check", "", 503, "update_source")
	p.want("POST", "/api/update", "", 404, "update_none")

	release, err := p.server.fleet.Hold()
	if err != nil {
		t.Fatalf("a failed update still holds the prints: %v", err)
	}
	release()
}

func TestEveryoneReadsTheLicenses(t *testing.T) {
	p := open(t, t.TempDir())

	text := p.want("GET", "/licenses.txt", "", 200, "Agentic Software Engineers")

	for _, work := range []string{"The Go Authors", "Eclipse Public License", "Gorilla WebSocket", "three.js", "Geist"} {
		if !strings.Contains(text, work) {
			t.Errorf("the licenses leave out %q", work)
		}
	}
}

func TestAnotherPageChangesNothing(t *testing.T) {
	p := open(t, t.TempDir())
	p.setUp()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/token", nil)
	r.AddCookie(&http.Cookie{Name: cookieName, Value: p.cookies[cookieName]}) //nolint:gosec // A cookie of a request has no flags.
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()

	p.handler.ServeHTTP(w, r)

	if w.Code != http.StatusForbidden || p.server.store.Get().Token != "" {
		t.Errorf("a request of another page gives %d, want 403 and no token", w.Code)
	}
}

func TestEveryLanguageHasEveryText(t *testing.T) {
	texts := map[string]map[string]string{}
	names, _ := fs.Glob(static, "static/lang/*.json")
	for _, name := range names {
		data, _ := fs.ReadFile(static, name)
		var held map[string]string
		if err := json.Unmarshal(data, &held); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		texts[name] = held
	}
	english := texts["static/lang/en.json"]
	values := regexp.MustCompile(`\{\w+\}`)
	for name, held := range texts {
		if a, b := slices.Sorted(maps.Keys(held)), slices.Sorted(maps.Keys(english)); !slices.Equal(a, b) {
			t.Errorf("%s holds other texts than the English file", name)
		}
		for key, text := range held {
			a, b := values.FindAllString(text, -1), values.FindAllString(english[key], -1)
			slices.Sort(a)
			slices.Sort(b)
			if text == "" || !slices.Equal(a, b) {
				t.Errorf("%s: the text %q is empty or has other values than the English one", name, key)
			}
		}
	}

	// Every text the page names exists, and so does one for every error of the server and every state of a printer.
	html, _ := fs.ReadFile(static, "static/index.html")
	scripts, _ := fs.Glob(static, "static/*.js")
	var script []byte
	for _, name := range scripts {
		data, _ := fs.ReadFile(static, name)
		script = append(script, data...)
	}
	var used []string
	for _, m := range regexp.MustCompile(`data-(?:text|label|example|alt)="([^"]+)"`).FindAllStringSubmatch(string(html), -1) {
		used = append(used, m[1])
	}
	for _, m := range regexp.MustCompile(`say\("([^"]+)"`).FindAllStringSubmatch(string(script), -1) {
		used = append(used, m[1])
	}
	for _, f := range []string{"web.go", "../fleet/fleet.go", "../fleet/print.go", "../fleet/skip.go", "../fleet/slots.go", "../fleet/heat.go", "../printer/printer.go", "../library/library.go", "../update/update.go"} {
		source, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`fault\.New\(fault\.\w+, "([^"]+)"`).FindAllStringSubmatch(string(source), -1) {
			used = append(used, "error."+m[1])
		}
	}
	for _, s := range []printer.State{printer.Offline, printer.Unknown, printer.Idle, printer.Preparing, printer.Printing, printer.Paused, printer.Finished, printer.Failed} {
		used = append(used, "state."+string(s))
	}
	for _, kind := range printer.ProblemKinds {
		used = append(used, "problem."+string(kind))
	}
	for _, key := range used {
		if english[key] == "" {
			t.Errorf("the text %q is missing in the languages", key)
		}
	}
}

func TestTheBrowserKeepsTheFilesOfThePage(t *testing.T) {
	p := open(t, t.TempDir())
	ask := func(path, tag string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		r.Header.Set("If-None-Match", tag)
		w := httptest.NewRecorder()
		p.handler.ServeHTTP(w, r)
		return w
	}

	first := ask("/app.js", "")
	tag := first.Header().Get("ETag")
	if first.Code != http.StatusOK || tag == "" || first.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("GET /app.js = %d with %v, want 200 with a tag to ask with each time", first.Code, first.Header())
	}
	if again := ask("/app.js", tag); again.Code != http.StatusNotModified || again.Body.Len() != 0 {
		t.Errorf("GET /app.js with its tag = %d with %d bytes, want 304 with none", again.Code, again.Body.Len())
	}
	if missing := ask("/missing.js", tag); missing.Code != http.StatusNotFound {
		t.Errorf("GET /missing.js = %d, want 404", missing.Code)
	}
}

func TestOnlyNamedPagesEmbedThisOne(t *testing.T) {
	p := open(t, t.TempDir())
	for want, embedders := range map[string][]string{
		"frame-ancestors 'none';":                                   nil,
		"frame-ancestors https://localhost:8183 https://box.local;": {"https://localhost:8183", "https://box.local"},
	} {
		w := httptest.NewRecorder()
		p.server.Handler(embedders...).ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil))
		if got := w.Header().Get("Content-Security-Policy"); !strings.Contains(got, want) {
			t.Errorf("the policy for %v is %q, want %q in it", embedders, got, want)
		}
	}
}

func TestEmbedder(t *testing.T) {
	if got, err := Embedder(" https://Localhost:8183/ "); err != nil || got != "https://localhost:8183" {
		t.Errorf("Embedder = %q and %v, want the address without its end", got, err)
	}
	for _, address := range []string{"", "*", "https:", "https://*", "http://localhost:8183", "https://a; script-src *", "https://a https://b", "https://a/path"} {
		if got, err := Embedder(address); err == nil {
			t.Errorf("%q is taken as %q, want an error", address, got)
		}
	}
}
