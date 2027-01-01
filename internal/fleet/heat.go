package fleet

import (
	"github.com/agentic-software-engineers/print-station/internal/config"
	"github.com/agentic-software-engineers/print-station/internal/fault"
	"github.com/agentic-software-engineers/print-station/internal/printer"
)

// ErrHeating is the error of a print that would heat up beside another one.
var ErrHeating = fault.New(fault.ErrExists, "print_heating", "another printer is heating up, try again in a few minutes")

// A bed or a nozzle swings a little around its temperature, and a nozzle cools down when it changes the filament.
const (
	bedSwing    = 3
	nozzleSwing = 20
)

// heating says whether a printer heats up. That begins with the print and lasts until the first layer, since the bed and
// the nozzle heat one after the other, with pauses between.
func heating(s printer.Status) bool {
	if s.State == printer.Offline || s.State == printer.Unknown {
		return false
	}
	if s.State == printer.Preparing || s.State == printer.Printing && s.Layer != nil && *s.Layer == 0 {
		return true
	}
	return below(s.Bed, s.BedTarget, bedSwing) || below(s.Nozzle, s.NozzleTarget, nozzleSwing)
}

func below(now, target *float64, swing float64) bool {
	return now != nil && target != nil && *target > 0 && *now < *target-swing
}

// heater is the name of another printer that heats up, or empty. Without the setting, printers may heat up together.
func (f *Fleet) heater(p *connection) string {
	settings := f.store.Get()
	if !settings.HeatOne {
		return ""
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.heaterAmong(settings.Printers, p)
}

// heaterAmong looks through the printers. The caller holds the lock.
func (f *Fleet) heaterAmong(printers []config.Printer, p *connection) string {
	for _, held := range printers {
		// The same printer may be there at two addresses.
		if open, ok := f.open[held.ID]; ok && open.starting != p.starting && heating(open.Status()) {
			return held.Name
		}
	}
	return ""
}
