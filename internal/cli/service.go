package cli

import (
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/print-station/internal/cert"
	"github.com/agentic-software-engineers/print-station/internal/config"
	"github.com/agentic-software-engineers/print-station/internal/service"
)

// startTimeout is how long the page may take to answer after the service was started.
const startTimeout = 15 * time.Second

func newService() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "service",
		Short: "Run Print Station in the background, from the start of the computer on",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	var at place
	install := &cobra.Command{
		Use:   "install",
		Short: "Install the service and start it",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if at.port < 1 || at.port > 65535 {
				return errors.New("a port is a number from 1 to 65535")
			}
			change := func(c *config.Config) error { return at.apply(cmd, c) }
			// A mistake shows before the running service is stopped.
			if err := errors.Join(at.whole(), change(new(config.Config))); err != nil {
				return err
			}
			return installService(cmd.Context(), cmd.OutOrStdout(), change)
		},
	}
	at.flags(install, "the port of the web page from now on")
	remove := &cobra.Command{
		Use:   "remove",
		Short: "Stop the service and remove it, and keep the program and its data",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := service.New(cmd.OutOrStdout())
			if err != nil {
				return err
			}
			if err := s.Remove(cmd.Context()); err != nil {
				return err
			}
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), "✓ The service is removed")
			return nil
		},
	}
	status := &cobra.Command{
		Use:   "status",
		Short: "Show whether the service runs, and where the page is",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return showService(cmd.Context(), cmd.OutOrStdout()) },
	}
	cmd.AddCommand(install, remove, status)
	return cmd
}

// whole makes full paths of the files, since the service starts in another folder, and checks them.
func (p *place) whole() (err error) {
	if p.cert == "" || p.key == "" {
		return nil
	}
	if p.cert, err = filepath.Abs(p.cert); err != nil {
		return err
	}
	if p.key, err = filepath.Abs(p.key); err != nil {
		return err
	}
	if _, err := tls.LoadX509KeyPair(p.cert, p.key); err != nil {
		return fmt.Errorf("the certificate cannot be used: %w", err)
	}
	return nil
}

// installService sets up the service with a change of the settings.
func installService(ctx context.Context, out io.Writer, change func(*config.Config) error) error {
	s, err := service.New(out)
	if err != nil {
		return err
	}
	program, err := os.Executable()
	if err != nil {
		return err
	}
	home, err := config.Home()
	if err != nil {
		return err
	}
	lingers := s.Linger(ctx)
	if err := s.Ready(ctx); err != nil {
		return err
	}
	// The running service would write its own settings over the new ones.
	if err := s.Stop(ctx); err != nil {
		return err
	}
	settings, err := setUp(ctx, s, program, home, change)
	if err != nil {
		// A service that ran before goes on the way it was.
		return errors.Join(err, s.Start(context.WithoutCancel(ctx)))
	}
	if _, err := waitForPage(ctx, settings.Port); err != nil {
		return fmt.Errorf("the service does not answer, see: journalctl --user -u %s", service.Name)
	}
	if lingers {
		_, _ = fmt.Fprintln(out, "✓ The service runs, and starts by itself with the computer")
	} else {
		_, _ = fmt.Fprintln(out, "✓ The service runs")
	}
	warnLockedHome(out, s.User)
	return showService(ctx, out)
}

// setUp saves the settings, installs the service and gives what holds now.
func setUp(ctx context.Context, s *service.Service, program, home string, change func(*config.Config) error) (config.Config, error) {
	store, err := config.Open(home)
	if err != nil {
		return config.Config{}, err
	}
	next := store.Get()
	if err := change(&next); err != nil {
		return config.Config{}, err
	}
	listener, err := new(net.ListenConfig).Listen(ctx, "tcp", address(next))
	if err != nil {
		return config.Config{}, fmt.Errorf("the port %d cannot be used. End a Print Station that runs by hand, or choose another port with --port: %w", next.Port, err)
	}
	if err := listener.Close(); err != nil {
		return config.Config{}, err
	}
	if err := store.Update(change); err != nil {
		return config.Config{}, err
	}
	return next, s.Install(ctx, program, os.Getenv(config.HomeVariable))
}

