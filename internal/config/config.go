// Package config keeps the settings of Print Station in one file that only its owner can read.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// HomeVariable names the environment variable that says where Print Station keeps its files.
const HomeVariable = "PRINT_STATION_HOME"

// DefaultPort is the port of the web page when the settings name none.
const DefaultPort = 8080

// Config is every setting of Print Station.
type Config struct {
	Port int `json:"port"`
	// LAN opens the page to the whole network instead of only this computer.
	LAN bool `json:"lan"`
	// Cert and Key are the files of a certificate for the page, and empty for the one Print Station makes for itself.
	Cert string `json:"cert,omitempty"`
	Key  string `json:"key,omitempty"`
	// Embed are the pages that may show this one inside them, such as https://localhost:8183.
	Embed []string `json:"embed,omitempty"`
	// HeatOne lets only one printer heat up at a time, for a weak power line.
	HeatOne bool `json:"heatOne,omitempty"`
	// Password is the hash of the password of the web page, and empty before the setup.
	Password string `json:"password"`
	// Token is the hash of the token of the interface, and empty while there is none.
	Token string `json:"token"`
	// SessionKey signs the sign-ins, so they outlive a restart.
	SessionKey []byte    `json:"sessionKey"`
	Printers   []Printer `json:"printers"`
}

// Printer is how Print Station reaches one printer.
type Printer struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Type       string `json:"type"`
	Host       string `json:"host"`
	Serial     string `json:"serial"`
	AccessCode string `json:"accessCode"`
}

// Store is the file of the settings and what it holds.
type Store struct {
	path string
	mu   sync.RWMutex
	held Config
}

// Home is the folder Print Station keeps its files in: the one PRINT_STATION_HOME names, else print-station in the
// folder of the user for settings.
func Home() (string, error) {
	if home := os.Getenv(HomeVariable); home != "" {
		if !filepath.IsAbs(home) {
			return "", fmt.Errorf("%s is a full path, from the root folder on: %q", HomeVariable, home)
		}
		return filepath.Clean(home), nil
	}
	user, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(user, "print-station"), nil
}

// Open reads the settings in a folder. A folder without settings gives the ones to start with.
func Open(home string) (*Store, error) {
	s := &Store{path: filepath.Join(home, "config.json"), held: Config{Port: DefaultPort}}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &s.held); err != nil {
		return nil, fmt.Errorf("read %s: %w", s.path, err)
	}
	return s, nil
}

// Folder is where the settings lie, and everything else Print Station keeps.
func (s *Store) Folder() string { return filepath.Dir(s.path) }

// Get is a copy of the settings.
func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return clone(s.held)
}

// Update changes the settings and saves them. They stay as they were when the change or the saving fails.
func (s *Store) Update(change func(*Config) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := clone(s.held)
	if err := change(&next); err != nil {
		return err
	}
	data, err := json.MarshalIndent(next, "", "    ") //nolint:gosec // The file is the place for them, and only its owner reads it.
	if err != nil {
		return err
	}
	if err := WriteFile(s.path, append(data, '\n')); err != nil {
		return err
	}
	s.held = next
	return nil
}

func clone(c Config) Config {
	c.Embed = slices.Clone(c.Embed)
	c.Printers = slices.Clone(c.Printers)
	c.SessionKey = slices.Clone(c.SessionKey)
	return c
}

// WriteFile puts the content into a file beside the named one first, which then takes the name. Only the owner reads it.
func WriteFile(path string, data []byte) (err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	beside, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(beside.Name()))
		}
	}()
	_, err = beside.Write(data)
	if err = errors.Join(err, beside.Sync(), beside.Close()); err != nil {
		return err
	}
	return os.Rename(beside.Name(), path)
}
