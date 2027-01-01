// Package web is the web page of Print Station and the interface other programs use.
package web

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	printstation "github.com/agentic-software-engineers/print-station"
	"github.com/agentic-software-engineers/print-station/internal/config"
	"github.com/agentic-software-engineers/print-station/internal/fault"
	"github.com/agentic-software-engineers/print-station/internal/fleet"
	"github.com/agentic-software-engineers/print-station/internal/library"
	"github.com/agentic-software-engineers/print-station/internal/update"
)

//go:embed static
var static embed.FS

// stalled is how long someone may take nothing of a download, or send nothing of an upload.
const stalled = 30 * time.Second

// shortest is the fewest characters a password has.
const shortest = 8

// The errors of the page and the interface.
var (
	errSignIn   = fault.New(fault.ErrDenied, "sign_in", "sign in first")
	errPassword = fault.New(fault.ErrDenied, "password_wrong", "the password is wrong")
	errCode     = fault.New(fault.ErrDenied, "setup_code", "the setup code is wrong")
	errTries    = fault.New(fault.ErrDenied, "too_many", "too many wrong answers, wait ten minutes")
	errShort    = fault.New(fault.ErrInvalid, "password_short", "the password needs at least 8 characters")
	errDone     = fault.New(fault.ErrExists, "setup_done", "the setup is done already")
	errRequest  = fault.New(fault.ErrInvalid, "request", "the request cannot be read")
)

// Language is a language the page can be shown in.
type Language struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// Server answers the page and the interface.
type Server struct {
	store     *config.Store
	fleet     *fleet.Fleet
	files     *library.Library
	updates   *update.Updater
	restart   chan struct{}
	setupCode string
	languages []Language
	guard     guard
}

// New is a server over the settings, the printers and the files.
func New(store *config.Store, printers *fleet.Fleet, files *library.Library, updates *update.Updater) (*Server, error) {
	languages, err := readLanguages(static)
	if err != nil {
		return nil, err
	}
	return &Server{
		store: store, fleet: printers, files: files, updates: updates, restart: make(chan struct{}, 1),
		setupCode: rand.Text()[:8], languages: languages, guard: guard{misses: map[string]miss{}},
	}, nil
}

// SetupCode is the code the first visitor needs to set the password, and empty once there is one.
func (s *Server) SetupCode() string {
	if s.store.Get().Password != "" {
		return ""
	}
	return s.setupCode
}

// readLanguages lists the language files. A new file is a new language.
func readLanguages(files fs.FS) ([]Language, error) {
	names, err := fs.Glob(files, "static/lang/*.json")
	if err != nil {
		return nil, err
	}
	var languages []Language
	for _, name := range names {
		data, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, err
		}
		var texts map[string]string
		if err := json.Unmarshal(data, &texts); err != nil {
			return nil, err
		}
		languages = append(languages, Language{Code: strings.TrimSuffix(path.Base(name), ".json"), Name: texts["language"]})
	}
	return languages, nil
}

// access is who may use a part of the interface.
type access int

const (
	// everyone may use it, signed in or not.
	everyone access = iota
	// people need the password.
	people
	// programs need the token. People may use it as well.
	programs
)

// embedder is the address of a page without a path. Nothing in it can add to the rules for the browser.
var embedder = regexp.MustCompile(`^https://[a-z0-9]([a-z0-9.-]*[a-z0-9])?(:[0-9]{1,5})?$`)

// Embedder checks the address of a page that may show this one inside it, and gives it the way browsers compare it.
func Embedder(address string) (string, error) {
	page := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(address)), "/")
	if !embedder.MatchString(page) {
		return "", fmt.Errorf("a page that may embed this one has an address such as https://localhost:8183, not %q", address)
	}
	return page, nil
}