// warnLockedHome says when the folder of a user only opens with their sign-in, before which no service can start.
func warnLockedHome(out io.Writer, name string) {
	if _, err := os.Stat(filepath.Join("/home/.ecryptfs", name)); err == nil {
		_, _ = fmt.Fprintf(out, "! The home folder is encrypted, so the service only starts after %s signs in\n", name)
	}
}

func showService(ctx context.Context, out io.Writer) error {
	s, err := service.New(out)
	if err != nil {
		return err
	}
	if !s.Installed() {
		return errors.New("the service is not installed, install it with: print-station service install")
	}
	if !s.Active(ctx) {
		return fmt.Errorf("the service does not run, see: journalctl --user -u %s", service.Name)
	}
	home, err := config.Home()
	if err != nil {
		return err
	}
	store, err := config.Open(home)
	if err != nil {
		return err
	}
	settings := store.Get()
	ready, err := waitForPage(ctx, settings.Port)
	if err != nil {
		return err
	}
	sayAddress(ctx, out, settings)
	if ready {
		return nil
	}
	code, err := os.ReadFile(codePath(home))
	if err != nil {
		return err
	}
	sayCode(out, strings.TrimSpace(string(code)))
	return nil
}

// waitForPage waits until the page answers, and says whether its password is set.
func waitForPage(ctx context.Context, port int) (ready bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	for {
		ready, err := askPage(ctx, port)
		if err == nil {
			return ready, nil
		}
		select {
		case <-ctx.Done():
			return false, err
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// ownPage asks the service on this computer. Its certificate is mostly signed by itself, and nothing secret is asked.
var ownPage = &http.Client{
	Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}, //nolint:gosec // See above.
}

func askPage(ctx context.Context, port int) (ready bool, err error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://127.0.0.1:"+strconv.Itoa(port)+"/api/state", nil)
	if err != nil {
		return false, err
	}
	response, err := ownPage.Do(request)
	if err != nil {
		return false, err
	}
	defer func() { _ = response.Body.Close() }()
	var state struct{ Ready *bool }
	if err := json.NewDecoder(response.Body).Decode(&state); err != nil {
		return false, err
	}
	if state.Ready == nil {
		return false, errors.New("something else than Print Station answers")
	}
	return *state.Ready, nil
}

// codePath is where the setup code lies until the setup is done, for those who cannot see what a service says.
func codePath(home string) string {
	return filepath.Join(home, "setup-code")
}

// sayAddress names the address for the browser, which is the one in the network when the page is open to it.
func sayAddress(ctx context.Context, out io.Writer, c config.Config) {
	host := "localhost"
	if c.LAN {
		host = cmp.Or(cert.OwnIP(ctx), host)
	}
	_, _ = fmt.Fprintf(out, "Print Station runs at https://%s\n", net.JoinHostPort(host, strconv.Itoa(c.Port)))
	if !c.LAN {
		_, _ = fmt.Fprintln(out, "Only this computer can open it. To open it to the whole network, add --lan")
	}
}

func sayCode(out io.Writer, code string) {
	_, _ = fmt.Fprintf(out, "Open the page to set it up. The setup code is %s\n", code)
}

// keepCode writes the setup code down, or takes the old one away when there is none.
func keepCode(home, code string) error {
	if code == "" {
		if err := os.Remove(codePath(home)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	return os.WriteFile(codePath(home), []byte(code+"\n"), 0o600)
}

func newUninstall() *cobra.Command {
	return &cobra.Command{
		Use:   "uninstall",
		Short: "Remove the service and this program, and keep its data",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := service.New(cmd.OutOrStdout())
			if err != nil {
				return err
			}
			if err := s.Remove(cmd.Context()); err != nil {
				return err
			}
			program, err := os.Executable()
			if err != nil {
				return err
			}
			if err := os.Remove(program); err != nil {
				return err
			}
			home, err := config.Home()
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "✓ Print Station is removed. Its settings and files are still in %s\n", home)
			return nil
		},
	}
}
