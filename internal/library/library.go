// Package library keeps the sliced files that can be printed.
package library

import (
	"archive/zip"
	"bytes"
	"cmp"
	"crypto/rand"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/agentic-software-engineers/print-station/internal/fault"
)

const (
	// SizeLimit is the size of the largest file.
	SizeLimit = 200 << 20
	// The parts of a file have limits of their own, since a small archive can hold something huge.
	pictureLimit = 8 << 20
	aboutLimit   = 4 << 20
	pathsLimit   = 400 << 20
	entryLimit   = 5000
)

// abandoned is how long nothing was written to a file that nobody brings in any more.
const abandoned = time.Hour

// The errors about the files.
var (
	ErrNoFile    = fault.New(fault.ErrNotExist, "file_missing", "there is no such file")
	ErrNoPicture = fault.New(fault.ErrNotExist, "file_picture", "the file holds no picture")
	ErrNotSliced = fault.New(fault.ErrInvalid, "file_not_sliced", "the file is no sliced 3MF file")
	ErrTooLarge  = fault.New(fault.ErrInvalid, "file_too_large", "the file is larger than 200 MB")
)

var (
	idForm    = regexp.MustCompile(`^[a-z2-7]{12}$`)
	platePath = regexp.MustCompile(`^Metadata/plate_([1-9][0-9]{0,2})\.gcode$`)
)

// File is a sliced file and what it says about itself.
type File struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Original is the name the file came with. Files from before Print Station kept it have none.
	Original string    `json:"original,omitempty"`
	Size     int64     `json:"size"`
	Added    time.Time `json:"added"`
	Plates   []Plate   `json:"plates"`
}

// Plate is one print of a file. Seconds and grams are 0 when the file does not name them.
type Plate struct {
	Number  int     `json:"number"`
	Seconds int     `json:"seconds,omitempty"`
	Grams   float64 `json:"grams,omitempty"`
	// Model is the model of printer the plate is sliced for.
	Model string `json:"model,omitempty"`
}

// Library is the folder with the files. Every file lies there beside what is known about it.
type Library struct {
	dir string
}

// Open is the library in a folder, which need not exist yet. Files that were on their way when the program ended are
// cleared away once they are old, since another running program may still write the young ones.
func Open(dir string) *Library {
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		slog.Warn("look for unfinished files", "error", err)
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".tmp") {
			continue
		}
		if about, err := entry.Info(); err != nil || time.Since(about.ModTime()) < abandoned {
			continue
		}
		if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil {
			slog.Warn("clear away an unfinished file", "error", err)
		}
	}
	return &Library{dir: dir}
}

func (l *Library) path(id, ending string) string {
	return filepath.Join(l.dir, id+ending)
}

// Add takes in a file. It must be a 3MF file that holds the paths of at least one plate.
func (l *Library) Add(name string, content io.Reader) (_ File, err error) {
	if err := os.MkdirAll(l.dir, 0o700); err != nil {
		return File{}, err
	}
	incoming, err := os.CreateTemp(l.dir, "*.tmp")
	if err != nil {
		return File{}, err
	}
	defer func() {
		_ = incoming.Close()
		if err != nil {
			err = errors.Join(err, os.Remove(incoming.Name()))
		}
	}()
	size, err := io.Copy(incoming, io.LimitReader(content, SizeLimit+1))
	if err != nil {
		return File{}, err
	}
	if size > SizeLimit {
		return File{}, ErrTooLarge
	}
	archive, err := zip.NewReader(incoming, size)
	if err != nil {
		return File{}, ErrNotSliced
	}
	plates, err := readPlates(archive)
	if err != nil {
		return File{}, err
	}
	f := File{ID: strings.ToLower(rand.Text()[:12]), Name: Title(name), Original: original(name), Size: size, Added: time.Now().UTC(), Plates: plates}
	about, err := json.Marshal(f)
	if err != nil {
		return File{}, err
	}
	if err := errors.Join(incoming.Sync(), incoming.Close()); err != nil {
		return File{}, err
	}
	if err := os.WriteFile(l.path(f.ID, ".json"), about, 0o600); err != nil {
		return File{}, err
	}
	if err := os.Rename(incoming.Name(), l.path(f.ID, ".3mf")); err != nil {
		return File{}, errors.Join(err, os.Remove(l.path(f.ID, ".json")))
	}
	return f, nil
}

// Source is the name the file came with, or else the one for people.
func (f File) Source() string { return cmp.Or(f.Original, f.Name) }

// original is the name of a file without what no name holds.
func original(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(name, ""))
	if utf8.RuneCountInString(name) > 255 {
		name = string([]rune(name)[:255])
	}
	return name
}

