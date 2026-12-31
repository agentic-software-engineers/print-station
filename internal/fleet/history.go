package fleet

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/agentic-software-engineers/print-station/internal/config"
	"github.com/agentic-software-engineers/print-station/internal/library"
)

// Printed is a print that was started here. It holds all it needs itself, so it outlives its file.
type Printed struct {
	// File is the name of the file the way it came in.
	File string `json:"file"`
	// Printer is the name the printer had then.
	Printer string `json:"printer"`
	// Date is when the print started.
	Date      time.Time  `json:"date"`
	Filaments []Material `json:"filaments"`
}

// Material is a filament of a print the way the file names it. The color is the one chosen in the slicer, and the grams
// are what it reckons for the whole print.
type Material struct {
	Type  string  `json:"type,omitempty"`
	Color string  `json:"color,omitempty"`
	Grams float64 `json:"grams,omitempty"`
}

// History lists the prints of all printers that were started here, the latest first.
func (f *Fleet) History() ([]Printed, error) {
	f.history.Lock()
	defer f.history.Unlock()
	prints, err := readHistory(f.historyPath())
	if err != nil {
		return nil, err
	}
	slices.Reverse(prints)
	return prints, nil
}

// remember writes down a print that has started. The print runs already, so an error only ends up in the log.
func (f *Fleet) remember(id string, file library.File, used []library.Filament) {
	entry := Printed{File: file.Source(), Printer: id, Date: time.Now().UTC().Truncate(time.Second), Filaments: []Material{}}
	for _, p := range f.store.Get().Printers {
		if p.ID == id {
			entry.Printer = p.Name
		}
	}
	for _, filament := range used {
		entry.Filaments = append(entry.Filaments, Material{Type: filament.Type, Color: filament.Color, Grams: filament.Grams})
	}
	f.history.Lock()
	defer f.history.Unlock()
	at := f.historyPath()
	// A file nobody can read is not written over, since a person may still save what is in it.
	prints, err := readHistory(at)
	if err == nil {
		var data []byte
		if data, err = json.MarshalIndent(append(prints, entry), "", "    "); err == nil {
			err = config.WriteFile(at, append(data, '\n'))
		}
	}
	if err != nil {
		slog.Error("write down a print", "error", err)
	}
}

func (f *Fleet) historyPath() string {
	return filepath.Join(f.store.Folder(), "prints.json")
}

func readHistory(at string) ([]Printed, error) {
	prints := []Printed{}
	data, err := os.ReadFile(at)
	if errors.Is(err, fs.ErrNotExist) {
		return prints, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &prints); err != nil {
		return nil, fmt.Errorf("read %s: %w", at, err)
	}
	return prints, nil
}
