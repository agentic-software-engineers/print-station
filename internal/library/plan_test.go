package library

import (
	"bytes"
	"slices"
	"testing"

	"github.com/agentic-software-engineers/print-station/internal/library/librarytest"
)

func TestAPlanShowsThePiecesOfThePlate(t *testing.T) {
	l := Open(t.TempDir())
	many := make([]int, mostPieces+1)
	for i := range many {
		many[i] = i + 1
	}
	for name, c := range map[string]struct {
		content []byte
		want    []int
	}{
		"two pieces":     {librarytest.Pieces(t, 7, 70000), []int{7, 1, 0, 1, 70000, 1, 0, 1}},
		"a single piece": {librarytest.Pieces(t, 7), nil},
		"too many":       {librarytest.Pieces(t, many...), nil},
		"no picture": {librarytest.Archive(t, map[string]string{
			"Metadata/plate_1.gcode":     "G1",
			"Metadata/slice_info.config": `<config><plate><metadata key="index" value="1"/><object identify_id="1"/><object identify_id="2"/></plate></config>`,
		}), nil},
		"no list": {librarytest.Archive(t, map[string]string{"Metadata/plate_1.gcode": "G1"}), nil},
	} {
		f, err := l.Add(name, bytes.NewReader(c.content))
		if err != nil {
			t.Fatal(err)
		}
		plan, err := l.Plan(f.ID, 1)
		if err != nil || (plan == nil) != (c.want == nil) || plan != nil && !slices.Equal(plan.Runs, c.want) {
			t.Errorf("%s: Plan = %+v and %v, want the runs %v", name, plan, err, c.want)
		}
	}
}
