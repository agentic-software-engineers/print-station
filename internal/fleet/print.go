package fleet

import (
	"cmp"
	"context"
	"io"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/agentic-software-engineers/print-station/internal/fault"
	"github.com/agentic-software-engineers/print-station/internal/library"
	"github.com/agentic-software-engineers/print-station/internal/printer"
)

// transferTimeout is how long copying a file to or from a printer may take.
const transferTimeout = 15 * time.Minute

// actionTimeout is how long anything else a printer does may take.
const actionTimeout = time.Minute

// ending is the ending of sliced files.
const ending = ".gcode.3mf"

// The errors about a print.
var (
	ErrModel = fault.New(fault.ErrInvalid, "file_model", "the file is sliced for another model of printer")
	ErrPlate = fault.New(fault.ErrNotExist, "file_plate", "the file has no such plate")
	ErrDoing = fault.New(fault.ErrInvalid, "printer_action", "the printer cannot do this right now")
	// ErrSending is the error of an update while a file is on its way.
	ErrSending = fault.New(fault.ErrExists, "update_sending", "a file is on its way")
	// ErrUpdate is the error of a print during an update.
	ErrUpdate = fault.New(fault.ErrExists, "update_runs", "Print Station is being updated")
)

func (f *Fleet) get(id string) (*connection, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if open, ok := f.open[id]; ok {
		return open, nil
	}
	return nil, ErrNoPrinter
}

// Stored lists the files to print on the storage of a printer.
func (f *Fleet) Stored(ctx context.Context, id string) ([]printer.Stored, error) {
	p, err := f.get(id)
	if err != nil {
		return nil, err
	}
	stored, err := p.Stored(ctx)
	if err != nil {
		return nil, err
	}
	for i, s := range stored {
		stored[i].Name = library.Title(path.Base(s.Path))
	}
	slices.SortFunc(stored, func(a, b printer.Stored) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.Path, b.Path))
	})
	return stored, nil
}

// Fetch copies a file from the storage of a printer into the library. A file that is there already is not copied again.
func (f *Fleet) Fetch(ctx context.Context, id, from string, files *library.Library) (library.File, error) {
	// The copy goes on when the page that asked for it closes.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), transferTimeout)
	defer cancel()
	done, err := f.Copying()
	if err != nil {
		return library.File{}, err
	}
	defer done()
	p, err := f.get(id)
	if err != nil {
		return library.File{}, err
	}
	s, err := find(ctx, p, from)
	if err != nil {
		return library.File{}, err
	}
	if s.Size > library.SizeLimit {
		return library.File{}, library.ErrTooLarge
	}
	held, err := files.List()
	if err != nil {
		return library.File{}, err
	}
	for _, file := range held {
		if same(file, s) {
			return file, nil
		}
	}
	out, in := io.Pipe()
	go func() { in.CloseWithError(p.Fetch(ctx, from, in)) }()
	file, err := files.Add(path.Base(from), out)
	// This ends a copy the library did not take to its end.
	_ = out.Close()
	return file, err
}

// find gives a file on the storage of a printer by its path.
func find(ctx context.Context, p printer.Printer, at string) (printer.Stored, error) {
	stored, err := p.Stored(ctx)
	if err != nil {
		return printer.Stored{}, err
	}
	i := slices.IndexFunc(stored, func(s printer.Stored) bool { return s.Path == at })
	if i < 0 {
		return printer.Stored{}, printer.ErrNoStored
	}
	return stored[i], nil
}

// Download copies a file from the storage of a printer to someone. The size is told before the first byte.
func (f *Fleet) Download(ctx context.Context, id, from string, tell func(size int64), to io.Writer) error {
	p, err := f.get(id)
	if err != nil {
		return err
	}
	s, err := find(ctx, p, from)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, transferTimeout)
	defer cancel()
	tell(s.Size)
	return p.Fetch(ctx, from, to)
}

// Delete removes a file from the storage of a printer. A printer that prints may still need its files.
func (f *Fleet) Delete(ctx context.Context, id, name string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), actionTimeout)
	defer cancel()
	p, err := f.get(id)
	if err != nil {
		return err
	}
	if !p.starting.TryLock() {
		return printer.ErrBusy
	}
	defer p.starting.Unlock()
	if err := f.free(p); err != nil {
		return err
	}
	return p.Delete(ctx, name)
}

// Print sends a plate of a file to a printer and starts it. Someone has to look first whether the bed is empty.
func (f *Fleet) Print(ctx context.Context, id string, order Order, files *library.Library) error {
	p, err := f.get(id)
	if err != nil {
		return err
	}
	file, err := files.Get(order.File)
	if err != nil {
		return err
	}
	if err := fits(file, order.Plate, p.Model()); err != nil {
		return err
	}
	done, err := f.Copying()
	if err != nil {
		return err
	}
	defer done()
	// Only one print at a time gets past here, and it looks at the state itself.
	if !p.starting.TryLock() {
		return printer.ErrBusy
	}
	defer p.starting.Unlock()
	if err := f.free(p); err != nil {
		return err
	}
	// This saves the copy. What counts is the look right before the start.
	if f.heater(p) != "" {
		return ErrHeating
	}
	// The print goes on when the page that started it closes.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), transferTimeout)
	defer cancel()
	if _, err := slotsFor(order, files, p.Status()); err != nil {
		return err
	}
	at, err := bring(ctx, p, file, files)
	if err != nil {
		return err
	}
	// Copying takes a while, and someone may have started a print at the printer.
	if err := f.free(p); err != nil {
		return err
	}
	// Someone may have taken out a roll as well.
	slots, err := slotsFor(order, files, p.Status())
	if err != nil {
		return err
	}
	used, _, err := files.Filaments(order.File, order.Plate)
	if err != nil {
		return err
	}
	f.heat.Lock()
	defer f.heat.Unlock()
	if f.heater(p) != "" {
		return ErrHeating
	}
	p.pieces.begin(file, order.Plate, files)
	if err := p.Start(ctx, printer.Job{Path: at, Name: file.Name, Plate: order.Plate, Slots: slots}); err != nil {
		return err
	}
	f.remember(id, file, used)
	return nil
}

