package fleet

import (
	"slices"

	"github.com/agentic-software-engineers/print-station/internal/fault"
	"github.com/agentic-software-engineers/print-station/internal/library"
	"github.com/agentic-software-engineers/print-station/internal/printer"
)

// ErrSlots is the error of a print whose filaments have no roll.
var ErrSlots = fault.New(fault.ErrInvalid, "print_slots", "every filament of the file needs a slot with a roll")

// Order is a print someone wants.
type Order struct {
	File  string
	Plate int
	// Slots has the slot of the printer for each filament of the plate, by the ID of the filament. Without any, the
	// printer takes the roll outside, which works for a single filament.
	Slots map[int]int
}

// slotsFor puts the chosen slots into the order of the filaments. It turns down slots the printer has no roll in. Whether
// the material and the color fit is up to the one who chose, since the printer may not know them.
func slotsFor(order Order, files *library.Library, status printer.Status) ([]int, error) {
	used, all, err := files.Filaments(order.File, order.Plate)
	if err != nil {
		return nil, err
	}
	if len(order.Slots) == 0 && len(used) < 2 {
		return nil, nil
	}
	if len(order.Slots) != len(used) {
		return nil, ErrSlots
	}
	slots := slices.Repeat([]int{-1}, all)
	for _, filament := range used {
		id, ok := order.Slots[filament.ID]
		if !ok || !slices.ContainsFunc(status.Slots, func(s printer.Slot) bool { return s.ID == id && !s.Empty }) {
			return nil, ErrSlots
		}
		slots[filament.ID-1] = id
	}
	return slots, nil
}
