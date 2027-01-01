package bambu

import (
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/agentic-software-engineers/print-station/internal/printer"
)

// report is what the printer has said so far. It sends everything when asked, and later only what changed.
type report map[string]json.RawMessage

// freeKey is how newer printers call the space that is left on the card, in units of 1024 bytes.
const freeKey = "tl_external_free_kb"

// platePath is a plate that a printer has unpacked. Then it does not name the file.
var platePath = regexp.MustCompile(`/plate_([1-9][0-9]{0,2})\.gcode$`)

// states translates the states of Bambu Lab.
var states = map[string]printer.State{
	"IDLE":    printer.Idle,
	"PREPARE": printer.Preparing,
	"SLICING": printer.Preparing,
	"RUNNING": printer.Printing,
	"PAUSE":   printer.Paused,
	"FINISH":  printer.Finished,
	"FAILED":  printer.Failed,
}

// merge takes in a message of the printer and says whether it was about the print.
func (r report) merge(message []byte) bool {
	var said struct {
		Print report `json:"print"`
	}
	if json.Unmarshal(message, &said) != nil || said.Print == nil {
		return false
	}
	slots := join(r[slotsKey], said.Print[slotsKey])
	maps.Copy(r, said.Print)
	if slots != nil {
		r[slotsKey] = slots
	}
	// Later reports replace what stands around this value, and may leave it out.
	device := value[struct {
		Cam map[string]json.RawMessage `json:"cam"`
	}](said.Print, "device")
	if device != nil && device.Cam[freeKey] != nil {
		r[freeKey] = device.Cam[freeKey]
	}
	return true
}

// status reads the report. The time is the one the report came in at.
func (r report) status(at time.Time) printer.Status {
	s := printer.Status{State: printer.Unknown}
	if state := value[string](r, "gcode_state"); state != nil {
		if known, ok := states[*state]; ok {
			s.State = known
		}
	}
	s.Nozzle, s.NozzleTarget = value[float64](r, "nozzle_temper"), value[float64](r, "nozzle_target_temper")
	s.Bed, s.BedTarget = value[float64](r, "bed_temper"), value[float64](r, "bed_target_temper")
	s.Errors = r.errors()
	for _, code := range s.Errors {
		s.Problems = append(s.Problems, problem(code))
	}
	s.Slots = r.slots()
	s.Light = r.light()
	// The printer keeps the values of the last print. They only say something while there is one.
	if s.State == printer.Idle || s.State == printer.Unknown {
		return s
	}
	if job := value[string](r, "subtask_name"); job != nil {
		s.Job = *job
	}
	s.File, s.Plate = r.file()
	// A print that was started at the printer may have no name.
	if s.Job == "" {
		s.Job = strings.TrimSuffix(strings.TrimSuffix(s.File, ".3mf"), ".gcode")
	}
	s.Progress = value[int](r, "mc_percent")
	s.Layer, s.Layers = value[int](r, "layer_num"), value[int](r, "total_layer_num")
	if skipped := value[[]int](r, "s_obj"); skipped != nil {
		s.Skipped = *skipped
	}
	if left := value[int](r, "mc_remaining_time"); left != nil && *left > 0 && s.State == printer.Printing {
		finish := at.Add(time.Duration(*left) * time.Minute)
		s.FinishAt = &finish
	}
	return s
}

// file is the name of the file that prints and the number of its plate. What the printer does not tell is empty or 0.
func (r report) file() (name string, plate int) {
	// The number comes with quotes or without.
	if raw, err := strconv.Atoi(strings.Trim(string(r["plate_idx"]), `"`)); err == nil && raw > 0 {
		plate = raw
	}
	said := value[string](r, "gcode_file")
	if said == nil {
		return "", plate
	}
	if m := platePath.FindStringSubmatch(*said); m != nil {
		plate, _ = strconv.Atoi(m[1])
	}
	if name = path.Base(*said); !strings.EqualFold(path.Ext(name), ".3mf") {
		name = ""
	}
	return name, plate
}

// light says whether the light is on, or nil when the printer tells of none.
func (r report) light() *bool {
	lights := value[[]struct{ Node, Mode string }](r, "lights_report")
	if lights == nil {
		return nil
	}
	for _, l := range *lights {
		if l.Node == lamp {
			on := l.Mode != "off"
			return &on
		}
	}
	return nil
}

// healthPrefix stands before the codes of the health system of the printer.
const healthPrefix = "HMS "

// errors are the codes the way Bambu Lab writes them in its help pages.
func (r report) errors() []string {
	var codes []string
	if code := value[uint32](r, "print_error"); code != nil && *code != 0 {
		codes = append(codes, fmt.Sprintf("%04X-%04X", *code>>16, *code&0xffff))
	}
	hints := value[[]struct {
		Attr uint32 `json:"attr"`
		Code uint32 `json:"code"`
	}](r, "hms")
	if hints != nil {
		for _, h := range *hints {
			codes = append(codes, fmt.Sprintf(healthPrefix+"%04X-%04X-%04X-%04X", h.Attr>>16, h.Attr&0xffff, h.Code>>16, h.Code&0xffff))
		}
	}
	return codes
}

// value reads one value of the report, or nil where it is missing or of another type.
func value[T any](r report, key string) *T {
	raw, ok := r[key]
	if !ok || string(raw) == "null" {
		return nil
	}
	var v T
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	return &v
}
