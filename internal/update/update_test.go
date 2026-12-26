package update

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// github is a server with one release, whose program says the given version.
func github(t *testing.T, newest, says string, damaged bool) *Updater {
	t.Helper()
	name := "print-station-linux-" + runtime.GOARCH
	program := "#!/bin/sh\necho print-station " + says + "\n"
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte(program)))
	if damaged {
		program += "# changed\n"
	}
	mux := http.NewServeMux()
	mux.Handle("GET /latest", http.RedirectHandler("/tag/v"+newest, http.StatusFound))
	mux.HandleFunc("GET /download/v"+newest+"/"+name, func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, program) })
	mux.HandleFunc("GET /download/v"+newest+"/checksums.txt", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, "%064d  install.sh\n%s  %s\n", 0, sum, name)
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	running := filepath.Join(t.TempDir(), "print-station")
	if err := os.WriteFile(running, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	return &Updater{version: "1.9.0", releases: server.URL, program: running}
}

func TestCheckFindsOnlyNewerVersions(t *testing.T) {
	for newest, want := range map[string]string{"1.10.0": "1.10.0", "2.0.0": "2.0.0", "1.9.0": "", "1.8.9": ""} {
		u := github(t, newest, newest, false)

		if err := u.Check(t.Context()); err != nil {
			t.Fatal(err)
		}

		if u.Newer() != want {
			t.Errorf("after 1.9.0, the release %s gives the update %q, want %q", newest, u.Newer(), want)
		}
	}
}

func TestCheckSaysWhyItFindsNothing(t *testing.T) {
	source := New("dev")
	odd := github(t, "next", "next", false)
	gone := &Updater{version: "1.0.0", releases: "http://127.0.0.1:1"}

	for u, want := range map[*Updater]error{source: ErrSource, odd: ErrAsk, gone: ErrAsk} {
		if err := u.Check(t.Context()); !errors.Is(err, want) || u.Newer() != "" {
			t.Errorf("the check gives %v and %q, want %v", err, u.Newer(), want)
		}
	}
}

func TestInstallReplacesTheProgramOnlyWithAGoodOne(t *testing.T) {
	for _, c := range []struct {
		name, newest, says string
		damaged            bool
		want               error
	}{
		{"a good release", "2.0.0", "2.0.0", false, nil},
		{"a damaged download", "2.0.0", "2.0.0", true, ErrBroken},
		{"a program of another version", "2.0.0", "1.0.0", false, ErrBroken},
		{"no newer release", "1.9.0", "1.9.0", false, ErrNone},
	} {
		t.Run(c.name, func(t *testing.T) {
			u := github(t, c.newest, c.says, c.damaged)
			if err := u.Check(t.Context()); err != nil {
				t.Fatal(err)
			}

			err := u.Install(t.Context())

			held, _ := os.ReadFile(u.program)
			if !errors.Is(err, c.want) || (string(held) == "old") != (c.want != nil) {
				t.Errorf("the update ends with %v and the program %q, want %v", err, held, c.want)
			}
			if left, _ := os.ReadDir(filepath.Dir(u.program)); len(left) != 1 {
				t.Errorf("the update leaves %v behind", left)
			}
		})
	}
}
