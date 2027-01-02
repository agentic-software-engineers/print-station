package bambu

import (
	"slices"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/print-station/internal/bambu/bambutest"
	"github.com/agentic-software-engineers/print-station/internal/printer"
)

func TestTheAMSLiteOfAnA2LHasNumbersOfItsOwn(t *testing.T) {
	p := &Printer{report: report{}}

	p.hear([]byte(`{"print":{"gcode_state":"IDLE","ams":{"ams":[{"id":"16","tray":[{"id":"0"},{"id":"2","tray_type":"PLA","tray_color":"FF0000FF"}]}],"ams_exist_bits":"10000","tray_exist_bits":"4"}}}`))

	want := []printer.Slot{{ID: 24, Place: 1, Empty: true}, {ID: 26, Place: 3, Type: "PLA", Color: "#ff0000"}}
	if got := p.current().Slots; !slices.Equal(got, want) {
		t.Errorf("the slots are %+v, want %+v", got, want)
	}
}

func TestTheSlotsFollowTheReports(t *testing.T) {
	p := &Printer{report: report{}}
	for _, step := range []struct {
		name, said string
		want       []printer.Slot
	}{
		{
			"all of them", `{"ams":[{"id":"0","tray":[{"id":"0","tray_type":"PLA","tray_color":"FF0000FF"},{"id":"1"},{"id":"2","tray_type":"","tray_color":"00000000"}]}],"ams_exist_bits":"1","tray_exist_bits":"5"}`,
			[]printer.Slot{{ID: 0, Place: 1, Type: "PLA", Color: "#ff0000"}, {ID: 1, Place: 2, Empty: true}, {ID: 2, Place: 3}},
		},
		{
			"only a color", `{"ams":[{"id":"0","tray":[{"id":"0","tray_color":"0000FFFF"}]}]}`,
			[]printer.Slot{{ID: 0, Place: 1, Type: "PLA", Color: "#0000ff"}, {ID: 1, Place: 2, Empty: true}, {ID: 2, Place: 3}},
		},
		{
			"a roll taken out", `{"ams":[{"id":"0","tray":[{"id":"0"}]}],"tray_exist_bits":"4"}`,
			[]printer.Slot{{ID: 0, Place: 1, Empty: true}, {ID: 1, Place: 2, Empty: true}, {ID: 2, Place: 3}},
		},
		{
			"a second unit", `{"ams":[{"id":"0","tray":[]},{"id":"1","tray":[{"id":"3","tray_type":"PETG","tray_color":"FFFFFFFF"}]}],"ams_exist_bits":"3","tray_exist_bits":"80"}`,
			[]printer.Slot{{ID: 0, Unit: 1, Place: 1, Empty: true}, {ID: 1, Unit: 1, Place: 2, Empty: true}, {ID: 2, Unit: 1, Place: 3, Empty: true}, {ID: 7, Unit: 2, Place: 4, Type: "PETG", Color: "#ffffff"}},
		},
		{"no unit any more", `{"ams_exist_bits":"0"}`, nil},
	} {
		p.hear([]byte(`{"print":{"gcode_state":"IDLE","ams":` + step.said + `}}`))
		if got := p.current().Slots; !slices.Equal(got, step.want) {
			t.Errorf("%s: the slots are %+v, want %+v", step.name, got, step.want)
		}
	}
}

func TestAPrintNamesTheSlotOfEachFilament(t *testing.T) {
	fake := bambutest.Start(t, bambutest.Serial)
	p := connected(t, fake, "IDLE")

	if err := p.Start(t.Context(), printer.Job{Path: "/vase.3mf", Name: "Vase", Plate: 1, Slots: []int{2, -1, 0}}); err != nil {
		t.Fatal(err)
	}

	if sent := fake.Requests()[1]; !strings.Contains(sent, `"ams_mapping":[2,-1,0]`) || !strings.Contains(sent, `"use_ams":true`) {
		t.Errorf("the printer got %s, want the slots 2, none and 0", sent)
	}
}
