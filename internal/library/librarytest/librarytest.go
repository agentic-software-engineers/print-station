// Package librarytest makes sliced files for the tests.
package librarytest

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

// Archive makes a 3MF file from the names and the contents of its entries.
func Archive(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	for name, content := range entries {
		w, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// Pieces makes a sliced file whose plate has the numbered pieces in a row, each one point wide with a gap after it.
func Pieces(t *testing.T, ids ...int) []byte {
	t.Helper()
	var listed strings.Builder
	above := image.NewNRGBA(image.Rect(0, 0, 2*len(ids), 1))
	for i, id := range ids {
		_, _ = fmt.Fprintf(&listed, `<object identify_id="%d" name="piece" skipped="false" />`, id)
		above.SetNRGBA(2*i, 0, color.NRGBA{R: uint8(id), G: uint8(id >> 8), B: uint8(id >> 16), A: 255}) //nolint:gosec // The number in three parts.
	}
	var picture bytes.Buffer
	if err := png.Encode(&picture, above); err != nil {
		t.Fatal(err)
	}
	return Archive(t, map[string]string{
		"Metadata/plate_1.gcode":     "G1",
		"Metadata/pick_1.png":        picture.String(),
		"Metadata/slice_info.config": `<config><plate><metadata key="index" value="1"/>` + listed.String() + `</plate></config>`,
	})
}
