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
	// Slots are the places for rolls that the printer changes between by itself.
	Slots []Slot `json:"slots,omitempty"`
	// Light says whether the light is on, and is nil when the printer tells of none.
	Light *bool `json:"light,omitempty"`
	// Errors are the codes of the maker for what is wrong right now.
	Errors []string `json:"errors,omitempty"`
	// Problems say what the errors mean, one for each and in the same order.
	Problems []Problem `json:"problems,omitempty"`
}

// Problem is what an error of the maker means.
type Problem struct {
	Code string      `json:"code"`
	Kind ProblemKind `json:"kind"`
	// Help is the page of the maker about it. {language} in it stands for the code of a language, such as "en".
	Help string `json:"help,omitempty"`
}

// ProblemKind is a problem as a person sees it, the same for every maker.
type ProblemKind string

// The problems that have words of their own, and one for the rest.
const (
	// OtherProblem is one that has no words of its own.
	OtherProblem     ProblemKind = "other"
	FilamentEmpty    ProblemKind = "filament-empty"
	FilamentSwitched ProblemKind = "filament-switched"
	FilamentBroken   ProblemKind = "filament-broken"
	FilamentStuck    ProblemKind = "filament-stuck"
	CutterStuck      ProblemKind = "cutter-stuck"
	TagUnread        ProblemKind = "tag-unread"
	AMSUnreachable   ProblemKind = "ams-unreachable"
	NozzleClogged    ProblemKind = "nozzle-clogged"
	NozzleDirty      ProblemKind = "nozzle-dirty"
	NozzleMissing    ProblemKind = "nozzle-missing"
	NozzleDiffers    ProblemKind = "nozzle-differs"
	HeatWrong        ProblemKind = "heat-wrong"
	PlateMissing     ProblemKind = "plate-missing"
	PlateDiffers     ProblemKind = "plate-differs"
	BedOccupied      ProblemKind = "bed-occupied"
	Blocked          ProblemKind = "blocked"
	PrintLooksWrong  ProblemKind = "print-looks-wrong"
	WastePiledUp     ProblemKind = "waste-piled-up"
	CoverOff         ProblemKind = "cover-off"
	DoorOpen         ProblemKind = "door-open"
	FanSlow          ProblemKind = "fan-slow"
	PowerLost        ProblemKind = "power-lost"
	PausedByHand     ProblemKind = "paused-by-hand"
	Canceled         ProblemKind = "canceled"
	FileUnreadable   ProblemKind = "file-unreadable"
	FileDiffers      ProblemKind = "file-differs"
	CardMissing      ProblemKind = "card-missing"
	CardFull         ProblemKind = "card-full"
	CardBroken       ProblemKind = "card-broken"
	NoInternet       ProblemKind = "no-internet"
	NeedsRestart     ProblemKind = "needs-restart"
)

// ProblemKinds are all of them.
var ProblemKinds = []ProblemKind{
	OtherProblem,
	FilamentEmpty,
	FilamentSwitched,
	FilamentBroken,
	FilamentStuck,
	CutterStuck,
	TagUnread,
	AMSUnreachable,
	NozzleClogged,
	NozzleDirty,
	NozzleMissing,
	NozzleDiffers,
	HeatWrong,
	PlateMissing,
	PlateDiffers,
	BedOccupied,
	Blocked,
	PrintLooksWrong,
	WastePiledUp,
	CoverOff,
	DoorOpen,
	FanSlow,
	PowerLost,
	PausedByHand,
	Canceled,
	FileUnreadable,
	FileDiffers,
	CardMissing,
	CardFull,
	CardBroken,
	NoInternet,
	NeedsRestart,
}

// Slot is a place for a roll of filament.
type Slot struct {
	// ID is what the printer calls the slot. People count the places of each unit from 1, and Unit is 0 when there is one.
	ID    int  `json:"id"`
	Unit  int  `json:"unit,omitempty"`
	Place int  `json:"place"`
	Empty bool `json:"empty,omitempty"`
	// Type is the material, such as PLA, and Color looks like #ff0000. Both are empty when the printer does not know them.
	Type  string `json:"type,omitempty"`
	Color string `json:"color,omitempty"`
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
	// Slots has the slot for each filament of the file, in their order, and -1 for one the plate does without. Without any
	// the printer takes the roll outside.
	Slots []int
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
	// Light turns the light on or off.
	Light(ctx context.Context, on bool) error
	// Close ends the connection.
	Close()
}
