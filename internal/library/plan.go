package library

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"image/color"
	"image/png"
	"io"
	"os"
	"slices"
	"strconv"
)

const (
	// mostPieces is how many pieces of a plate a printer can tell apart.
	mostPieces = 64
	// planLimit is the longest side of a picture with the pieces. Slicers make them with 512 points.
	planLimit = 2048
)

// Plan is a plate from above, with the pieces on it. The front of the plate is at the bottom.
type Plan struct {
	// Pieces are the numbers the slicer gave the pieces.
	Pieces []int `json:"pieces"`
	Width  int   `json:"width"`
	Height int   `json:"height"`
	// Runs says row by row what the points show: the number of a piece, or 0 for none, and for how many points.
	Runs []int `json:"runs"`
}

// Plan shows which pieces lie on a plate. It is nil when the file does not say so, or when there is nothing to choose.
func (l *Library) Plan(id string, plate int) (*Plan, error) {
	archive, err := l.open(id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = archive.Close() }()
	return planOf(&archive.Reader, plate), nil
}

// PlanIn is Plan for a file that does not stay in the library.
func (l *Library) PlanIn(content io.Reader, plate int) (_ *Plan, err error) {
	if err := os.MkdirAll(l.dir, 0o700); err != nil {
		return nil, err
	}
	incoming, err := os.CreateTemp(l.dir, "*.tmp")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, incoming.Close(), os.Remove(incoming.Name())) }()
	size, err := io.Copy(incoming, io.LimitReader(content, SizeLimit+1))
	if err != nil {
		return nil, err
	}
	if size > SizeLimit {
		return nil, ErrTooLarge
	}
	archive, err := zip.NewReader(incoming, size)
	if err != nil {
		return nil, ErrNotSliced
	}
	return planOf(archive, plate), nil
}

func planOf(archive *zip.Reader, plate int) *Plan {
	plates, err := readPlates(archive)
	if err != nil {
		return nil
	}
	// With a single plate there is no doubt, whatever the printer calls it.
	if len(plates) == 1 {
		plate = plates[0].Number
	}
	listed := readPieces(archive, plate)
	if len(listed) < 2 || len(listed) > mostPieces {
		return nil
	}
	// A file with a single plate of several may call its picture the first. The wrong picture shows none of the pieces.
	for _, number := range []int{plate, 1} {
		if plan := readPlan(archive, number, listed); plan != nil {
			return plan
		}
	}
	return nil
}

// readPieces reads the numbers of the pieces on a plate.
func readPieces(archive *zip.Reader, plate int) []int {
	data, err := readEntry(archive, "Metadata/slice_info.config", aboutLimit)
	if err != nil {
		return nil
	}
	var said struct {
		Plates []struct {
			Values []struct {
				Key   string `xml:"key,attr"`
				Value string `xml:"value,attr"`
			} `xml:"metadata"`
			Objects []struct {
				ID      int    `xml:"identify_id,attr"`
				Skipped string `xml:"skipped,attr"`
			} `xml:"object"`
		} `xml:"plate"`
	}
	if xml.Unmarshal(data, &said) != nil {
		return nil
	}
	var pieces []int
	for _, p := range said.Plates {
		for _, v := range p.Values {
			if v.Key != "index" || v.Value != strconv.Itoa(plate) {
				continue
			}
			for _, o := range p.Objects {
				if o.ID > 0 && o.Skipped != "true" && !slices.Contains(pieces, o.ID) {
					pieces = append(pieces, o.ID)
				}
			}
		}
	}
	return pieces
}

// readPlan reads the picture in which the color of each piece is its number. Every piece must be in it.
func readPlan(archive *zip.Reader, number int, pieces []int) *Plan {
	data, err := readEntry(archive, "Metadata/pick_"+strconv.Itoa(number)+".png", pictureLimit)
	if err != nil {
		return nil
	}
	about, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || about.Width > planLimit || about.Height > planLimit {
		return nil
	}
	picture, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	plan := &Plan{Pieces: pieces, Width: about.Width, Height: about.Height}
	seen := map[int]bool{}
	last := -1
	for y := range about.Height {
		for x := range about.Width {
			c := color.NRGBAModel.Convert(picture.At(x, y)).(color.NRGBA)
			id := int(c.R) | int(c.G)<<8 | int(c.B)<<16
			if c.A == 0 || !slices.Contains(pieces, id) {
				id = 0
			}
			if id != last {
				plan.Runs, last = append(plan.Runs, id, 0), id
				seen[id] = true
			}
			plan.Runs[len(plan.Runs)-1]++
		}
	}
	for _, id := range pieces {
		if !seen[id] {
			return nil
		}
	}
	return plan
}
