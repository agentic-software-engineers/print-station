package cli

import (
	"context"
	"errors"
	"fmt"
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
			return serve(cmd.Context(), cmd.OutOrStdout(), listener, home, store, version)
		},
	}
	cmd.Flags().IntVar(&port, "port", config.DefaultPort, "the port of the web page, instead of the one in the settings")
	return cmd
}

// serve answers requests until the context ends.
func serve(ctx context.Context, out io.Writer, listener net.Listener, home string, store *config.Store, version string) error {
	printers, err := fleet.Open(store, fleet.Makers)
	if err != nil {
		return errors.Join(err, listener.Close())
	}
	defer printers.Close()
	page, err := web.New(store, printers, library.Open(filepath.Join(home, "files")), version)
	if err != nil {
		return errors.Join(err, listener.Close())
	}
	server := &http.Server{
		Handler: page.Handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 10 * time.Minute, IdleTimeout: 2 * time.Minute,
	}
	if err := keepCode(home, page.SetupCode()); err != nil {
		return errors.Join(err, listener.Close())
	}
	_, portText, _ := net.SplitHostPort(listener.Addr().String())
	_, _ = fmt.Fprintf(out, "Print Station runs at http://%s\n", net.JoinHostPort(ownHost(ctx), portText))
	if code := page.SetupCode(); code != "" {
		sayCode(out, code)
	}
	ended := make(chan error, 1)
	go func() { ended <- server.Serve(listener) }()
	select {
	case err := <-ended:
		return err
	case <-ctx.Done():
	}
	// Requests in progress get a moment to end.
	closing, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return server.Shutdown(closing)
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
