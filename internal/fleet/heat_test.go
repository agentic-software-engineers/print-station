package fleet

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/agentic-software-engineers/print-station/internal/config"
	"github.com/agentic-software-engineers/print-station/internal/library"
	"github.com/agentic-software-engineers/print-station/internal/printer"
	"github.com/agentic-software-engineers/print-station/internal/printer/printertest"
)

func TestHeating(t *testing.T) {
	degrees := func(d float64) *float64 { return &d }
	layer := func(n int) *int { return &n }
	for name, test := range map[string]struct {
		status printer.Status
		want   bool
	}{
		"it just started":            {printer.Status{State: printer.Preparing}, true},
		"before the first layer":     {printer.Status{State: printer.Printing, Layer: layer(0), Bed: degrees(60), BedTarget: degrees(60)}, true},
		"the bed is cold":            {printer.Status{State: printer.Printing, Layer: layer(1), Bed: degrees(40), BedTarget: degrees(60)}, true},
		"heated by hand":             {printer.Status{State: printer.Idle, Nozzle: degrees(25), NozzleTarget: degrees(220)}, true},
		"it prints":                  {printer.Status{State: printer.Printing, Layer: layer(1), Bed: degrees(58), BedTarget: degrees(60), Nozzle: degrees(210), NozzleTarget: degrees(220)}, false},
		"it cools down":              {printer.Status{State: printer.Finished, Bed: degrees(50), BedTarget: degrees(0)}, false},
		"it has said nothing so far": {printer.Status{State: printer.Idle}, false},
		"it is off":                  {printer.Status{State: printer.Offline, Bed: degrees(40), BedTarget: degrees(60)}, false},
	} {
		if got := heating(test.status); got != test.want {
			t.Errorf("%s: heating = %v, want %v", name, got, test.want)
		}
	}
}

// pair is a fleet with the printers mini and big.
func pair(t *testing.T, together bool) (*Fleet, *library.Library, map[string]*printertest.Printer) {
	t.Helper()
	home := t.TempDir()
	store, err := config.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	printers := map[string]*printertest.Printer{"mini": printertest.New(map[string]string{}), "big": printertest.New(map[string]string{})}
	f, err := Open(store, map[string]Maker{"any": {
		Find:    func(_ context.Context, p config.Printer) (string, error) { return p.Host, nil },
		Connect: func(p config.Printer) printer.Printer { return printers[p.Host] },
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Mini", "Big"} {
		if _, err := f.Add(t.Context(), config.Printer{Type: "any", Name: name, Host: word(name), AccessCode: "1"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Update(func(c *config.Config) error { c.HeatOne = !together; return nil }); err != nil {
		t.Fatal(err)
	}
	return f, library.Open(home + "/files"), printers
}

func TestOnePrinterHeatsUpAtATime(t *testing.T) {
	f, files, printers := pair(t, false)
	id := add(t, files, "box.3mf", sliced(t))
	printers["mini"].Set(printer.Preparing)

	err := f.Print(t.Context(), "big", Order{File: id, Plate: 1}, files)

	if !errors.Is(err, ErrHeating) || printers["big"].Did() != "" {
		t.Errorf("Print = %v and the printer did %q, want %v and nothing", err, printers["big"].Did(), ErrHeating)
	}
	if view, err := f.Get("big"); err != nil || view.WaitsFor != "Mini" || view.Heating {
		t.Errorf("the printer is %+v and %v, want that it waits for Mini", view, err)
	}
	if view, err := f.Get("mini"); err != nil || view.WaitsFor != "" || !view.Heating {
		t.Errorf("the printer is %+v and %v, want that it heats and waits for none", view, err)
	}
	if err := f.Send(t.Context(), "big", id, files); err != nil {
		t.Errorf("Send = %v, want the copy, which heats nothing", err)
	}
	printers["mini"].Set(printer.Printing)
	if err := f.Print(t.Context(), "big", Order{File: id, Plate: 1}, files); err != nil {
		t.Errorf("Print = %v once the other is warm", err)
	}
}

func TestPrintersHeatTogetherWithoutTheSetting(t *testing.T) {
	f, files, printers := pair(t, true)
	printers["mini"].Set(printer.Preparing)

	if err := f.Print(t.Context(), "big", Order{File: add(t, files, "box.3mf", sliced(t)), Plate: 1}, files); err != nil {
		t.Errorf("Print = %v, want a print", err)
	}
	if view, err := f.Get("big"); err != nil || view.WaitsFor != "" {
		t.Errorf("the printer is %+v and %v, want that it waits for none", view, err)
	}
}

func TestOfTwoPrintsAtOnceOneStarts(t *testing.T) {
	f, files, printers := pair(t, false)
	id := add(t, files, "box.3mf", sliced(t))
	for _, p := range printers {
		p.Warms = true
	}
	var starts sync.WaitGroup
	errs := make([]error, 2)
	for i, name := range []string{"mini", "big"} {
		starts.Go(func() { errs[i] = f.Print(t.Context(), name, Order{File: id, Plate: 1}, files) })
	}
	starts.Wait()

	if (errs[0] == nil) == (errs[1] == nil) || !errors.Is(errors.Join(errs...), ErrHeating) {
		t.Errorf("the prints end with %v, want one print and one %v", errs, ErrHeating)
	}
}