// Title makes a name for people from the name of a file.
func Title(name string) string {
	name = strings.Map(func(r rune) rune {
		if r == '_' || unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(name, ""))
	for _, ending := range []string{".3mf", ".gcode"} {
		if len(name) >= len(ending) && strings.EqualFold(name[len(name)-len(ending):], ending) {
			name = name[:len(name)-len(ending)]
		}
	}
	name = strings.Join(strings.Fields(name), " ")
	if utf8.RuneCountInString(name) > 80 {
		name = string([]rune(name)[:80])
	}
	return cmp.Or(name, "3MF")
}

// readPlates finds the plates with paths, in the order of their numbers.
func readPlates(archive *zip.Reader) ([]Plate, error) {
	if len(archive.File) > entryLimit {
		return nil, ErrNotSliced
	}
	about := readAbout(archive)
	var plates []Plate
	for _, entry := range archive.File {
		m := platePath.FindStringSubmatch(entry.Name)
		if m == nil {
			continue
		}
		number, err := strconv.Atoi(m[1])
		if err != nil || entry.UncompressedSize64 > pathsLimit {
			return nil, ErrNotSliced
		}
		plate := about[number]
		plate.Number = number
		plates = append(plates, plate)
	}
	if len(plates) == 0 {
		return nil, ErrNotSliced
	}
	slices.SortFunc(plates, func(a, b Plate) int { return cmp.Compare(a.Number, b.Number) })
	return plates, nil
}

// readAbout reads what the slicer says about the plates, by their numbers. A file may leave it out.
func readAbout(archive *zip.Reader) map[int]Plate {
	plates := map[int]Plate{}
	data, err := readEntry(archive, "Metadata/slice_info.config", aboutLimit)
	if err != nil {
		return plates
	}
	var said struct {
		Plates []struct {
			Values []struct {
				Key   string `xml:"key,attr"`
				Value string `xml:"value,attr"`
			} `xml:"metadata"`
		} `xml:"plate"`
	}
	if xml.Unmarshal(data, &said) != nil {
		return plates
	}
	for _, p := range said.Plates {
		var plate Plate
		for _, v := range p.Values {
			if v.Key == "printer_model_id" {
				plate.Model = v.Value
				continue
			}
			number, err := strconv.ParseFloat(v.Value, 64)
			if err != nil || math.IsNaN(number) || number < 0 || number > 1e9 {
				continue
			}
			switch v.Key {
			case "index":
				plate.Number = int(number)
			case "prediction":
				plate.Seconds = int(number)
			case "weight":
				plate.Grams = number
			}
		}
		plates[plate.Number] = plate
	}
	return plates
}

func readEntry(archive *zip.Reader, name string, limit int64) ([]byte, error) {
	entry, err := archive.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = entry.Close() }()
	data, err := io.ReadAll(io.LimitReader(entry, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, ErrNotSliced
	}
	return data, nil
}

// List is every file, the newest first.
func (l *Library) List() ([]File, error) {
	entries, err := os.ReadDir(l.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return []File{}, nil
	}
	if err != nil {
		return nil, err
	}
	files := []File{}
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok {
			continue
		}
		f, err := l.Get(id)
		if err != nil {
			slog.Warn("leave out a file that cannot be read", "file", entry.Name(), "error", err)
			continue
		}
		files = append(files, f)
	}
	slices.SortFunc(files, func(a, b File) int { return b.Added.Compare(a.Added) })
	return files, nil
}

// Get is one file.
func (l *Library) Get(id string) (File, error) {
	if !idForm.MatchString(id) {
		return File{}, ErrNoFile
	}
	data, err := os.ReadFile(l.path(id, ".json"))
	if errors.Is(err, fs.ErrNotExist) {
		return File{}, ErrNoFile
	}
	if err != nil {
		return File{}, err
	}
	var f File
	return f, json.Unmarshal(data, &f)
}

// Remove deletes a file.
func (l *Library) Remove(id string) error {
	if _, err := l.Get(id); err != nil {
		return err
	}
	return errors.Join(os.Remove(l.path(id, ".json")), os.Remove(l.path(id, ".3mf")))
}

// open opens the archive of a file.
func (l *Library) open(id string) (*zip.ReadCloser, error) {
	if _, err := l.Get(id); err != nil {
		return nil, err
	}
	archive, err := zip.OpenReader(l.path(id, ".3mf"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNoFile
	}
	return archive, err
}

// Content opens a file as it was brought in.
func (l *Library) Content(id string) (io.ReadCloser, error) {
	if _, err := l.Get(id); err != nil {
		return nil, err
	}
	return os.Open(l.path(id, ".3mf"))
}

// Picture is the picture the slicer made of a plate, as a PNG.
func (l *Library) Picture(id string, plate int) ([]byte, error) {
	archive, err := l.open(id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = archive.Close() }()
	picture, err := readEntry(&archive.Reader, "Metadata/plate_"+strconv.Itoa(plate)+".png", pictureLimit)
	if err != nil || !bytes.HasPrefix(picture, []byte("\x89PNG\r\n\x1a\n")) {
		return nil, ErrNoPicture
	}
	return picture, nil
}

// Paths writes the paths of a plate, as G-code. Nothing is written when there is an error of the kind ErrNotExist.
func (l *Library) Paths(id string, plate int, to io.Writer) error {
	archive, err := l.open(id)
	if err != nil {
		return err
	}
	defer func() { _ = archive.Close() }()
	entry, err := archive.Open("Metadata/plate_" + strconv.Itoa(plate) + ".gcode")
	if err != nil {
		return ErrNoFile
	}
	defer func() { _ = entry.Close() }()
	_, err = io.Copy(to, io.LimitReader(entry, pathsLimit))
	return err
}
