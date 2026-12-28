package cli

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/print-station/internal/config"
)

func TestThePageIsOpenToTheNetworkOnlyWhenAsked(t *testing.T) {
	for _, c := range []struct {
		args string
		held bool
		want string
	}{
		{"", false, "127.0.0.1:8080"},
		{"--lan", false, ":8080"},
		{"--port=9000", true, ":9000"},
		{"--lan=false", true, "127.0.0.1:8080"},
	} {
		var at place
		cmd := &cobra.Command{}
		at.flags(cmd, "")
		if err := cmd.ParseFlags(strings.Fields(c.args)); err != nil {
			t.Fatal(err)
		}
		settings := config.Config{Port: config.DefaultPort, LAN: c.held}
		if err := at.apply(cmd, &settings); err != nil {
			t.Fatal(err)
		}
		if got := address(settings); got != c.want {
			t.Errorf("%q with the network %v listens at %q, want %q", c.args, c.held, got, c.want)
		}
	}
}
