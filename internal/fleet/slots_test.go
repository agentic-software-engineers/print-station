package fleet

import (
	"errors"
	"testing"

	"github.com/agentic-software-engineers/print-station/internal/library/librarytest"
	"github.com/agentic-software-engineers/print-station/internal/printer"
	"github.com/agentic-software-engineers/print-station/internal/printer/printertest"
)

func TestEveryFilamentNeedsASlotWithARoll(t *testing.T) {
	one, two := map[string]string{}, map[string]string{}
	for files, list := range map[*map[string]string]string{
		&one: `<filament id="1" type="PLA" color="#FF0000"/>`,
		&two: `<filament id="1" type="PLA" color="#FF0000"/><filament id="3" type="PLA" color="#0000FF"/>`,
	} {
		*files = map[string]string{
			"Metadata/plate_1.gcode":           "G1",
			"Metadata/slice_info.config":       `<config><plate><metadata key="index" value="1"/>` + list + `</plate></config>`,
			"Metadata/project_settings.config": `{"filament_colour":["#FF0000","#00FF00","#0000FF","#FFFFFF"]}`, //nolint:misspell // The slicer spells it this way.
		}
	}
	for name, c := range map[string]struct {
		content map[string]string
		slots   map[int]int
		want    string
	}{
		"one from outside":           {one, nil, "start /a.gcode.3mf"},
		"one from a slot":            {one, map[int]int{1: 2}, "start /a.gcode.3mf from [2 -1 -1 -1]"},
		"one from an empty slot":     {one, map[int]int{1: 1}, ""},
		"two from slots":             {two, map[int]int{1: 2, 3: 0}, "start /a.gcode.3mf from [2 -1 0 -1]"},
		"two from outside":           {two, nil, ""},
		"two with one slot":          {two, map[int]int{1: 2}, ""},
		"two with another filament":  {two, map[int]int{1: 2, 2: 0}, ""},
		"two with a slot that lacks": {two, map[int]int{1: 2, 3: 9}, ""},
	} {
		p := printertest.New(map[string]string{})
		p.Slots = []printer.Slot{{ID: 0, Place: 1, Type: "PLA"}, {ID: 1, Place: 2, Empty: true}, {ID: 2, Place: 3}}
		f, files := station(t, p)
		id := add(t, files, "a.3mf", string(librarytest.Archive(t, c.content)))

		err := f.Print(t.Context(), "mini", Order{File: id, Plate: 1, Slots: c.slots}, files)

		if c.want == "" {
			if got := p.Did(); !errors.Is(err, ErrSlots) || got != "" {
				t.Errorf("%s: the printer did %q with the error %v, want nothing and %v", name, got, err, ErrSlots)
			}
			continue
		}
		if got, want := p.Did(), "send /a.gcode.3mf, "+c.want; err != nil || got != want {
			t.Errorf("%s: the printer did %q with the error %v, want %q", name, got, err, want)
		}
	}
}
