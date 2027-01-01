// Package fleet holds the connections to all printers of the settings.
package fleet

import (
	"cmp"
	"context"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/agentic-software-engineers/print-station/internal/bambu"
	"github.com/agentic-software-engineers/print-station/internal/config"
	"github.com/agentic-software-engineers/print-station/internal/fault"
	"github.com/agentic-software-engineers/print-station/internal/printer"
)

// The errors about the printers of the settings.
var (
	ErrNoPrinter = fault.New(fault.ErrNotExist, "printer_missing", "there is no such printer")
	ErrMaker     = fault.New(fault.ErrInvalid, "printer_maker", "this maker of printers is unknown")
	ErrName      = fault.New(fault.ErrInvalid, "printer_name", "a printer needs a name of at most 40 characters")
	ErrHost      = fault.New(fault.ErrInvalid, "printer_host", "the address of a printer is an IP address or the name of a device")
	ErrCode      = fault.New(fault.ErrInvalid, "printer_code", "the access code is missing, too long or has characters no code has")
)

var (
	hostName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)
	// accessCode has no spaces and no line breaks, which would end a command to the printer.
	accessCode = regexp.MustCompile(`^[!-~]{1,32}$`)
	other      = regexp.MustCompile(`[^a-z0-9]+`)
	// spelled writes the German letters the way addresses do.
	spelled = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss")
)

// Maker reaches the printers of one company.
type Maker struct {
	// Name is what the company is called.
	Name string
	// Find checks how a printer is reached and gives its serial number.
	Find func(ctx context.Context, p config.Printer) (string, error)
	// Connect starts a connection.
	Connect func(p config.Printer) printer.Printer
}

// Makers are the companies Print Station knows, by the type in the settings.
var Makers = map[string]Maker{
	bambu.Type: {
		Name: "Bambu Lab",
		Find: func(ctx context.Context, p config.Printer) (string, error) {
			return bambu.Find(ctx, address(p))
		},
		Connect: func(p config.Printer) printer.Printer {
			return bambu.Connect(address(p))
		},
	},
}

func address(p config.Printer) bambu.Address {
	return bambu.Address{Host: p.Host, Serial: p.Serial, AccessCode: p.AccessCode}
}

// View is a printer the way the web page and the interface show it, without its access code.
type View struct {
	ID     string         `json:"id"`
	Name   string         `json:"name"`
	Status printer.Status `json:"status"`
	// Skippable says whether a single piece of the print can be left out.
	Skippable bool `json:"skippable,omitempty"`
	// Heating says whether the printer heats up, and WaitsFor names another one that has to finish that first.
	Heating  bool   `json:"heating,omitempty"`
	WaitsFor string `json:"waitsFor,omitempty"`
}

// connection is an open connection to a printer. All entries that reach it the same way share it.
type connection struct {
	printer.Printer
	// starting is held while a print is started or a file is deleted. Connections to the same printer at different
	// addresses share it.
	starting *sync.Mutex
	pieces   pieces
}

// Fleet is every printer with its connection.
type Fleet struct {
	store  *config.Store
	makers map[string]Maker

	mu   sync.RWMutex
	open map[string]*connection
	// sending is held by every file on its way to a printer or into the library, and wholly by an update.
	sending sync.RWMutex
	// heat is held from the look at the other printers until a print has started, so two do not start at once.
	heat sync.Mutex
	// history is held while the list of the prints is read or written.
	history sync.Mutex
}

// Open connects to every printer of the settings.
func Open(store *config.Store, makers map[string]Maker) (*Fleet, error) {
	f := &Fleet{store: store, makers: makers, open: map[string]*connection{}}
	for _, p := range store.Get().Printers {
		maker, ok := makers[p.Type]
		if !ok {
			f.Close()
			return nil, fmt.Errorf("the settings name the printer %q of the unknown type %q", p.Name, p.Type)
		}
		f.open[p.ID] = f.connect(maker, p)
	}
	return f, nil
}

// Choice is a company to choose from.
type Choice struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

// Makers lists the companies, in the order of their names.
func (f *Fleet) Makers() []Choice {
	choices := []Choice{}
	for kind, maker := range f.makers {
		choices = append(choices, Choice{Type: kind, Name: maker.Name})
	}
	slices.SortFunc(choices, func(a, b Choice) int { return strings.Compare(a.Name, b.Name) })
	return choices
}

// serialOf is the serial number of a printer that is connected already. It answers already, so
// it need not take another connection just to say so.
func (f *Fleet) serialOf(p config.Printer) (string, bool) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	for _, held := range f.store.Get().Printers {
		open, ok := f.open[held.ID]
		if ok && held.Type == p.Type && held.Host == p.Host && held.AccessCode == p.AccessCode && open.Status().State != printer.Offline {
			return held.Serial, true
		}
	}
	return "", false
}