// Handler answers every request. The embedders are the pages that may show this one inside them.
func (s *Server) Handler(embedders ...string) http.Handler {
	mux := http.NewServeMux()
	handle := func(pattern string, who access, answer func(http.ResponseWriter, *http.Request) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			c := s.store.Get()
			allowed := who == everyone || signedIn(r, c) || who == programs && withToken(r, c)
			if !allowed {
				fail(w, r, errSignIn)
				return
			}
			if err := answer(w, r); err != nil {
				fail(w, r, err)
			}
		})
	}
	handle("GET /api/state", everyone, s.state)
	handle("GET /licenses.txt", everyone, licenses)
	handle("POST /api/setup", everyone, s.setup)
	handle("POST /api/login", everyone, s.login)
	handle("POST /api/logout", everyone, s.logout)
	handle("GET /api/update", people, s.newer)
	handle("POST /api/update/check", people, s.checkUpdate)
	handle("POST /api/update", people, s.update)
	handle("GET /api/settings", people, s.settings)
	handle("PUT /api/settings", people, s.changeSettings)
	handle("GET /api/token", people, s.tokenState)
	handle("POST /api/token", people, s.renewToken)
	handle("DELETE /api/token", people, s.removeToken)
	handle("POST /api/printers", people, s.addPrinter)
	handle("DELETE /api/printers/{id}", people, s.removePrinter)
	handle("GET /api/printers", programs, s.printers)
	handle("GET /api/printers/{id}", programs, s.printer)
	handle("GET /api/printers/{id}/camera", programs, s.camera)
	handle("GET /api/printers/{id}/files", programs, s.stored)
	handle("POST /api/printers/{id}/files", programs, s.fetch)
	handle("POST /api/printers/{id}/send", programs, s.send)
	handle("GET /api/printers/{id}/space", programs, s.space)
	handle("GET /api/prints", programs, s.prints)
	handle("DELETE /api/printers/{id}/files", programs, s.deleteStored)
	handle("GET /api/printers/{id}/files/content", programs, s.download)
	// Only people start or go on with a print, since someone has to look at the bed first.
	handle("POST /api/printers/{id}/print", people, s.print)
	handle("POST /api/printers/{id}/resume", people, s.act("resume"))
	// Nobody can undo this, so programs leave it to people.
	handle("GET /api/printers/{id}/pieces", people, s.pieces)
	handle("POST /api/printers/{id}/skip", people, s.skip)
	handle("POST /api/printers/{id}/pause", programs, s.act("pause"))
	handle("POST /api/printers/{id}/stop", programs, s.act("stop"))
	handle("POST /api/printers/{id}/light", programs, s.light)
	handle("GET /api/files", programs, s.listFiles)
	handle("POST /api/files", programs, s.addFile)
	handle("DELETE /api/files/{id}", programs, s.removeFile)
	handle("GET /api/files/{id}/plates/{plate}/picture", programs, s.filePicture)
	handle("GET /api/files/{id}/plates/{plate}/filaments", programs, s.fileFilaments)
	handle("GET /api/files/{id}/plates/{plate}/gcode", programs, s.filePaths)
	files, err := fs.Sub(static, "static")
	if err != nil {
		panic(err) // The folder is part of the program.
	}
	mux.Handle("GET /", tagged(files))
	return guarded(mux, embedders)
}

// tagged serves the files of the page. They have no date, so a hash over all of them tells the browser whether the
// ones it has are still the right ones.
func tagged(files fs.FS) http.Handler {
	sum := sha256.New()
	err := fs.WalkDir(files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := fs.ReadFile(files, name)
		_, _ = sum.Write(data)
		return err
	})
	if err != nil {
		panic(err) // The files are part of the program.
	}
	tag := `"` + hex.EncodeToString(sum.Sum(nil)) + `"`
	next := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("ETag", tag)
		next.ServeHTTP(w, r)
	})
}

