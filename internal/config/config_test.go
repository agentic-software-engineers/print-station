package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSettingsOutliveARestartAndStayPrivate(t *testing.T) {
	home := filepath.Join(t.TempDir(), "print-station")
	s, err := Open(home)
	if err != nil || s.Get().Port != DefaultPort {
		t.Fatalf("Open = the port %d and %v, want %d", s.Get().Port, err, DefaultPort)
	}

	err = s.Update(func(c *Config) error {
		c.Printers = append(c.Printers, Printer{ID: "office", AccessCode: "12345678"})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	again, err := Open(home)
	if err != nil || len(again.Get().Printers) != 1 || again.Get().Printers[0].AccessCode != "12345678" {
		t.Errorf("the settings are %+v and %v, want the printer", again.Get(), err)
	}
	info, err := os.Stat(filepath.Join(home, "config.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the file has the rights %v and %v, want 0600", info.Mode().Perm(), err)
	}
}

func TestAFailedChangeLeavesTheSettings(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	no := errors.New("no")

	err = s.Update(func(c *Config) error {
		c.Port = 1
		return no
	})

	if !errors.Is(err, no) || s.Get().Port != DefaultPort {
		t.Errorf("Update gives %v and the port %d, want the error and the port as it was", err, s.Get().Port)
	}
}

func TestHome(t *testing.T) {
	t.Setenv(HomeVariable, "relative")
	if _, err := Home(); err == nil {
		t.Error("a relative folder is taken, want an error")
	}
	t.Setenv(HomeVariable, "/srv/print-station/")
	if home, err := Home(); err != nil || home != "/srv/print-station" {
		t.Errorf("Home = %q and %v, want the named folder", home, err)
	}
}