// connect opens a connection. A printer that is there more than once has one connection for all entries with the same
// address and code, so each knows about a print that was started on another. The caller holds the lock.
func (f *Fleet) connect(maker Maker, p config.Printer) *connection {
	starting := new(sync.Mutex)
	for _, held := range f.store.Get().Printers {
		open, ok := f.open[held.ID]
		if !ok || held.Type != p.Type || held.Serial != p.Serial {
			continue
		}
		if held.Host == p.Host && held.AccessCode == p.AccessCode {
			return open
		}
		starting = open.starting
	}
	return &connection{Printer: maker.Connect(p), starting: starting}
}

// Close ends every connection.
func (f *Fleet) Close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, p := range f.open {
		p.Close()
		delete(f.open, id)
	}
}

// List shows every printer, in the order of the settings.
func (f *Fleet) List() []View {
	f.mu.RLock()
	defer f.mu.RUnlock()
	views := []View{}
	settings := f.store.Get()
	for _, p := range settings.Printers {
		open, ok := f.open[p.ID]
		if !ok {
			continue
		}
		status := open.Status()
		view := View{ID: p.ID, Name: p.Name, Status: status, Skippable: open.skippable(), Heating: heating(status)}
		if settings.HeatOne {
			view.WaitsFor = f.heaterAmong(settings.Printers, open)
		}
		views = append(views, view)
	}
	return views
}

// Get shows one printer.
func (f *Fleet) Get(id string) (View, error) {
	for _, v := range f.List() {
		if v.ID == id {
			return v, nil
		}
	}
	return View{}, ErrNoPrinter
}

// Picture is a recent picture of the camera of a printer.
func (f *Fleet) Picture(ctx context.Context, id string) ([]byte, error) {
	p, err := f.get(id)
	if err != nil {
		return nil, err
	}
	return p.Picture(ctx)
}

// Add checks that a printer answers, saves it and connects to it. The serial number and the ID are found on the way.
func (f *Fleet) Add(ctx context.Context, p config.Printer) (View, error) {
	p.Name, p.Host, p.AccessCode = strings.TrimSpace(p.Name), strings.TrimSpace(p.Host), strings.TrimSpace(p.AccessCode)
	maker, ok := f.makers[p.Type]
	if !ok {
		return View{}, ErrMaker
	}
	if p.Name == "" || utf8.RuneCountInString(p.Name) > 40 || strings.ContainsFunc(p.Name, unicode.IsControl) {
		return View{}, ErrName
	}
	if _, err := netip.ParseAddr(p.Host); err != nil && !hostName.MatchString(p.Host) {
		return View{}, ErrHost
	}
	if !accessCode.MatchString(p.AccessCode) {
		return View{}, ErrCode
	}
	serial, ok := f.serialOf(p)
	if !ok {
		var err error
		if serial, err = maker.Find(ctx, p); err != nil {
			return View{}, err
		}
	}
	p.Serial = serial
	f.mu.Lock()
	defer f.mu.Unlock()
	err := f.store.Update(func(c *config.Config) error {
		p.ID = freeID(p.Name, c.Printers)
		c.Printers = append(c.Printers, p)
		return nil
	})
	if err != nil {
		return View{}, err
	}
	open := f.connect(maker, p)
	f.open[p.ID] = open
	return View{ID: p.ID, Name: p.Name, Status: open.Status()}, nil
}

// Remove forgets a printer.
func (f *Fleet) Remove(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	open, ok := f.open[id]
	if !ok {
		return ErrNoPrinter
	}
	err := f.store.Update(func(c *config.Config) error {
		c.Printers = slices.DeleteFunc(c.Printers, func(p config.Printer) bool { return p.ID == id })
		return nil
	})
	if err != nil {
		return err
	}
	delete(f.open, id)
	for _, other := range f.open {
		if other == open {
			return nil
		}
	}
	open.Close()
	return nil
}

// word turns a name into small letters, digits and dashes. Nothing may be left of it.
func word(name string) string {
	return strings.Trim(other.ReplaceAllString(spelled.Replace(strings.ToLower(name)), "-"), "-")
}

// freeID turns a name into a word for addresses that no other printer has.
func freeID(name string, held []config.Printer) string {
	base := cmp.Or(word(name), "printer")
	id := base
	for n := 2; slices.ContainsFunc(held, func(p config.Printer) bool { return p.ID == id }); n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	return id
}
