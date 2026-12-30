package fleet

import (
	"context"
	"io"
	"log/slog"
	"path"
	"slices"
	"sync"
	"time"

	"github.com/agentic-software-engineers/print-station/internal/fault"
	"github.com/agentic-software-engineers/print-station/internal/library"
	"github.com/agentic-software-engineers/print-station/internal/printer"
)

// The errors about the pieces of a print.
var (
	ErrPiece     = fault.New(fault.ErrNotExist, "piece_missing", "the print has no such piece")
	ErrNoPieces  = fault.New(fault.ErrNotExist, "piece_unknown", "the pieces of this print are not known")
	ErrLastPiece = fault.New(fault.ErrInvalid, "piece_last", "this is the last piece, so stop the print instead")
)

// lookTimeout is how long it may take to find out what a printer prints.
const lookTimeout = 5 * time.Minute

// running tells one print of a printer from the others.
type running struct {
	round, plate int
	file, name   string
}

func runningOf(s printer.Status) running {
	return running{round: s.Round, plate: s.Plate, file: s.File, name: s.Job}
}

// pieces are the things on the plate of a print.
type pieces struct {
	// looking is held by the one who finds out what prints.
	looking sync.Mutex

	mu sync.Mutex
	// ours says that the plan is the one of the last print that was started here. Otherwise it is the one of the print in
	// of, if known.
	ours, known bool
	of          running
	plan        *library.Plan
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
	p.ours, p.known, p.plan, p.told = true, false, plan, nil
}

// found remembers the pieces of a print from elsewhere.
func (p *pieces) found(of running, plan *library.Plan) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ours, p.known, p.of, p.plan, p.told = false, true, of, plan, nil
}

func halfway(s printer.Status) bool { return s.State == printer.Printing || s.State == printer.Paused }

// choice gives the pieces of the print that runs and the ones that are left out. The plan is nil when there is nothing
// to choose, and known is false as long as nobody looked.
func (c *connection) choice() (plan *library.Plan, skipped []int, known bool) {
	status := c.Status()
	if !halfway(status) {
		return nil, nil, true
	}
	mine := c.Mine()
	c.pieces.mu.Lock()
	defer c.pieces.mu.Unlock()
	started := c.pieces.ours && mine
	looked := c.pieces.known && c.pieces.of == runningOf(status)
	if !started && !looked {
		return nil, nil, false
	}
	if c.pieces.plan == nil {
		return nil, nil, true
	}
	for _, id := range c.pieces.plan.Pieces {
		if slices.Contains(status.Skipped, id) || slices.Contains(c.pieces.told, id) {
			skipped = append(skipped, id)
		}
	}
	return c.pieces.plan, skipped, true
}

// recognize finds the file of the print that runs, on the storage of the printer, and reads its pieces.
func (c *connection) recognize(ctx context.Context, files *library.Library) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), lookTimeout)
	defer cancel()
	c.pieces.looking.Lock()
	defer c.pieces.looking.Unlock()
	if _, _, known := c.choice(); known {
		return nil
	}
	status := c.Status()
	stored, err := c.Stored(ctx)
	if err != nil {
		return err
	}
	at, ok := printed(status, stored)
	if !ok {
		slog.Info("the file of a print is not clear", "file", status.File, "job", status.Job, "plate", status.Plate, "stored", len(stored))
		c.pieces.found(runningOf(status), nil)
		return nil
	}
	plan, err := c.read(ctx, at, status.Plate, files)
	if err != nil {
		return err
	}
	// Reading takes a while. The answer counts for the print it is about, whatever runs by now.
	c.pieces.found(runningOf(status), plan)
	return nil
}

// printed finds the one file a print can come from. With two of them it is better to choose none, since the numbers of
// one file mean other pieces in another.
func printed(status printer.Status, stored []printer.Stored) (printer.Stored, bool) {
	fits := func(s printer.Stored) bool { return path.Base(s.Path) == status.File }
	if status.File == "" {
		fits = func(s printer.Stored) bool {
			title := library.Title(path.Base(s.Path))
			return status.Job != "" && (title == library.Title(status.Job) || word(title) != "" && word(title) == word(status.Job))
		}
	}
	var found []printer.Stored
	for _, s := range stored {
		if fits(s) {
			found = append(found, s)
		}
	}
	if len(found) != 1 {
		return printer.Stored{}, false
	}
	return found[0], true
}

// read gives the pieces in a file on the storage of the printer, which is copied only when the library lacks it.
func (c *connection) read(ctx context.Context, at printer.Stored, plate int, files *library.Library) (*library.Plan, error) {
	held, err := files.List()
	if err != nil {
		return nil, err
	}
	for _, file := range held {
		if same(file, at) {
			return files.Plan(file.ID, plate)
		}
	}
	out, in := io.Pipe()
	go func() { in.CloseWithError(c.Fetch(ctx, at.Path, in)) }()
	plan, err := files.PlanIn(out, plate)
	_ = out.Close()
	return plan, err
}

// skippable says whether a piece can be chosen, or whether it is worth a look.
func (c *connection) skippable() bool {
	plan, skipped, known := c.choice()
	return !known || plan != nil && len(plan.Pieces)-len(skipped) > 1
}

// Pieces are the things on the plate of a print.
type Pieces struct {
	*library.Plan
	// Skipped are the pieces the printer says it leaves out.
	Skipped []int `json:"skipped"`
}

// Pieces shows what is on the plate of the print that runs. For a print from elsewhere it looks for its file first.
func (f *Fleet) Pieces(ctx context.Context, id string, files *library.Library) (Pieces, error) {
	p, err := f.get(id)
	if err != nil {
		return Pieces{}, err
	}
	if !halfway(p.Status()) {
		return Pieces{}, ErrDoing
	}
	if err := p.recognize(ctx, files); err != nil {
		return Pieces{}, err
	}
	plan, _, _ := p.choice()
	if plan == nil {
		return Pieces{}, ErrNoPieces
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
	plan, skipped, _ := p.choice()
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