// Send copies a file to a printer without printing it. It replaces a file with the same name.
func (f *Fleet) Send(ctx context.Context, id, fileID string, files *library.Library) error {
	p, err := f.get(id)
	if err != nil {
		return err
	}
	file, err := files.Get(fileID)
	if err != nil {
		return err
	}
	// One plate for this model is enough, since the choice comes later.
	if !slices.ContainsFunc(file.Plates, func(plate library.Plate) bool { return fits(file, plate.Number, p.Model()) == nil }) {
		return ErrModel
	}
	done, err := f.Copying()
	if err != nil {
		return err
	}
	defer done()
	if !p.starting.TryLock() {
		return printer.ErrBusy
	}
	defer p.starting.Unlock()
	if err := f.free(p); err != nil {
		return err
	}
	// The copy goes on when the page that asked for it closes.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), transferTimeout)
	defer cancel()
	_, err = bring(ctx, p, file, files)
	return err
}

// Free is how many bytes the storage of a printer has left, if it tells.
func (f *Fleet) Free(ctx context.Context, id string) (size int64, ok bool, err error) {
	p, err := f.get(id)
	if err != nil {
		return 0, false, err
	}
	size, ok = p.Free(ctx)
	return size, ok, nil
}

// Copying keeps an update away from a file on its way until the given function is called. It fails during an update.
func (f *Fleet) Copying() (done func(), err error) {
	if !f.sending.TryRLock() {
		return nil, ErrUpdate
	}
	return f.sending.RUnlock, nil
}

// Hold keeps new prints and copies from starting until the given function is called. It fails while a file is on its
// way. Prints that run already go on in their printers.
func (f *Fleet) Hold() (release func(), err error) {
	if !f.sending.TryLock() {
		return nil, ErrSending
	}
	return f.sending.Unlock, nil
}

func fits(file library.File, number int, model string) error {
	for _, plate := range file.Plates {
		if plate.Number != number {
			continue
		}
		if plate.Model != "" && model != "" && plate.Model != model {
			return ErrModel
		}
		return nil
	}
	return ErrPlate
}

// free says whether a printer can start a print, going by all connections to it.
func (f *Fleet) free(p *connection) error {
	switch state := p.Status().State; {
	case state == printer.Offline || state == printer.Unknown:
		return printer.ErrUnreachable
	case !state.Free():
		return printer.ErrBusy
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	for _, same := range f.open {
		if same.starting != p.starting {
			continue
		}
		if state := same.Status().State; state != printer.Offline && state != printer.Unknown && !state.Free() {
			return printer.ErrBusy
		}
	}
	return nil
}

// bring copies a file to the storage of a printer and gives its path there. It takes the place of one with the same name,
// so what prints is surely this file.
func bring(ctx context.Context, p printer.Printer, file library.File, files *library.Library) (string, error) {
	stored, err := p.Stored(ctx)
	if err != nil {
		return "", err
	}
	name := storedName(file) + ending
	// One that came from elsewhere may spell its name in another way. New files go to the first folder only.
	i := slices.IndexFunc(stored, func(s printer.Stored) bool {
		folder, held := path.Split(s.Path)
		return folder == "/" && (strings.EqualFold(held, name) || library.Title(held) == file.Name)
	})
	if i >= 0 {
		name = path.Base(stored[i].Path)
	}
	content, err := files.Content(file.ID)
	if err != nil {
		return "", err
	}
	defer func() { _ = content.Close() }()
	return p.Send(ctx, name, content)
}

// storedName is the name a file gets on a printer, without its ending.
func storedName(file library.File) string {
	return cmp.Or(word(file.Name), file.ID)
}

// same says whether a file of the library lies on the storage of a printer, going by its name and size.
func same(file library.File, s printer.Stored) bool {
	title := library.Title(path.Base(s.Path))
	return s.Size == file.Size && (title == file.Name || strings.TrimSuffix(word(title), "-"+file.ID) == storedName(file))
}

// ErrLight is the error of a light that is not there.
var ErrLight = fault.New(fault.ErrInvalid, "printer_light", "this printer tells of no light")

// Light turns the light of a printer on or off.
func (f *Fleet) Light(ctx context.Context, id string, on bool) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), actionTimeout)
	defer cancel()
	p, err := f.get(id)
	if err != nil {
		return err
	}
	switch s := p.Status(); {
	case s.State == printer.Offline:
		return printer.ErrUnreachable
	case s.Light == nil:
		return ErrLight
	}
	return p.Light(ctx, on)
}

// Act pauses, resumes or stops the print of a printer.
func (f *Fleet) Act(ctx context.Context, id, action string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), actionTimeout)
	defer cancel()
	p, err := f.get(id)
	if err != nil {
		return err
	}
	state := p.Status().State
	switch {
	case action == "pause" && state == printer.Printing:
		return p.Pause(ctx)
	case action == "resume" && state == printer.Paused:
		return p.Resume(ctx)
	case action == "stop" && (state == printer.Printing || state == printer.Paused || state == printer.Preparing):
		return p.Stop(ctx)
	}
	return ErrDoing
}
