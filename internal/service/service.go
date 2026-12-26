// Package service runs Print Station in the background with systemd, as a service of the user who installs it.
package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Name is the name of the service.
const Name = "print-station.service"

// busTimeout is how long the services of a user may take to be there after lingering was turned on.
const busTimeout = 10 * time.Second

// ErrNoSystemd says that this computer cannot run the service.
var ErrNoSystemd = errors.New("this computer has no systemd that runs services of a user, so start Print Station with: print-station serve")

// Service is the service of a user on this computer.
type Service struct {
	// Folder is where systemd looks for the services of the user.
	Folder string
	// User is the name of the user.
	User string
	// Out is where the service says what it does.
	Out io.Writer
	// Run carries out a command and gives what it said.
	Run func(ctx context.Context, name string, args ...string) (string, error)
	// Ask carries out a command that may ask the user for a password.
	Ask func(ctx context.Context, name string, args ...string) error
}

// New is the service of the user who runs this program.
func New(out io.Writer) (*Service, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	who, err := user.Current()
	if err != nil {
		return nil, err
	}
	// A shell without a sign-in of its own, such as one of su, does not know where the services of the user are.
	if os.Getenv("XDG_RUNTIME_DIR") == "" {
		if err := os.Setenv("XDG_RUNTIME_DIR", "/run/user/"+who.Uid); err != nil {
			return nil, err
		}
	}
	return &Service{Folder: filepath.Join(config, "systemd", "user"), User: who.Username, Out: out, Run: run, Ask: ask}, nil
}

func run(ctx context.Context, name string, args ...string) (string, error) {
	var said, wrong bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout, cmd.Stderr = &said, &wrong
	if err := cmd.Run(); err != nil {
		return strings.TrimSpace(said.String()), fmt.Errorf("%s %s: %w %s", name, strings.Join(args, " "), err, strings.TrimSpace(wrong.String()))
	}
	return strings.TrimSpace(said.String()), nil
}

func ask(ctx context.Context, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stderr, os.Stderr
	return cmd.Run()
}

func (s *Service) path() string {
	return filepath.Join(s.Folder, Name)
}

// Installed says whether the service is there.
func (s *Service) Installed() bool {
	_, err := os.Stat(s.path())
	return err == nil
}

// Active says whether the service runs.
func (s *Service) Active(ctx context.Context) bool {
	_, err := s.Run(ctx, "systemctl", "--user", "is-active", "--quiet", Name)
	return err == nil
}

// Stop ends the service until it is started again. One that is not there has ended already.
func (s *Service) Stop(ctx context.Context) error {
	if !s.Installed() {
		return nil
	}
	_, err := s.Run(ctx, "systemctl", "--user", "stop", Name)
	return err
}

// Start starts the service where it is installed.
func (s *Service) Start(ctx context.Context) error {
	if !s.Installed() {
		return nil
	}
	_, err := s.Run(ctx, "systemctl", "--user", "start", Name)
	return err
}

// Linger lets the services of the user run while nobody is signed in, from the start of the computer on. It gives
// false when that is not so in the end, and says what to do then.
func (s *Service) Linger(ctx context.Context) bool {
	if s.lingers(ctx) {
		return true
	}
	_, _ = fmt.Fprintln(s.Out, "→ Let the service run while nobody is signed in. This needs sudo once.")
	command := []string{"loginctl", "enable-linger", s.User}
	if os.Geteuid() != 0 {
		command = append([]string{"sudo"}, command...)
	}
	err := s.Ask(ctx, command[0], command[1:]...)
	if err == nil && s.lingers(ctx) {
		return true
	}
	_, _ = fmt.Fprintf(s.Out, "! The service only runs while %s is signed in. To change that, an administrator runs: sudo loginctl enable-linger %s\n", s.User, s.User)
	return false
}

func (s *Service) lingers(ctx context.Context) bool {
	said, err := s.Run(ctx, "loginctl", "show-user", s.User, "--property=Linger")
	return err == nil && said == "Linger=yes"
}

// Ready waits for the services of the user to be there, which takes a moment after lingering was turned on.
func (s *Service) Ready(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, busTimeout)
	defer cancel()
	for {
		if _, err := s.Run(ctx, "systemctl", "--user", "show-environment"); err == nil {
			return nil
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return ErrNoSystemd
		}
		select {
		case <-ctx.Done():
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// Install writes the service for the program at a path, starts it, and lets it start by itself from now on. The home
// is the folder of the settings, or empty for the usual one.
func (s *Service) Install(ctx context.Context, program, home string) error {
	if strings.ContainsAny(program+home, "\n\r") {
		return errors.New("the path of the program or of its settings has a line break in it")
	}
	if err := os.MkdirAll(s.Folder, 0o750); err != nil {
		return err
	}
	if err := os.WriteFile(s.path(), []byte(unit(program, home)), 0o600); err != nil {
		return err
	}
	for _, args := range [][]string{{"daemon-reload"}, {"enable", "--quiet", Name}, {"restart", Name}} {
		if _, err := s.Run(ctx, "systemctl", append([]string{"--user"}, args...)...); err != nil {
			return err
		}
	}
	return nil
}

func unit(program, home string) string {
	environment := ""
	if home != "" {
		environment = "Environment=" + quoted("PRINT_STATION_HOME="+home, false) + "\n"
	}
	return `[Unit]
Description=Print Station, one simple page for the 3D printers at home

[Service]
ExecStart=` + quoted(program, true) + ` serve
` + environment + `Restart=on-failure
RestartSec=5
NoNewPrivileges=yes

[Install]
WantedBy=default.target
`
}

// quoted writes a value the way systemd reads it, with the characters it would replace doubled.
func quoted(value string, command bool) string {
	value = strings.ReplaceAll(strconv.Quote(value), "%", "%%")
	if command {
		value = strings.ReplaceAll(value, "$", "$$")
	}
	return value
}

// Remove ends the service and takes it away. The program and the settings stay.
func (s *Service) Remove(ctx context.Context) error {
	if !s.Installed() {
		return nil
	}
	if _, err := s.Run(ctx, "systemctl", "--user", "disable", "--now", Name); err != nil {
		return err
	}
	if err := os.Remove(s.path()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	_, err := s.Run(ctx, "systemctl", "--user", "daemon-reload")
	return err
}