// guarded tells the browser to load nothing from elsewhere and who may embed the page, and turns down changes that come from other pages.
func guarded(next http.Handler, embedders []string) http.Handler {
	ancestors := "'none'"
	if len(embedders) > 0 {
		ancestors = strings.Join(embedders, " ")
	}
	policy := "default-src 'self'; img-src 'self' blob: data:; frame-ancestors " + ancestors + "; base-uri 'none'; form-action 'self'"
	next = http.NewCrossOriginProtection().Handler(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", policy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// licenses answers with the licenses of the program.
func licenses(w http.ResponseWriter, _ *http.Request) error {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, err := io.WriteString(w, printstation.Licenses())
	return err
}

func (s *Server) state(w http.ResponseWriter, r *http.Request) error {
	c := s.store.Get()
	return reply(w, http.StatusOK, map[string]any{
		"ready": c.Password != "", "signedIn": signedIn(r, c), "languages": s.languages, "makers": s.fleet.Makers(), "version": s.updates.Version(),
	})
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Code, Password string }
	if err := read(r, &in); err != nil {
		return err
	}
	if s.SetupCode() == "" {
		return errDone
	}
	if !s.guard.open(r) {
		return errTries
	}
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	if subtle.ConstantTimeCompare([]byte(code), []byte(s.setupCode)) != 1 {
		return errCode
	}
	s.guard.right(r)
	if utf8.RuneCountInString(in.Password) < shortest {
		return errShort
	}
	hash, err := hashPassword(in.Password)
	if err != nil {
		return err
	}
	err = s.store.Update(func(c *config.Config) error {
		if c.Password != "" {
			return errDone
		}
		c.Password = hash
		c.SessionKey = make([]byte, 32)
		_, _ = rand.Read(c.SessionKey)
		return nil
	})
	if err != nil {
		return err
	}
	signIn(w, s.store.Get())
	return done(w, nil)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Password string }
	if err := read(r, &in); err != nil {
		return err
	}
	if !s.guard.open(r) {
		return errTries
	}
	c := s.store.Get()
	if !passwordFits(in.Password, c.Password) {
		return errPassword
	}
	s.guard.right(r)
	signIn(w, c)
	return done(w, nil)
}

func (s *Server) logout(w http.ResponseWriter, _ *http.Request) error {
	signOut(w)
	return done(w, nil)
}

// settings are the ones a person changes on the page, besides the printers and the token.
func (s *Server) settings(w http.ResponseWriter, _ *http.Request) error {
	return reply(w, http.StatusOK, map[string]any{"heatOne": s.store.Get().HeatOne})
}

func (s *Server) changeSettings(w http.ResponseWriter, r *http.Request) error {
	var in struct{ HeatOne bool }
	if err := read(r, &in); err != nil {
		return err
	}
	return done(w, s.store.Update(func(c *config.Config) error { c.HeatOne = in.HeatOne; return nil }))
}

// tokenState says whether there is a token. The token itself is not known here.
func (s *Server) tokenState(w http.ResponseWriter, _ *http.Request) error {
	return reply(w, http.StatusOK, map[string]any{"exists": s.store.Get().Token != ""})
}

// removeToken ends the access of all programs.
func (s *Server) removeToken(w http.ResponseWriter, _ *http.Request) error {
	return done(w, s.store.Update(func(c *config.Config) error { c.Token = ""; return nil }))
}

// renewToken makes a new token and shows it this one time. The old one ends.
func (s *Server) renewToken(w http.ResponseWriter, _ *http.Request) error {
	token, hash := newToken()
	err := s.store.Update(func(c *config.Config) error {
		c.Token = hash
		return nil
	})
	if err != nil {
		return err
	}
	return reply(w, http.StatusCreated, map[string]any{"token": token})
}

func (s *Server) printers(w http.ResponseWriter, _ *http.Request) error {
	return reply(w, http.StatusOK, map[string]any{"printers": s.fleet.List()})
}

func (s *Server) printer(w http.ResponseWriter, r *http.Request) error {
	view, err := s.fleet.Get(r.PathValue("id"))
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, view)
}

func (s *Server) camera(w http.ResponseWriter, r *http.Request) error {
	picture, err := s.fleet.Picture(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "image/jpeg")
	_, _ = w.Write(picture) //nolint:gosec // The browser takes it as nothing but a picture: nosniff is set.
	return nil
}

func (s *Server) addPrinter(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Type, Name, Host, AccessCode string }
	if err := read(r, &in); err != nil {
		return err
	}
	view, err := s.fleet.Add(r.Context(), config.Printer{Type: in.Type, Name: in.Name, Host: in.Host, AccessCode: in.AccessCode})
	if err != nil {
		return err
	}
	return reply(w, http.StatusCreated, view)
}

