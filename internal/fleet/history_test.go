package fleet

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/agentic-software-engineers/print-station/internal/library/librarytest"
	"github.com/agentic-software-engineers/print-station/internal/printer"
	"github.com/agentic-software-engineers/print-station/internal/printer/printertest"
)

func TestEveryPrintIsWrittenDown(t *testing.T) {
	p := printertest.New(map[string]string{})
	p.Slots = []printer.Slot{{ID: 0, Place: 1, Type: "PLA", Color: "#112233"}, {ID: 1, Place: 2}}
	f, files := station(t, p)
	id := add(t, files, "Grüne_Vase-v1.gcode.3mf", string(librarytest.Archive(t, map[string]string{
		"Metadata/plate_1.gcode": "G1",
		"Metadata/slice_info.config": `<config><plate><metadata key="index" value="1"/>` +
			`<filament id="1" type="PLA" color="#00AE42" used_g="83.75"/><filament id="3" type="PETG" color="#FF0000" used_g="odd"/></plate></config>`,
	})))
	other := add(t, files, "box.3mf", sliced(t))

	if err := f.Send(t.Context(), "mini", id, files); err != nil {
		t.Fatal(err)
	}
	if err := f.Print(t.Context(), "mini", Order{File: id, Plate: 1, Slots: map[int]int{1: 0, 3: 1}}, files); err != nil {
		t.Fatal(err)
	}
	if err := f.Print(t.Context(), "mini", Order{File: other, Plate: 1}, files); err == nil {
		t.Fatal("a busy printer starts another print")
	}
	p.Set(printer.Finished)
	if err := f.Print(t.Context(), "mini", Order{File: other, Plate: 1}, files); err != nil {
		t.Fatal(err)
	}
	if err := files.Remove(id); err != nil {
		t.Fatal(err)
	}

	got, err := f.History()

	if err != nil || len(got) != 2 {
		t.Fatalf("the history is %+v and %v, want the two prints that started", got, err)
	}
	if got[0].File != "box.3mf" || got[1].File != "Grüne_Vase-v1.gcode.3mf" || got[1].Printer != "Mini" || got[1].Date.IsZero() {
		t.Errorf("the history is %+v, want the latest print first, with the names of the files and the printer", got)
	}
	// The roll in the slot has another color, and the one of the file counts.
	want := []Material{{Type: "PLA", Color: "#00ae42", Grams: 83.75}, {Type: "PETG", Color: "#ff0000"}}
	if !slices.Equal(got[1].Filaments, want) {
		t.Errorf("the filaments are %+v, want %+v", got[1].Filaments, want)
	}
}

func TestAPrintGoesOnWithoutItsHistoryAndLeavesABrokenOne(t *testing.T) {
	f, files := station(t, printertest.New(map[string]string{}))
	at := filepath.Join(f.store.Folder(), "prints.json")
	if err := os.WriteFile(at, []byte("[{"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := f.Print(t.Context(), "mini", Order{File: add(t, files, "box.3mf", sliced(t)), Plate: 1}, files)

	if data, readErr := os.ReadFile(at); err != nil || readErr != nil || string(data) != "[{" {
		t.Errorf("Print = %v and the history is %q, %v, want a print and the history as it was", err, data, readErr)
	}
	if _, err := f.History(); err == nil {
		t.Error("a broken history reads like an empty one")
	}
}
