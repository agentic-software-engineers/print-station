package bambu

import (
	"context"
	"encoding/json"
	"maps"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/agentic-software-engineers/print-station/internal/printer"
)

const (
	// answerTimeout is how long the printer may take to answer a command.
	answerTimeout = 15 * time.Second
	// startTimeout is how long a print may take to show up in the reports.
	startTimeout = 90 * time.Second
)

// models are the names of the models inside sliced files, by the first letters of the serial number.
var models = map[string]string{"030": "N1", "039": "N2S", "01S": "C11", "01P": "C12", "00M": "BL-P001", "00W": "BL-P002"}

// Model is the name of the model in sliced files, or empty when it is not known.
func (p *Printer) Model() string {
	return models[p.address.Serial[:min(3, len(p.address.Serial))]]
}

// answer is what the printer says to a command.
type answer struct {
	Sequence string `json:"sequence_id"`
	Result   string `json:"result"`
	Reason   string `json:"reason"`
}

// Start prints a plate of a file on the card.
func (p *Printer) Start(ctx context.Context, job printer.Job) error {
	if err := checkPath(job.Path); err != nil {
		return err
	}
	card := "file:///sdcard"
	if model := p.Model(); model == "BL-P001" || model == "BL-P002" {
		card = "file:///mnt/sdcard"
	}
	// The same way as Bambu Studio: the place in the list is the filament of the file, and the value the slot.
	var mapping any = ""
	if len(job.Slots) > 0 {
		mapping = job.Slots
	}
	err := p.command(ctx, "project_file", map[string]any{
		"param":        "Metadata/plate_" + strconv.Itoa(job.Plate) + ".gcode",
		"url":          card + job.Path,
		"file":         path.Base(job.Path),
		"subtask_name": job.Name,
		// Prints from the home network have no number in the cloud.
		"project_id": "0", "profile_id": "0", "task_id": "0", "subtask_id": "0", "md5": "",
		"bed_type": "auto", "flow_cali": false, "vibration_cali": true, "layer_inspect": false,
		// Both spellings are around.
		"bed_leveling": true, "bed_levelling": true, //nolint:misspell // See above.
		"timelapse": false, "use_ams": len(job.Slots) > 0, "ams_mapping": mapping,
	})
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.started, p.job, p.ran = time.Now(), job.Name, false
	// The pieces of the last print say nothing about this one.
	delete(p.report, "s_obj")
	return nil
}

// Skip leaves pieces out of the rest of the print.
func (p *Printer) Skip(ctx context.Context, pieces []int) error {
	return p.command(ctx, "skip_objects", map[string]any{"obj_list": pieces})
}

// Pause holds the print.
func (p *Printer) Pause(ctx context.Context) error { return p.command(ctx, "pause", nil) }

// Resume goes on with a paused print.
func (p *Printer) Resume(ctx context.Context) error { return p.command(ctx, "resume", nil) }

// Stop ends the print for good.
func (p *Printer) Stop(ctx context.Context) error {
	if err := p.command(ctx, "stop", nil); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.started = time.Time{}
	return nil
}

// command sends a command and waits for the answer of the printer to it.
func (p *Printer) command(ctx context.Context, name string, values map[string]any) error {
	if !p.client.IsConnectionOpen() {
		return printer.ErrUnreachable
	}
	ctx, cancel := context.WithTimeout(ctx, answerTimeout)
	defer cancel()
	p.mu.Lock()
	p.sequence++
	sequence := strconv.Itoa(p.sequence)
	said := make(chan answer, 1)
	p.waiting[sequence] = said
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(p.waiting, sequence)
	}()

	body := map[string]any{}
	if values == nil {
		body["param"] = ""
	}
	maps.Copy(body, values)
	body["command"], body["sequence_id"] = name, sequence
	message, err := json.Marshal(map[string]any{"print": body})
	if err != nil {
		return err
	}
	// Sent at most once: a command that arrives late would come as a surprise.
	p.client.Publish(p.topic("request"), 0, false, message)
	select {
	case got := <-said:
		return got.err()
	case <-ctx.Done():
		return printer.ErrNoAnswer
	}
}

// err is the error in an answer, and nil when the printer agreed.
func (a answer) err() error {
	if strings.EqualFold(a.Result, "success") {
		return nil
	}
	// Newer printers only take signed commands, unless their developer mode is on.
	if strings.Contains(strings.ToLower(a.Reason), "verif") {
		return printer.ErrDeveloper
	}
	return printer.ErrRefused
}

// answered hands an answer to the command that waits for it. The caller holds the lock.
func (p *Printer) answered(message []byte) bool {
	var said struct {
		Print answer `json:"print"`
	}
	if json.Unmarshal(message, &said) != nil || said.Print.Result == "" {
		return false
	}
	if waiting, ok := p.waiting[said.Print.Sequence]; ok {
		delete(p.waiting, said.Print.Sequence)
		waiting <- said.Print
	}
	return true
}
