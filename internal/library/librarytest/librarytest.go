// Package librarytest makes sliced files for the tests.
package librarytest

import (
	"archive/zip"
	"bytes"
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
