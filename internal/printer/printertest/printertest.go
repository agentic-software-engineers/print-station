// Package printertest plays a printer of no company for the tests.
package printertest

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/agentic-software-engineers/print-station/internal/printer"
)

// Printer is a printer that does what it is told.
type Printer struct {
	// Kind is the model it is.
	Kind string
	// Foreign says that its print was started elsewhere.
	Foreign bool
	// Warms says that a print begins with heating up.
	Warms bool
	// File and Job are what it says about its print.
	File, Job string
	// Slots are its places for rolls.
	Slots []printer.Slot

	// Lamp is its light, and nil when it has none.
	Lamp *bool

	mu    sync.Mutex
	state printer.State
	files map[string]string
	did   []string
	skip  []int
	round int
	ended bool
}

// New is an idle printer with the given files on its storage, by their paths.
func New(files map[string]string) *Printer {
	return &Printer{state: printer.Idle, files: files}
}

// Set puts the printer into a state.
func (p *Printer) Set(state printer.State) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.state = state
}

// Next begins another print, as someone at the printer does.
func (p *Printer) Next() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.state, p.skip = printer.Printing, nil
	p.round++
}

// Did is what the printer was told, in order.
func (p *Printer) Did() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.did, ", ")
}

func (p *Printer) do(what string, state printer.State) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.did, p.state = append(p.did, what), state
	return nil
}

// Status has only a state and the skipped pieces.
func (p *Printer) Status() printer.Status {
	p.mu.Lock()
	defer p.mu.Unlock()
	return printer.Status{State: p.state, Skipped: p.skip, File: p.File, Job: p.Job, Round: p.round, Slots: p.Slots, Light: p.Lamp}
}

// Picture has only the beginning of one.
func (p *Printer) Picture(context.Context) ([]byte, error) { return []byte{0xff, 0xd8}, nil }

// Model is Kind.
func (p *Printer) Model() string { return p.Kind }

// Stored lists the files.
func (p *Printer) Stored(context.Context) ([]printer.Stored, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	stored := []printer.Stored{}
	for path, content := range p.files {
		stored = append(stored, printer.Stored{Path: path, Size: int64(len(content))})
	}
	return stored, nil
}

// Free is always the same.
func (p *Printer) Free(context.Context) (int64, bool) { return 5_000_000, true }

// Fetch copies a file from the storage.
func (p *Printer) Fetch(ctx context.Context, path string, to io.Writer) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p.mu.Lock()
	content := p.files[path]
	p.did = append(p.did, "fetch "+path)
	p.mu.Unlock()
	_, err := io.WriteString(to, content)
	return err
}

// Send keeps a file.
func (p *Printer) Send(_ context.Context, name string, content io.Reader) (string, error) {
	got, err := io.ReadAll(content)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.files["/"+name] = string(got)
	p.did = append(p.did, "send /"+name)
	return "/" + name, err
}

// Delete forgets a file.
func (p *Printer) Delete(ctx context.Context, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.files, path)
	p.did = append(p.did, "delete "+path)
	return nil
}

// Start prints.
func (p *Printer) Start(_ context.Context, job printer.Job) error {
	what := "start " + job.Path
	if job.Slots != nil {
		what += fmt.Sprint(" from ", job.Slots)
	}
	if p.Warms {
		return p.do(what, printer.Preparing)
	}
	return p.do(what, printer.Printing)
}

// Mine is not Foreign.
func (p *Printer) Mine() bool { return !p.Foreign }

// Skip leaves out pieces.
func (p *Printer) Skip(_ context.Context, pieces []int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.did, p.skip = append(p.did, fmt.Sprint("skip ", pieces)), pieces
	return nil
}

// Pause holds the print.
func (p *Printer) Pause(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return p.do("pause", printer.Paused)
}

// Resume goes on.
func (p *Printer) Resume(context.Context) error { return p.do("resume", printer.Printing) }

// Stop ends the print.
func (p *Printer) Stop(context.Context) error { return p.do("stop", printer.Failed) }

// Light switches Lamp.
func (p *Printer) Light(_ context.Context, on bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.did, p.Lamp = append(p.did, fmt.Sprint("light ", on)), &on
	return nil
}

// Close remembers that it was called.
func (p *Printer) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ended = true
}

// Closed says whether the connection was closed.
func (p *Printer) Closed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ended
}
