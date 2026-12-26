package library

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/print-station/internal/library/librarytest"
)

const (
	png   = "\x89PNG\r\n\x1a\n"
	about = `<config><plate><metadata key="index" value="2"/><metadata key="prediction" value="3660"/><metadata key="weight" value="12.5"/><metadata key="printer_model_id" value="N1"/></plate></config>`
)

func add(t *testing.T, l *Library, name string, entries map[string]string) (File, error) {
	t.Helper()
	return l.Add(name, bytes.NewReader(librarytest.Archive(t, entries)))
}

func TestAFileIsKeptWithWhatItSaysAboutItself(t *testing.T) {
	l := Open(t.TempDir() + "/files")
	f, err := add(t, l, "Little_dragon.gcode.3mf", map[string]string{
		"Metadata/plate_2.gcode": "G1 X2", "Metadata/plate_1.gcode": "G1 X1", "Metadata/plate_1.png": png,
		"Metadata/slice_info.config": about,
	})
	if err != nil {
		t.Fatal(err)
	}

	files, err := l.List()

	if err != nil || len(files) != 1 || files[0].Name != "Little dragon" || len(files[0].Plates) != 2 {
		t.Fatalf("List = %+v and %v, want the dragon with two plates", files, err)
	}
	if got, want := files[0].Plates[1], (Plate{Number: 2, Seconds: 3660, Grams: 12.5, Model: "N1"}); got != want {
		t.Errorf("the second plate is %+v, want %+v", got, want)
	}
	if picture, err := l.Picture(f.ID, 1); err != nil || string(picture) != png {
		t.Errorf("Picture = %q and %v, want the picture", picture, err)
	}
	if _, err := l.Picture(f.ID, 2); !errors.Is(err, ErrNoPicture) {
		t.Errorf("a plate without a picture gives %v, want %v", err, ErrNoPicture)
	}
	var paths strings.Builder
	if err := l.Paths(f.ID, 2, &paths); err != nil || paths.String() != "G1 X2" {
		t.Errorf("Paths = %q and %v, want the paths of the plate", paths.String(), err)
	}
	if err := l.Paths(f.ID, 3, &paths); !errors.Is(err, ErrNoFile) {
		t.Errorf("a missing plate gives %v, want %v", err, ErrNoFile)
	}
}

func TestWhatIsNotSlicedLeavesNothingBehind(t *testing.T) {
	dir := t.TempDir()
	l := Open(dir)

	_, project := add(t, l, "project.3mf", map[string]string{"3D/3dmodel.model": "<model/>"})
	_, text := l.Add("notes.txt", strings.NewReader("no archive"))

	if !errors.Is(project, ErrNotSliced) || !errors.Is(text, ErrNotSliced) {
		t.Errorf("a project gives %v and a text %v, want %v", project, text, ErrNotSliced)
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
		t.Errorf("the folder holds %v and %v, want nothing", left, err)
	}
}

func TestARemovedFileIsGone(t *testing.T) {
	dir := t.TempDir()
	l := Open(dir)
	f, err := add(t, l, "a.3mf", map[string]string{"Metadata/plate_1.gcode": ""})
	if err != nil {
		t.Fatal(err)
	}

	if err := l.Remove(f.ID); err != nil {
		t.Fatal(err)
	}

	if err := l.Remove(f.ID); !errors.Is(err, ErrNoFile) {
		t.Errorf("removing it again gives %v, want %v", err, ErrNoFile)
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
		t.Errorf("the folder holds %v and %v, want nothing", left, err)
	}
}

func TestAnIDLeadsNowhereElse(t *testing.T) {
	l := Open(t.TempDir() + "/files")
	for _, id := range []string{"", "..", "../config", "../../etc/passwd", "ABCDEFGHIJKL"} {
		if _, err := l.Get(id); !errors.Is(err, ErrNoFile) {
			t.Errorf("the ID %q gives %v, want %v", id, err, ErrNoFile)
		}
	}
}

func TestTitle(t *testing.T) {
	for name, want := range map[string]string{
		"Drache_klein.gcode.3mf": "Drache klein", "BOX.3MF": "BOX", ".3mf": "3MF", "a\nb": "a b", strings.Repeat("ä", 90): strings.Repeat("ä", 80),
	} {
		if got := Title(name); got != want {
			t.Errorf("Title(%q) = %q, want %q", name, got, want)
		}
	}
}
