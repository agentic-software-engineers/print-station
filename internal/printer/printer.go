// Package printer says what Print Station needs from a printer, whichever company made it.
package printer

import (
	"context"
	"time"

	"github.com/agentic-software-engineers/print-station/internal/fault"
)

// State is what a printer is doing.
type State string

// The states of a printer.
const (
	Offline   State = "offline"
	Unknown   State = "unknown"
	Idle      State = "idle"
	Preparing State = "preparing"
	Printing  State = "printing"
	Paused    State = "paused"
	Finished  State = "finished"
	Failed    State = "failed"
)

// The errors every kind of printer reports alike.
var (
	ErrUnreachable = fault.New(fault.ErrUnavailable, "printer_unreachable", "the printer does not answer")
	ErrAccess      = fault.New(fault.ErrDenied, "printer_access", "the printer refuses the access code")
	ErrNoPicture   = fault.New(fault.ErrUnavailable, "camera_unavailable", "the camera of the printer sends no picture")
	ErrOther       = fault.New(fault.ErrInvalid, "printer_other", "the device at this address is not the expected printer")
)

// Status is what a printer says about itself. A value the printer has not sent yet is nil.
type Status struct {
	State        State      `json:"state"`
	Job          string     `json:"job,omitempty"`
	Progress     *int       `json:"progress,omitempty"`
	FinishAt     *time.Time `json:"finishAt,omitempty"`
	Layer        *int       `json:"layer,omitempty"`
	Layers       *int       `json:"layers,omitempty"`
	Nozzle       *float64   `json:"nozzle,omitempty"`
	NozzleTarget *float64   `json:"nozzleTarget,omitempty"`
	Bed          *float64   `json:"bed,omitempty"`
	BedTarget    *float64   `json:"bedTarget,omitempty"`
	// Errors are the codes of the maker for what is wrong right now.
	Errors []string `json:"errors,omitempty"`
}

// Printer is a printer Print Station is connected to.
type Printer interface {
	// Status is the last known status, without asking the printer.
	Status() Status
	// Picture is a recent picture of the camera, as a JPEG.
	Picture(ctx context.Context) ([]byte, error)
	// Close ends the connection.
	Close()
}
