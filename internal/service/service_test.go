package service

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"testing/synctest"
)

// computer plays systemd. It fails the commands that begin with one of the given words.
type computer struct {
	lingers, sudo bool
	broken        string
	did           []string
}

func (c *computer) service(t *testing.T) (*Service, *bytes.Buffer) {
	t.Helper()
	var out bytes.Buffer
	return &Service{
		Folder: t.TempDir() + "/systemd/user", User: "someone", Out: &out,
		Run: func(_ context.Context, name string, args ...string) (string, error) {
			line := strings.Join(append([]string{name}, args...), " ")
			c.did = append(c.did, line)
			if c.broken != "" && strings.HasPrefix(line, c.broken) {
				return "", errors.New("broken")
			}
			if name == "loginctl" {
				return map[bool]string{true: "Linger=yes", false: "Linger=no"}[c.lingers], nil
			}
			return "", nil
		},
		Ask: func(_ context.Context, name string, args ...string) error {
			c.did = append(c.did, "ask "+strings.Join(append([]string{name}, args...), " "))
			c.lingers = c.sudo
			if !c.sudo {
				return errors.New("no")
			}
			return nil
		},
	}, &out
}

func TestTheServiceIsWrittenAndStarted(t *testing.T) {
	c := &computer{}
	s, _ := c.service(t)

	if err := s.Install(t.Context(), `/home/some one/100%/$bin/print-station`, "/data/print station"); err != nil {
		t.Fatal(err)
	}

	unit, err := os.ReadFile(s.path())
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		`ExecStart="/home/some one/100%%/$$bin/print-station" serve`, `Environment="PRINT_STATION_HOME=/data/print station"`,
		"Restart=on-failure", "WantedBy=default.target",
	} {
		if !strings.Contains(string(unit), "\n"+line+"\n") {
			t.Errorf("the service is\n%s\nwant the line %s", unit, line)
		}
	}
	want := "systemctl --user daemon-reload, systemctl --user enable --quiet print-station.service, systemctl --user restart print-station.service"
	if got := strings.Join(c.did, ", "); got != want {
		t.Errorf("Install did %q, want %q", got, want)
	}

	c.did = nil
	if err := errors.Join(s.Remove(t.Context()), s.Remove(t.Context())); err != nil || s.Installed() {
		t.Errorf("Remove gives %v and the service is there: %t", err, s.Installed())
	}
	want = "systemctl --user disable --now print-station.service, systemctl --user daemon-reload"
	if got := strings.Join(c.did, ", "); got != want {
		t.Errorf("Remove did %q, want %q once", got, want)
	}
}

func TestASettingsFolderIsLeftOutWhenItIsTheUsualOne(t *testing.T) {
	if got := unit("/bin/print-station", ""); strings.Contains(got, "Environment") {
		t.Errorf("the service is\n%s\nwant no environment", got)
	}
	s, _ := (&computer{}).service(t)
	if err := s.Install(t.Context(), "/bin/a\nExecStartPre=/bin/b", ""); err == nil || s.Installed() {
		t.Error("a path with a line break got into the service")
	}
}

func TestLingeringIsCheckedAndTurnedOn(t *testing.T) {
	for name, test := range map[string]struct {
		computer computer
		want     bool
		asks     bool
		says     string
	}{
		"on already":      {computer{lingers: true}, true, false, ""},
		"off, with sudo":  {computer{sudo: true}, true, true, ""},
		"off, no sudo":    {computer{}, false, true, "sudo loginctl enable-linger someone"},
		"nobody can tell": {computer{sudo: true, broken: "loginctl"}, false, true, "sudo loginctl enable-linger someone"},
	} {
		s, out := test.computer.service(t)
		if got := s.Linger(t.Context()); got != test.want {
			t.Errorf("%s: Linger = %t, want %t", name, got, test.want)
		}
		if asked := strings.Contains(strings.Join(test.computer.did, ","), "ask "); asked != test.asks {
			t.Errorf("%s: asked for sudo: %t, want %t", name, asked, test.asks)
		}
		if !strings.Contains(out.String(), test.says) {
			t.Errorf("%s: it says %q, want %q in it", name, out, test.says)
		}
	}
}

func TestAComputerWithoutSystemdIsNamed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := &computer{broken: "systemctl"}
		s, _ := c.service(t)
		if err := s.Ready(t.Context()); !errors.Is(err, ErrNoSystemd) {
			t.Errorf("Ready = %v, want %v", err, ErrNoSystemd)
		}
	})
}
