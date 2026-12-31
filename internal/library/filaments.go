package library

import (
	"archive/zip"
	"encoding/json"
	"encoding/xml"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// mostFilaments is more than any printer takes, so a broken file cannot ask for a huge list.
const mostFilaments = 64

var filamentColor = regexp.MustCompile(`^#[0-9A-Fa-f]{6}`)

// Filament is one a plate is printed with.
type Filament struct {
	// ID counts all filaments of the file from 1, also the ones this plate does without.
	ID int `json:"id"`
	// Type is the material, such as PLA, and Color looks like #ff0000. Both can be empty.
	Type  string `json:"type,omitempty"`
	Color string `json:"color,omitempty"`
	// Grams is how much of it the plate takes, and 0 when the file does not name it.
	Grams float64 `json:"grams,omitempty"`
}

// Filaments are the ones a plate is printed with, and how many the whole file has. Both are empty when the file does
// not say so.
func (l *Library) Filaments(id string, plate int) (used []Filament, all int, err error) {
	archive, err := l.open(id)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = archive.Close() }()
	used = readFilaments(&archive.Reader, plate)
	for _, f := range used {
		all = max(all, f.ID)
	}
	var settings struct {
		Colors []string `json:"filament_colour"` //nolint:misspell // The slicer spells it this way.
	}
	if data, err := readEntry(&archive.Reader, "Metadata/project_settings.config", aboutLimit); err == nil && json.Unmarshal(data, &settings) == nil {
		all = max(all, min(len(settings.Colors), mostFilaments))
	}
	return used, all, nil
}

// grams reads a weight, and gives 0 for one that makes no sense.
func grams(said string) float64 {
	number, err := strconv.ParseFloat(said, 64)
	if err != nil || math.IsNaN(number) || number < 0 || number > 1e6 {
		return 0
	}
	return number
}

func readFilaments(archive *zip.Reader, plate int) []Filament {
	used := []Filament{}
	data, err := readEntry(archive, "Metadata/slice_info.config", aboutLimit)
	if err != nil {
		return used
	}
	var said struct {
		Plates []struct {
			Values []struct {
				Key   string `xml:"key,attr"`
				Value string `xml:"value,attr"`
			} `xml:"metadata"`
			Filaments []struct {
				ID    int    `xml:"id,attr"`
				Type  string `xml:"type,attr"`
				Color string `xml:"color,attr"`
				Grams string `xml:"used_g,attr"`
			} `xml:"filament"`
		} `xml:"plate"`
	}
	if xml.Unmarshal(data, &said) != nil {
		return used
	}
	for _, p := range said.Plates {
		for _, v := range p.Values {
			if v.Key != "index" || v.Value != strconv.Itoa(plate) {
				continue
			}
			for _, f := range p.Filaments {
				if f.ID > 0 && f.ID <= mostFilaments {
					used = append(used, Filament{ID: f.ID, Type: strings.TrimSpace(f.Type), Color: strings.ToLower(filamentColor.FindString(f.Color)), Grams: grams(f.Grams)})
				}
			}
		}
	}
	return used
}
