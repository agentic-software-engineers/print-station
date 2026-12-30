package fleet

import (
	"context"
	"log/slog"
	"slices"
	"sync"

	"github.com/agentic-software-engineers/print-station/internal/fault"
	"github.com/agentic-software-engineers/print-station/internal/library"
	"github.com/agentic-software-engineers/print-station/internal/printer"
)

// The errors about the pieces of a print.
var (
	ErrPiece     = fault.New(fault.ErrNotExist, "piece_missing", "the print has no such piece")
	ErrLastPiece = fault.New(fault.ErrInvalid, "piece_last", "this is the last piece, so stop the print instead")
)

// pieces are the things on the plate of the last print that was started here.
type pieces struct {
	mu   sync.Mutex
	plan *library.Plan
	// told are the pieces the printer was told to skip. Its reports take a moment to show them.
	told []int
}

// begin remembers the pieces of a print that is about to start. A print without them is still a print.
func (p *pieces) begin(file library.File, plate int, files *library.Library) {
	plan, err := files.Plan(file.ID, plate)
	if err != nil {
		slog.Warn("look for the pieces of a print", "file", file.ID, "error", err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.plan, p.told = plan, nil
}

// choice gives the pieces to choose from and the ones that are left out, or no plan when nothing can be chosen.
func (c *connection) choice() (plan *library.Plan, skipped []int) {
	status := c.Status()
	if status.State != printer.Printing && status.State != printer.Paused || !c.Mine() {
		return nil, nil
	}
	c.pieces.mu.Lock()
	defer c.pieces.mu.Unlock()
	if c.pieces.plan == nil {
		return nil, nil
	}
	for _, id := range c.pieces.plan.Pieces {
		if slices.Contains(status.Skipped, id) || slices.Contains(c.pieces.told, id) {
			skipped = append(skipped, id)
		}
	}
	return c.pieces.plan, skipped
}

func (c *connection) skippable() bool {
	plan, skipped := c.choice()
	return plan != nil && len(plan.Pieces)-len(skipped) > 1
}

// Pieces are the things on the plate of a print.
type Pieces struct {
	*library.Plan
	// Skipped are the pieces the printer says it leaves out.
	Skipped []int `json:"skipped"`
}

// Pieces shows what is on the plate of the print that runs, if it was started here.
func (f *Fleet) Pieces(id string) (Pieces, error) {
	p, err := f.get(id)
	if err != nil {
		return Pieces{}, err
	}
	plan, _ := p.choice()
	if plan == nil {
		return Pieces{}, ErrDoing
	}
	return Pieces{Plan: plan, Skipped: append([]int{}, p.Status().Skipped...)}, nil
}

// Skip leaves a piece out of the rest of the print of a printer, for good.
func (f *Fleet) Skip(ctx context.Context, id string, piece int) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), actionTimeout)
	defer cancel()
	p, err := f.get(id)
	if err != nil {
		return err
	}
	// One at a time, since each command names all the pieces before it too.
	if !p.starting.TryLock() {
		return printer.ErrBusy
	}
	defer p.starting.Unlock()
	plan, skipped := p.choice()
	switch {
	case plan == nil:
		return ErrDoing
	case !slices.Contains(plan.Pieces, piece):
		return ErrPiece
	case !slices.Contains(skipped, piece):
		skipped = append(skipped, piece)
	}
	if len(skipped) == len(plan.Pieces) {
		return ErrLastPiece
	}
	if err := p.Skip(ctx, skipped); err != nil {
		return err
	}
	p.pieces.mu.Lock()
	defer p.pieces.mu.Unlock()
	p.pieces.told = skipped
	return nil
}
