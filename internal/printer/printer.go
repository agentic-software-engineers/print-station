// Package printer says what Print Station needs from a printer, whichever company made it.
package printer

import (
	"context"
	"io"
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

// Free says whether a printer in this state can start a print.
func (s State) Free() bool {
	return s == Idle || s == Finished || s == Failed
}

// The errors every kind of printer reports alike.
var (
	ErrUnreachable = fault.New(fault.ErrUnavailable, "printer_unreachable", "the printer does not answer")
	ErrAccess      = fault.New(fault.ErrDenied, "printer_access", "the printer refuses the access code")
	ErrNoPicture   = fault.New(fault.ErrUnavailable, "camera_unavailable", "the camera of the printer sends no picture")
	ErrStorage     = fault.New(fault.ErrUnavailable, "printer_storage", "the storage of the printer cannot be used, is there a card in it?")
	ErrNoStored    = fault.New(fault.ErrNotExist, "stored_missing", "there is no such file on the printer")
	ErrBusy        = fault.New(fault.ErrExists, "printer_busy", "the printer is busy")
	ErrNoAnswer    = fault.New(fault.ErrUnavailable, "printer_no_answer", "the printer did not answer the command, take a look at it")
	ErrRefused     = fault.New(fault.ErrUnavailable, "printer_refused", "the printer refused the command")
	ErrDeveloper   = fault.New(fault.ErrDenied, "printer_developer", "the printer only takes commands from here in its developer mode")
	ErrOther       = fault.New(fault.ErrInvalid, "printer_other", "the device at this address is not the expected printer")
)

// Status is what a printer says about itself. A value the printer has not sent yet is nil.
type Status struct {
	State State  `json:"state"`
	Job   string `json:"job,omitempty"`
	// File is the name of the file that prints, and Plate its plate, as far as the printer tells.
	File  string `json:"file,omitempty"`
	Plate int    `json:"plate,omitempty"`
	// Round is another number for every print since the connection began.
	Round        int        `json:"-"`
	Progress     *int       `json:"progress,omitempty"`
	FinishAt     *time.Time `json:"finishAt,omitempty"`
	Layer        *int       `json:"layer,omitempty"`
	Layers       *int       `json:"layers,omitempty"`
	Nozzle       *float64   `json:"nozzle,omitempty"`
	NozzleTarget *float64   `json:"nozzleTarget,omitempty"`
	Bed          *float64   `json:"bed,omitempty"`
	BedTarget    *float64   `json:"bedTarget,omitempty"`
	// Skipped are the numbers of the pieces the printer leaves out of this print.
	Skipped []int `json:"skipped,omitempty"`
	// Errors are the codes of the maker for what is wrong right now.
	Errors []string `json:"errors,omitempty"`
}

// Stored is a file to print on the storage of a printer.
type Stored struct {
	Path string `json:"path"`
	// Name is the name for people.
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// Job is a print of a file on the storage of a printer.
type Job struct {
	Path, Name string
	Plate      int
}

// Printer is a printer Print Station is connected to.
type Printer interface {
	// Status is the last known status, without asking the printer.
	Status() Status
	// Picture is a recent picture of the camera, as a JPEG.
	Picture(ctx context.Context) ([]byte, error)
	// Model is the name sliced files have for the model, or empty when it is not known.
	Model() string
	// Stored lists the files to print on the storage of the printer.
	Stored(ctx context.Context) ([]Stored, error)
	// Free is how many bytes the storage has left. Not every printer tells.
	Free(ctx context.Context) (size int64, ok bool)
	// Fetch copies a file from the storage of the printer.
	Fetch(ctx context.Context, path string, to io.Writer) error
	// Send copies a file to the storage of the printer and gives its path there.
	Send(ctx context.Context, name string, content io.Reader) (string, error)
	// Delete removes a file from the storage of the printer.
	Delete(ctx context.Context, path string) error
	// Start prints a file on the storage of the printer.
	Start(ctx context.Context, job Job) error
	// Mine says whether the print that runs is the last one Start began, and not one from elsewhere.
	Mine() bool
	// Skip leaves pieces out of the rest of the print, for good. It takes the numbers of all of them, also of those that
	// are left out already.
	Skip(ctx context.Context, pieces []int) error
	// Pause holds the print.
	Pause(ctx context.Context) error
	// Resume goes on with a paused print.
	Resume(ctx context.Context) error
	// Stop ends the print for good.
	Stop(ctx context.Context) error
	// Close ends the connection.
	Close()
}