func (s *Server) removePrinter(w http.ResponseWriter, r *http.Request) error {
	return done(w, s.fleet.Remove(r.PathValue("id")))
}

func (s *Server) stored(w http.ResponseWriter, r *http.Request) error {
	files, err := s.fleet.Stored(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]any{"files": files})
}

// fetch copies a file from a printer into the library.
func (s *Server) fetch(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Path string }
	if err := read(r, &in); err != nil {
		return err
	}
	file, err := s.fleet.Fetch(r.Context(), r.PathValue("id"), in.Path, s.files)
	if err != nil {
		return err
	}
	return reply(w, http.StatusCreated, file)
}

func (s *Server) deleteStored(w http.ResponseWriter, r *http.Request) error {
	return done(w, s.fleet.Delete(r.Context(), r.PathValue("id"), r.URL.Query().Get("path")))
}

// download sends a file on a printer to the one who asks, without keeping it.
func (s *Server) download(w http.ResponseWriter, r *http.Request) error {
	from := r.URL.Query().Get("path")
	control := http.NewResponseController(w)
	out := &begun{Writer: w, control: control}
	err := s.fleet.Download(r.Context(), r.PathValue("id"), from, func(size int64) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(from)}))
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	}, out)
	if err != nil && out.yes {
		// All that is left is to break it off, so nobody takes half a file for a whole one.
		slog.Error("send a file of a printer", "error", err)
		panic(http.ErrAbortHandler)
	}
	// The connection may serve other requests after this one.
	_ = control.SetWriteDeadline(time.Time{})
	if err != nil {
		w.Header().Del("Content-Disposition")
		w.Header().Del("Content-Length")
	}
	return err
}

// begun knows whether something was written. It gives up on someone who takes nothing any more, since the storage of the
// printer waits meanwhile.
type begun struct {
	io.Writer
	control *http.ResponseController
	yes     bool
}

func (b *begun) Write(p []byte) (int, error) {
	b.yes = true
	_ = b.control.SetWriteDeadline(time.Now().Add(stalled)) // The writers of tests have none.
	return b.Writer.Write(p)
}

func (s *Server) print(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		File  string
		Plate int
		Slots map[int]int
	}
	if err := read(r, &in); err != nil {
		return err
	}
	return done(w, s.fleet.Print(r.Context(), r.PathValue("id"), fleet.Order{File: in.File, Plate: in.Plate, Slots: in.Slots}, s.files))
}

// send copies a file to a printer for later.
func (s *Server) send(w http.ResponseWriter, r *http.Request) error {
	var in struct{ File string }
	if err := read(r, &in); err != nil {
		return err
	}
	return done(w, s.fleet.Send(r.Context(), r.PathValue("id"), in.File, s.files))
}

// space tells how much the storage of a printer has left. The answer is empty when the printer does not say.
func (s *Server) space(w http.ResponseWriter, r *http.Request) error {
	free, ok, err := s.fleet.Free(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	answer := map[string]int64{}
	if ok {
		answer["free"] = free
	}
	return reply(w, http.StatusOK, answer)
}

// prints lists what was printed from here.
func (s *Server) prints(w http.ResponseWriter, _ *http.Request) error {
	prints, err := s.fleet.History()
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]any{"prints": prints})
}

func (s *Server) act(action string) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		return done(w, s.fleet.Act(r.Context(), r.PathValue("id"), action))
	}
}

func (s *Server) light(w http.ResponseWriter, r *http.Request) error {
	var in struct{ On bool }
	if err := read(r, &in); err != nil {
		return err
	}
	return done(w, s.fleet.Light(r.Context(), r.PathValue("id"), in.On))
}

func (s *Server) pieces(w http.ResponseWriter, r *http.Request) error {
	pieces, err := s.fleet.Pieces(r.Context(), r.PathValue("id"), s.files)
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, pieces)
}

func (s *Server) skip(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Piece int }
	if err := read(r, &in); err != nil {
		return err
	}
	return done(w, s.fleet.Skip(r.Context(), r.PathValue("id"), in.Piece))
}

