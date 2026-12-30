package fleet

import (
	"errors"
	"testing"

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
	if err := f.Print(t.Context(), "mini", id, 1, files); err != nil {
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

func TestOnlyAPrintFromHereSkipsPieces(t *testing.T) {
	p := printertest.New(map[string]string{})
	f, files := station(t, p)
	id := add(t, files, "Row.3mf", string(librarytest.Pieces(t, 1, 2, 3)))
	if err := f.Print(t.Context(), "mini", id, 1, files); err != nil {
		t.Fatal(err)
	}
	p.Foreign = true
	if _, err := f.Pieces("mini"); !errors.Is(err, ErrDoing) {
		t.Errorf("a print from elsewhere gives %v, want %v", err, ErrDoing)
	}
	p.Foreign = false
	p.Set(printer.Finished)
	if err := f.Skip(t.Context(), "mini", 1); !errors.Is(err, ErrDoing) {
		t.Errorf("a print that is over gives %v, want %v", err, ErrDoing)
	}
	// The next file says nothing about its pieces, and the ones of the last print must not stay.
	other := add(t, files, "Vase.3mf", sliced(t))
	if err := f.Print(t.Context(), "mini", other, 1, files); err != nil {
		t.Fatal(err)
	}
	if v, err := f.Get("mini"); err != nil || v.Skippable {
		t.Errorf("a print without pieces can skip some (%v)", err)
	}
}
