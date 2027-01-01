package fleet

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/print-station/internal/config"
	"github.com/agentic-software-engineers/print-station/internal/library"
	"github.com/agentic-software-engineers/print-station/internal/library/librarytest"
	"github.com/agentic-software-engineers/print-station/internal/printer"
	"github.com/agentic-software-engineers/print-station/internal/printer/printertest"
)

// sliced is a file with one plate for the model N1.
func sliced(t *testing.T) string {
	t.Helper()
	return string(librarytest.Archive(t, map[string]string{
		"Metadata/plate_1.gcode":     "G1",
		"Metadata/slice_info.config": `<config><plate><metadata key="index" value="1"/><metadata key="printer_model_id" value="N1"/></plate></config>`,
	}))
}

// station is a fleet with one printer called mini, and an empty library.
func station(t *testing.T, p *printertest.Printer) (*Fleet, *library.Library) {
	t.Helper()
	home := t.TempDir()
	store, err := config.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	f, err := Open(store, map[string]Maker{"any": {
		Find:    func(context.Context, config.Printer) (string, error) { return "serial", nil },
		Connect: func(config.Printer) printer.Printer { return p },
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Add(t.Context(), config.Printer{Type: "any", Name: "Mini", Host: "192.0.2.1", AccessCode: "1"}); err != nil {
		t.Fatal(err)
	}
	return f, library.Open(home + "/files")
}

func add(t *testing.T, files *library.Library, name, content string) string {
	t.Helper()
	file, err := files.Add(name, strings.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	return file.ID
}

func TestEveryPrintSendsItsFile(t *testing.T) {
	p := printertest.New(map[string]string{})
	f, files := station(t, p)
	id := add(t, files, "Grüne_Vase.gcode.3mf", sliced(t))

	first := f.Print(t.Context(), "mini", Order{File: id, Plate: 1}, files)
	p.Set(printer.Finished)
	second := f.Print(t.Context(), "mini", Order{File: id, Plate: 1}, files)

	want := "send /gruene-vase.gcode.3mf, start /gruene-vase.gcode.3mf, send /gruene-vase.gcode.3mf, start /gruene-vase.gcode.3mf"
	if got := p.Did(); first != nil || second != nil || got != want {
		t.Errorf("the printer did %q with the errors %v and %v, want %q", got, first, second, want)
	}
}

func TestAFileWithTheSameNameIsReplaced(t *testing.T) {
	content := sliced(t)
	// The old one has the same size, so only its content tells it from the new one.
	old := strings.Repeat("x", len(content))
	for _, at := range []string{"/gruene-vase.gcode.3mf", "/Grüne_Vase.3mf"} {
		p := printertest.New(map[string]string{at: old, "/cache/gruene-vase.gcode.3mf": old, "/other.3mf": old})
		f, files := station(t, p)
		id := add(t, files, "Grüne Vase.gcode.3mf", content)

		if err := f.Print(t.Context(), "mini", Order{File: id, Plate: 1}, files); err != nil {
			t.Fatal(err)
		}

		if got, want := p.Did(), "send "+at+", start "+at; got != want {
			t.Errorf("the printer did %q, want %q", got, want)
		}
		for name, want := range map[string]string{at: content, "/other.3mf": old} {
			var got strings.Builder
			if err := p.Fetch(t.Context(), name, &got); err != nil || got.String() != want {
				t.Errorf("%s holds something else than it should (%v)", name, err)
			}
		}
		if stored, err := p.Stored(t.Context()); err != nil || len(stored) != 3 {
			t.Errorf("the printer holds %d files (%v), want 3", len(stored), err)
		}
	}
}

func TestNothingStartsThatShouldNot(t *testing.T) {
	p := printertest.New(map[string]string{})
	p.Kind = "N1"
	f, files := station(t, p)
	id := add(t, files, "Vase.3mf", sliced(t))
	for state, want := range map[printer.State]error{
		printer.Printing: printer.ErrBusy, printer.Paused: printer.ErrBusy, printer.Preparing: printer.ErrBusy,
		printer.Offline: printer.ErrUnreachable, printer.Unknown: printer.ErrUnreachable,
	} {
		p.Set(state)
		if err := f.Print(t.Context(), "mini", Order{File: id, Plate: 1}, files); !errors.Is(err, want) {
			t.Errorf("a printer in the state %q gives %v, want %v", state, err, want)
		}
	}
	p.Set(printer.Idle)
	for name, c := range map[string]struct {
		printer, file string
		plate         int
		want          error
	}{
		"another printer": {"other", id, 1, ErrNoPrinter},
		"another file":    {"mini", "other", 1, library.ErrNoFile},
		"another plate":   {"mini", id, 2, ErrPlate},
	} {
		if err := f.Print(t.Context(), c.printer, Order{File: c.file, Plate: c.plate}, files); !errors.Is(err, c.want) {
			t.Errorf("%s gives %v, want %v", name, err, c.want)
		}
	}
	p.Kind = "N2S"
	if err := f.Print(t.Context(), "mini", Order{File: id, Plate: 1}, files); !errors.Is(err, ErrModel) {
		t.Errorf("another model gives %v, want %v", err, ErrModel)
	}
	if got := p.Did(); got != "" {
		t.Errorf("the printer did %q, want nothing", got)
	}
}

func TestAFileOfThePrinterComesIntoTheLibraryOnce(t *testing.T) {
	content := sliced(t)
	p := printertest.New(map[string]string{"/cache/Little_dragon.gcode.3mf": content, "/a.3mf": "no archive"})
	f, files := station(t, p)

	stored, err := f.Stored(t.Context(), "mini")
	if err != nil || len(stored) != 2 || stored[1].Name != "Little dragon" {
		t.Fatalf("Stored = %v and %v, want both files with names", stored, err)
	}
	first, err := f.Fetch(t.Context(), "mini", stored[1].Path, files)
	if err != nil || first.Name != "Little dragon" || first.Size != int64(len(content)) {
		t.Fatalf("Fetch = %+v and %v, want the file", first, err)
	}
	again, err := f.Fetch(t.Context(), "mini", stored[1].Path, files)
	if err != nil || again.ID != first.ID {
		t.Errorf("Fetch = %+v and %v the second time, want the same file", again, err)
	}
	if err := f.Print(t.Context(), "mini", Order{File: first.ID, Plate: 1}, files); err != nil {
		t.Fatal(err)
	}
	if got, want := p.Did(), "fetch /cache/Little_dragon.gcode.3mf, send /little-dragon.gcode.3mf, start /little-dragon.gcode.3mf"; got != want {
		t.Errorf("the printer did %q, want %q", got, want)
	}
	if _, err := f.Fetch(t.Context(), "mini", "/a.3mf", files); !errors.Is(err, library.ErrNotSliced) {
		t.Errorf("a file that is not sliced gives %v, want %v", err, library.ErrNotSliced)
	}
	if _, err := f.Fetch(t.Context(), "mini", "/gone.3mf", files); !errors.Is(err, printer.ErrNoStored) {
		t.Errorf("a missing file gives %v, want %v", err, printer.ErrNoStored)
	}
	held, err := files.Content(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Close() }()
	var got bytes.Buffer
	if _, err := got.ReadFrom(held); err != nil || got.String() != content {
		t.Errorf("the library holds something else than the printer (%v)", err)
	}
}

func TestAnActionNeedsAPrint(t *testing.T) {
	p := printertest.New(nil)
	f, _ := station(t, p)
	for _, action := range []string{"pause", "resume", "stop", "other"} {
		if err := f.Act(t.Context(), "mini", action); !errors.Is(err, ErrDoing) {
			t.Errorf("%s of an idle printer gives %v, want %v", action, err, ErrDoing)
		}
	}
	p.Set(printer.Printing)
	for _, action := range []string{"pause", "resume", "stop"} {
		if err := f.Act(t.Context(), "mini", action); err != nil {
			t.Errorf("%s gives %v", action, err)
		}
	}
	if got, want := p.Did(), "pause, resume, stop"; got != want {
		t.Errorf("the printer did %q, want %q", got, want)
	}
}

func TestTheSamePrinterTwiceHasOneConnection(t *testing.T) {
	store, err := config.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var opened []*printertest.Printer
	makers := map[string]Maker{"any": {
		Find: func(context.Context, config.Printer) (string, error) { return "serial", nil },
		Connect: func(config.Printer) printer.Printer {
			opened = append(opened, printertest.New(nil))
			return opened[len(opened)-1]
		},
	}}
	f, err := Open(store, makers)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []config.Printer{
		{Type: "any", Name: "One", Host: "192.0.2.1", AccessCode: "1"},
		{Type: "any", Name: "Two", Host: "192.0.2.1", AccessCode: "1"},
		{Type: "any", Name: "Other", Host: "192.0.2.2", AccessCode: "1"},
	} {
		if _, err := f.Add(t.Context(), p); err != nil {
			t.Fatal(err)
		}
	}
	if len(opened) != 2 {
		t.Fatalf("there are %d connections, want 2", len(opened))
	}

	if err := f.Remove("one"); err != nil || opened[0].Closed() {
		t.Errorf("removing one entry gives %v and closed is %t, want the connection open for the other", err, opened[0].Closed())
	}
	if err := f.Remove("two"); err != nil || !opened[0].Closed() || opened[1].Closed() {
		t.Errorf("removing the last entry (%v) must close its connection and no other", err)
	}

	for _, name := range []string{"Three", "Four"} {
		if _, err := f.Add(t.Context(), config.Printer{Type: "any", Name: name, Host: "192.0.2.3", AccessCode: "1"}); err != nil {
			t.Fatal(err)
		}
	}
	opened = nil
	if _, err := Open(store, makers); err != nil || len(opened) != 2 {
		t.Errorf("a restart gives %d connections and %v, want 2", len(opened), err)
	}
}

func TestAConnectedPrinterIsNotAskedAgain(t *testing.T) {
	store, err := config.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p, asked := printertest.New(nil), 0
	f, err := Open(store, map[string]Maker{"any": {
		Find: func(context.Context, config.Printer) (string, error) {
			asked++
			if asked > 1 {
				return "", printer.ErrUnreachable
			}
			return "serial", nil
		},
		Connect: func(config.Printer) printer.Printer { return p },
	}})
	if err != nil {
		t.Fatal(err)
	}
	held := config.Printer{Type: "any", Name: "Mini", Host: "192.0.2.1", AccessCode: "1"}
	if _, err := f.Add(t.Context(), held); err != nil {
		t.Fatal(err)
	}

	if _, err := f.Add(t.Context(), held); err != nil || asked != 1 || store.Get().Printers[1].Serial != "serial" {
		t.Errorf("the second entry gives %v after %d questions, want the serial number of the first", err, asked)
	}

	other := held
	other.AccessCode = "2"
	if _, err := f.Add(t.Context(), other); !errors.Is(err, printer.ErrUnreachable) {
		t.Errorf("another access code gives %v, want the printer to be asked", err)
	}
	p.Set(printer.Offline)
	if _, err := f.Add(t.Context(), held); !errors.Is(err, printer.ErrUnreachable) {
		t.Errorf("a printer that is away gives %v, want %v", err, printer.ErrUnreachable)
	}
}

func TestAnUpdateAndACopyKeepOutOfEachOthersWay(t *testing.T) {
	p := printertest.New(map[string]string{})
	f, files := station(t, p)
	id := add(t, files, "Vase.gcode.3mf", sliced(t))

	release, err := f.Hold()
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Print(t.Context(), "mini", Order{File: id, Plate: 1}, files); !errors.Is(err, ErrUpdate) {
		t.Errorf("a print during an update gives %v, want %v", err, ErrUpdate)
	}
	release()

	// A print holds this lock for as long as it copies.
	f.sending.RLock()
	if _, err := f.Hold(); !errors.Is(err, ErrSending) {
		t.Errorf("an update during a copy gives %v, want %v", err, ErrSending)
	}
	f.sending.RUnlock()

	// Once printing, the printer needs nothing from here.
	if err := f.Print(t.Context(), "mini", Order{File: id, Plate: 1}, files); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Hold(); err != nil {
		t.Errorf("an update during a print gives %v", err)
	}
}

func TestWhatWasAskedOfAPrinterEndsWithoutThePage(t *testing.T) {
	p := printertest.New(map[string]string{"/vase.gcode.3mf": sliced(t)})
	f, files := station(t, p)
	closed, closePage := context.WithCancel(t.Context())
	closePage()

	if _, err := f.Fetch(closed, "mini", "/vase.gcode.3mf", files); err != nil {
		t.Errorf("the copy ends with the page: %v", err)
	}
	if err := f.Delete(closed, "mini", "/vase.gcode.3mf"); err != nil {
		t.Errorf("the deletion ends with the page: %v", err)
	}
	p.Set(printer.Printing)
	if err := f.Act(closed, "mini", "pause"); err != nil {
		t.Errorf("the pause ends with the page: %v", err)
	}
}

func TestTheSamePrinterAtTwoAddressesPrintsOnce(t *testing.T) {
	store, err := config.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var opened []*printertest.Printer
	f, err := Open(store, map[string]Maker{"any": {
		Find: func(context.Context, config.Printer) (string, error) { return "serial", nil },
		Connect: func(config.Printer) printer.Printer {
			opened = append(opened, printertest.New(map[string]string{}))
			return opened[len(opened)-1]
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"192.0.2.1", "printer.local"} {
		if _, err := f.Add(t.Context(), config.Printer{Type: "any", Name: "Mini", Host: host, AccessCode: "1"}); err != nil {
			t.Fatal(err)
		}
	}
	files := library.Open(t.TempDir())
	id := add(t, files, "Vase.gcode.3mf", sliced(t))

	opened[0].Set(printer.Printing)
	if err := f.Print(t.Context(), "mini-2", Order{File: id, Plate: 1}, files); !errors.Is(err, printer.ErrBusy) {
		t.Errorf("a print at the other address gives %v, want %v", err, printer.ErrBusy)
	}

	opened[0].Set(printer.Offline)
	if err := f.Print(t.Context(), "mini-2", Order{File: id, Plate: 1}, files); err != nil {
		t.Errorf("an old address that is away keeps the new one from printing: %v", err)
	}
}

func TestAFileWithoutLatinLettersKeepsOneName(t *testing.T) {
	p := printertest.New(map[string]string{})
	f, files := station(t, p)
	id := add(t, files, "Кубик.gcode.3mf", sliced(t))

	for range 2 {
		p.Set(printer.Idle)
		if err := f.Print(t.Context(), "mini", Order{File: id, Plate: 1}, files); err != nil {
			t.Fatal(err)
		}
	}

	at := "/" + id + ".gcode.3mf"
	if got, want := p.Did(), "send "+at+", start "+at+", send "+at+", start "+at; got != want {
		t.Errorf("the printer did %q, want %q", got, want)
	}
}

func TestNothingIsCopiedDuringAnUpdate(t *testing.T) {
	f, files := station(t, printertest.New(map[string]string{"/vase.gcode.3mf": sliced(t)}))
	if _, err := f.Hold(); err != nil {
		t.Fatal(err)
	}

	if _, err := f.Fetch(t.Context(), "mini", "/vase.gcode.3mf", files); !errors.Is(err, ErrUpdate) {
		t.Errorf("a copy during an update gives %v, want %v", err, ErrUpdate)
	}
}

func TestTheLightIsSwitchedWhilePrinting(t *testing.T) {
	p := printertest.New(map[string]string{})
	f, _ := station(t, p)
	if err := f.Light(t.Context(), "mini", true); !errors.Is(err, ErrLight) {
		t.Errorf("Light = %v without a light, want %v", err, ErrLight)
	}
	p.Lamp = new(bool)
	p.Set(printer.Printing)

	err := f.Light(t.Context(), "mini", true)

	if light := p.Status().Light; err != nil || !*light || p.Did() != "light true" {
		t.Errorf("Light = %v and the printer did %q, want the light on", err, p.Did())
	}
	p.Set(printer.Offline)
	if err := f.Light(t.Context(), "mini", false); !errors.Is(err, printer.ErrUnreachable) {
		t.Errorf("Light = %v at a printer that is off, want %v", err, printer.ErrUnreachable)
	}
}