func (s *Server) listFiles(w http.ResponseWriter, _ *http.Request) error {
	files, err := s.files.List()
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]any{"files": files})
}

// addFile takes the file as the body of the request, and its name from the address.
func (s *Server) addFile(w http.ResponseWriter, r *http.Request) error {
	if r.ContentLength > library.SizeLimit {
		return library.ErrTooLarge
	}
	done, err := s.fleet.Copying()
	if err != nil {
		return err
	}
	defer done()
	control := http.NewResponseController(w)
	file, err := s.files.Add(r.URL.Query().Get("name"), &arriving{Reader: r.Body, control: control})
	if err != nil {
		// The deadline stays, or the server would wait for the rest before it answers.
		return err
	}
	// The connection may serve other requests after this one.
	_ = control.SetReadDeadline(time.Time{})
	return reply(w, http.StatusCreated, file)
}

// arriving gives up on someone who sends nothing any more, since an update waits meanwhile.
type arriving struct {
	io.Reader
	control *http.ResponseController
}

func (a *arriving) Read(p []byte) (int, error) {
	_ = a.control.SetReadDeadline(time.Now().Add(stalled)) // The requests of tests have none.
	return a.Reader.Read(p)
}

func (s *Server) removeFile(w http.ResponseWriter, r *http.Request) error {
	return done(w, s.files.Remove(r.PathValue("id")))
}

func (s *Server) filePicture(w http.ResponseWriter, r *http.Request) error {
	picture, err := s.files.Picture(r.PathValue("id"), plate(r))
	if err != nil {
		return err
	}
	// A file never changes, so its picture does not either.
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(picture) //nolint:gosec // The browser takes it as nothing but a picture: nosniff is set.
	return nil
}

func (s *Server) fileFilaments(w http.ResponseWriter, r *http.Request) error {
	filaments, _, err := s.files.Filaments(r.PathValue("id"), plate(r))
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]any{"filaments": filaments})
}

func (s *Server) filePaths(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	err := s.files.Paths(r.PathValue("id"), plate(r), w)
	if errors.Is(err, fault.ErrNotExist) {
		return err
	}
	if err != nil {
		// The answer has begun, so all that is left is to break it off.
		slog.Error("send the paths of a file", "error", err)
		panic(http.ErrAbortHandler)
	}
	return nil
}

// plate is the number of the plate in the address, or 0, which no plate has.
func plate(r *http.Request) int {
	number, err := strconv.Atoi(r.PathValue("plate"))
	if err != nil {
		return 0
	}
	return number
}

func read(r *http.Request, into any) error {
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(into) != nil {
		return errRequest
	}
	return nil
}

func reply(w http.ResponseWriter, status int, body any) error {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
	return nil
}

// done answers with nothing but success, or passes on the error.
func done(w http.ResponseWriter, err error) error {
	if err != nil {
		return err
	}
	return reply(w, http.StatusOK, map[string]any{})
}

// codes are the answers for the kinds of errors.
var codes = []struct {
	kind   error
	status int
}{
	{fault.ErrInvalid, http.StatusBadRequest},
	{fault.ErrNotExist, http.StatusNotFound},
	{fault.ErrExists, http.StatusConflict},
	{fault.ErrUnavailable, http.StatusServiceUnavailable},
	{fault.ErrDenied, http.StatusForbidden},
}

// fail answers with an error: its key for the page to translate and its text for people who read the answer. An error
// without a kind is logged and stays inside.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	known, ok := errors.AsType[*fault.Fault](err)
	if !ok {
		slog.Error("answer a request", "method", r.Method, "path", r.URL.Path, "error", err)
		_ = reply(w, http.StatusInternalServerError, map[string]string{"error": "internal", "message": "something went wrong"})
		return
	}
	status := http.StatusInternalServerError
	for _, c := range codes {
		if errors.Is(known, c.kind) {
			status = c.status
		}
	}
	if known == errSignIn {
		status = http.StatusUnauthorized
	}
	_ = reply(w, status, map[string]string{"error": known.Key, "message": known.Text})
}
