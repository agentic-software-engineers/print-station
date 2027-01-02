package bambu

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/agentic-software-engineers/print-station/internal/printer"
)

const (
	// slotsKey is where the printer reports its AMS units, which change the rolls.
	slotsKey = "ams"
	// slotsPerUnit is how many rolls a usual unit holds.
	slotsPerUnit = 4
	// usualUnits is how many units with four rolls there can be.
	usualUnits = 4
	// liteUnit is the number of the AMS Lite at an A2L. Its four slots count on from liteSlot.
	liteUnit = 16
	liteSlot = 24
	// singleUnit is the number of the first unit with a single roll. Its slot has the same number.
	singleUnit = 128
	// lastUnit is the highest number of such a unit.
	lastUnit = 135
)

var trayColor = regexp.MustCompile(`^[0-9A-Fa-f]{8}$`)

// join puts a report about the units into the one before, since the printer may send only what changed.
func join(before, now json.RawMessage) json.RawMessage {
	var a, b any
	if now == nil || json.Unmarshal(now, &b) != nil {
		return before
	}
	if before == nil || json.Unmarshal(before, &a) != nil {
		return now
	}
	joined, err := json.Marshal(joinValues(a, b))
	if err != nil {
		return now
	}
	return joined
}

func joinValues(a, b any) any {
	switch b := b.(type) {
	case map[string]any:
		a, ok := a.(map[string]any)
		if !ok || bare(b) {
			return b
		}
		for key, value := range b {
			a[key] = joinValues(a[key], value)
		}
		return a
	case []any:
		a, ok := a.([]any)
		if !ok {
			return b
		}
		return joinLists(a, b)
	}
	return b
}

// bare says whether nothing but a number stands for a slot. That is how the printer reports one without a roll.
func bare(slot map[string]any) bool {
	for key := range slot {
		if key != "id" && key != "state" {
			return false
		}
	}
	return slot["id"] != nil
}

// joinLists joins the entries with the same ID. A list of anything else is replaced.
func joinLists(a, b []any) []any {
	idOf := func(entry any) any {
		if m, ok := entry.(map[string]any); ok {
			return m["id"]
		}
		return nil
	}
	for _, entry := range b {
		id := idOf(entry)
		if id == nil {
			return b
		}
		known := false
		for i := range a {
			if idOf(a[i]) == id {
				a[i], known = joinValues(a[i], entry), true
			}
		}
		if !known {
			a = append(a, entry)
		}
	}
	return a
}

// slots lists the places for rolls in all units.
func (r report) slots() []printer.Slot {
	said := value[struct {
		Units []struct {
			ID    string `json:"id"`
			Trays []struct {
				ID    string `json:"id"`
				Type  string `json:"tray_type"`
				Color string `json:"tray_color"`
			} `json:"tray"`
		} `json:"ams"`
		// The bits of these say which units and which rolls are there.
		UnitBits string `json:"ams_exist_bits"`
		TrayBits string `json:"tray_exist_bits"`
	}](r, slotsKey)
	if said == nil {
		return nil
	}
	units, unitsErr := strconv.ParseUint(said.UnitBits, 16, 64)
	trays, traysErr := strconv.ParseUint(said.TrayBits, 16, 64)
	var slots []printer.Slot
	several := 0
	for _, unit := range said.Units {
		number, err := strconv.Atoi(unit.ID)
		usual := number >= 0 && number < usualUnits
		lite, single := number == liteUnit, number >= singleUnit && number <= lastUnit
		if err != nil || !usual && !lite && !single || usual && unitsErr == nil && units>>number&1 == 0 {
			continue
		}
		several++
		for _, tray := range unit.Trays {
			place, err := strconv.Atoi(tray.ID)
			if err != nil || place < 0 || place >= slotsPerUnit || single && place > 0 {
				continue
			}
			slot := printer.Slot{ID: number, Unit: several, Place: place + 1, Type: strings.TrimSpace(tray.Type), Empty: tray.Type == ""}
			if lite {
				slot.ID = liteSlot + place
			}
			if usual {
				slot.ID = number*slotsPerUnit + place
				if traysErr == nil {
					slot.Empty = trays>>slot.ID&1 == 0
				}
			}
			// The last two digits say how clear the filament is.
			if trayColor.MatchString(tray.Color) && slot.Type != "" {
				slot.Color = "#" + strings.ToLower(tray.Color[:6])
			}
			if slot.Empty {
				slot.Type, slot.Color = "", ""
			}
			slots = append(slots, slot)
		}
	}
	if several == 1 {
		for i := range slots {
			slots[i].Unit = 0
		}
	}
	return slots
}
