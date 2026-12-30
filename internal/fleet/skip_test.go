package fleet

import (
	"errors"
	"slices"
	"testing"

	"github.com/agentic-software-engineers/print-station/internal/library"
	"github.com/agentic-software-engineers/print-station/internal/library/librarytest"
	"github.com/agentic-software-engineers/print-station/internal/printer"
	"github.com/agentic-software-engineers/print-station/internal/printer/printertest"
)

func TestSkippedPiecesAddUpAndOneStays(t *testing.T) {
	p := printertest.New(map[string]string{})
	f, files := station(t, p)
	id := add(t, files, "Row.3mf", string(librarytest.Pieces(t, 1, 2, 3)))
	if err := f.Skip(t.Context(), "mini", 1); !errors.Is(err, ErrDoing) {
		t.Errorf("a printer without a print gives %v, want %v", err, ErrDoing)
	}
	if err := f.Print(t.Context(), "mini", Order{File: id, Plate: 1}, files); err != nil {
		t.Fatal(err)
	}

	for piece, want := range []error{ErrPiece, nil, nil, ErrLastPiece} {
		if err := f.Skip(t.Context(), "mini", piece); !errors.Is(err, want) {
			t.Errorf("skipping the piece %d gives %v, want %v", piece, err, want)
		}
	}

	if got, want := p.Did(), "send /row.gcode.3mf, start /row.gcode.3mf, skip [1], skip [1 2]"; got != want {
		t.Errorf("the printer did %q, want %q", got, want)
	}
	if v, err := f.Get("mini"); err != nil || v.Skippable {
		t.Errorf("the last piece can be skipped (%v)", err)
	}
}

func TestThePiecesOfThePrintBeforeAreGone(t *testing.T) {
	p := printertest.New(map[string]string{})
	f, files := station(t, p)
	id := add(t, files, "Row.3mf", string(librarytest.Pieces(t, 1, 2, 3)))
	if err := f.Print(t.Context(), "mini", Order{File: id, Plate: 1}, files); err != nil {
		t.Fatal(err)
	}
	p.Set(printer.Finished)
	if err := f.Skip(t.Context(), "mini", 1); !errors.Is(err, ErrDoing) {
		t.Errorf("a print that is over gives %v, want %v", err, ErrDoing)
	}
	// The next file says nothing about its pieces, and the ones of the last print must not stay.
	other := add(t, files, "Vase.3mf", sliced(t))
	if err := f.Print(t.Context(), "mini", Order{File: other, Plate: 1}, files); err != nil {
		t.Fatal(err)
	}
	if v, err := f.Get("mini"); err != nil || v.Skippable {
		t.Errorf("a print without pieces can skip some (%v)", err)
	}
}

func TestAPrintFromElsewhereIsRecognizedByItsFile(t *testing.T) {
	row, other := string(librarytest.Pieces(t, 1, 2, 3)), string(librarytest.Pieces(t, 7, 8))
	for name, c := range map[string]struct {
		file, job string
		stored    map[string]string
		want      []int
	}{
		"by the name of the file":  {"row.gcode.3mf", "", map[string]string{"/row.gcode.3mf": row, "/other.3mf": other}, []int{1, 2, 3}},
		"by the name of the print": {"", "Grüne Vase", map[string]string{"/gruene-vase.gcode.3mf": row, "/other.3mf": other}, []int{1, 2, 3}},
		"two files with the name":  {"row.3mf", "", map[string]string{"/row.3mf": row, "/cache/row.3mf": other}, nil},
		"no file with the name":    {"gone.3mf", "", map[string]string{"/row.3mf": row}, nil},
		"nothing to go by":         {"", "", map[string]string{"/row.3mf": row}, nil},
		"a file without pieces":    {"vase.3mf", "", map[string]string{"/vase.3mf": sliced(t)}, nil},
	} {
		p := printertest.New(c.stored)
		p.Foreign, p.File, p.Job = true, c.file, c.job
		f, files := station(t, p)
		p.Set(printer.Printing)

		if v, err := f.Get("mini"); err != nil || !v.Skippable {
			t.Errorf("%s: nobody can look for the pieces (%v)", name, err)
		}
		got, err := f.Pieces(t.Context(), "mini", files)

		if c.want == nil {
			if v, _ := f.Get("mini"); !errors.Is(err, ErrNoPieces) || v.Skippable {
				t.Errorf("%s: Pieces gives %v, want %v and nothing to skip", name, err, ErrNoPieces)
			}
			continue
		}
		if err != nil || !slices.Equal(got.Pieces, c.want) {
			t.Errorf("%s: Pieces = %v and %v, want %v", name, got.Plan, err, c.want)
		}
		if held, err := files.List(); err != nil || len(held) != 0 {
			t.Errorf("%s: the look leaves %d files in the library (%v)", name, len(held), err)
		}
	}
}

func TestTheNextPrintStartsWithAllPieces(t *testing.T) {
	p := printertest.New(map[string]string{"/row.3mf": string(librarytest.Pieces(t, 1, 2, 3))})
	p.Foreign, p.File = true, "row.3mf"
	f, files := station(t, p)
	p.Set(printer.Printing)
	if _, err := f.Pieces(t.Context(), "mini", files); err != nil {
		t.Fatal(err)
	}
	if err := f.Skip(t.Context(), "mini", 1); err != nil {
		t.Fatal(err)
	}

	// The same file again, from the screen of the printer.
	p.Next()
	if err := f.Skip(t.Context(), "mini", 2); !errors.Is(err, ErrDoing) {
		t.Errorf("a print nobody looked at gives %v, want %v", err, ErrDoing)
	}
	if got, err := f.Pieces(t.Context(), "mini", files); err != nil || len(got.Skipped) != 0 {
		t.Errorf("the next print begins with %v skipped (%v)", got.Skipped, err)
	}
	if err := f.Skip(t.Context(), "mini", 2); err != nil {
		t.Fatal(err)
	}
	if got, want := p.Did(), "fetch /row.3mf, skip [1], fetch /row.3mf, skip [2]"; got != want {
		t.Errorf("the printer did %q, want %q", got, want)
	}
}

func TestSendingPrintsNothing(t *testing.T) {
	p := printertest.New(map[string]string{})
	p.Kind = "N1"
	f, files := station(t, p)
	id := add(t, files, "Vase.3mf", sliced(t))

	first, second := f.Send(t.Context(), "mini", id, files), f.Send(t.Context(), "mini", id, files)

	if got, want := p.Did(), "send /vase.gcode.3mf, send /vase.gcode.3mf"; first != nil || second != nil || got != want {
		t.Errorf("the printer did %q with the errors %v and %v, want %q", got, first, second, want)
	}
	p.Set(printer.Printing)
	if err := f.Send(t.Context(), "mini", id, files); !errors.Is(err, printer.ErrBusy) {
		t.Errorf("a printer that prints gives %v, want %v", err, printer.ErrBusy)
	}
	p.Set(printer.Idle)
	if err := f.Send(t.Context(), "mini", "other", files); !errors.Is(err, library.ErrNoFile) {
		t.Errorf("a missing file gives %v, want %v", err, library.ErrNoFile)
	}
	p.Kind = "N2S"
	if err := f.Send(t.Context(), "mini", id, files); !errors.Is(err, ErrModel) {
		t.Errorf("another model gives %v, want %v", err, ErrModel)
	}
}
