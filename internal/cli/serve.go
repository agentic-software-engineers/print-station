package cli

import (
	"cmp"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/print-station/internal/config"
	"github.com/agentic-software-engineers/print-station/internal/fleet"
	"github.com/agentic-software-engineers/print-station/internal/library"
	"github.com/agentic-software-engineers/print-station/internal/update"
	"github.com/agentic-software-engineers/print-station/internal/web"
)

// newServe is the command print-station serve.
func newServe(version string) *cobra.Command {
	var port int
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Serve the web page and the interface",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			home, err := config.Home()
			if err != nil {
				return err
			}
			store, err := config.Open(home)
			if err != nil {
				return err
			}
			if !cmd.Flags().Changed("port") {
				port = store.Get().Port
			}
			listener, err := new(net.ListenConfig).Listen(cmd.Context(), "tcp", net.JoinHostPort("", strconv.Itoa(port)))
			if err != nil {
				return err
			}
			updates := update.New(version)
			err = serve(cmd.Context(), cmd.OutOrStdout(), listener, home, store, updates)
			if errors.Is(err, errRestart) {
				return updates.Restart()
			}
			return err
		},
	}
	cmd.Flags().IntVar(&port, "port", config.DefaultPort, "the port of the web page, instead of the one in the settings")
	return cmd
}

// errRestart is how serve ends when an update lies in place.
var errRestart = errors.New("restart")

// serve answers requests until the context ends or an update needs a new start.
func serve(ctx context.Context, out io.Writer, listener net.Listener, home string, store *config.Store, updates *update.Updater) error {
	// The server closes it as well, which does no harm.
	defer func() { _ = listener.Close() }()
	printers, err := fleet.Open(store, fleet.Makers)
	if err != nil {
		return err
	}
	defer printers.Close()
	page, err := web.New(store, printers, library.Open(filepath.Join(home, "files")), updates)
	if err != nil {
		return err
	}
	server := &http.Server{
		Handler: page.Handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 10 * time.Minute, IdleTimeout: 2 * time.Minute,
	}
	if err := keepCode(home, page.SetupCode()); err != nil {
		return err
	}
	_, portText, _ := net.SplitHostPort(listener.Addr().String())
	sayAddress(ctx, out, portText)
	if code := page.SetupCode(); code != "" {
		sayCode(out, code)
	}
	go lookForUpdate(ctx, updates)
	ended := make(chan error, 1)
	go func() { ended <- server.Serve(listener) }()
	var last error
	select {
	case err := <-ended:
		return err
	case <-page.Restart():
		last = errRestart
	case <-ctx.Done():
	}
	// Requests in progress get a moment to end.
	closing, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	err = server.Shutdown(closing)
	if errors.Is(err, context.DeadlineExceeded) {
		// Whoever still downloads something does not make the stop a failure.
		err = server.Close()
	}
	return cmp.Or(last, err)
}

// lookForUpdate asks once for a newer version. The network may come up after Print Station, so it tries a few times
// until there is an answer.
func lookForUpdate(ctx context.Context, updates *update.Updater) {
	for range 5 {
		if err := updates.Check(ctx); !errors.Is(err, update.ErrAsk) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
	}
}

// ownHost is the address other devices at home reach this one at, or localhost without a network.
func ownHost(ctx context.Context) string {
	// Nothing is sent: a UDP connection only picks the network card that leads out. The address is one for examples.
	conn, err := new(net.Dialer).DialContext(ctx, "udp4", "192.0.2.1:9")
	if err != nil {
		return "localhost"
	}
	defer func() { _ = conn.Close() }()
	return conn.LocalAddr().(*net.UDPAddr).IP.String()
}
