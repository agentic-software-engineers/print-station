package cli

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/print-station/internal/cert"
	"github.com/agentic-software-engineers/print-station/internal/config"
	"github.com/agentic-software-engineers/print-station/internal/fleet"
	"github.com/agentic-software-engineers/print-station/internal/library"
	"github.com/agentic-software-engineers/print-station/internal/update"
	"github.com/agentic-software-engineers/print-station/internal/web"
)

// place is where the page is, the certificate it shows and who may embed it, as far as the command names them.
type place struct {
	port      int
	lan       bool
	cert, key string
	embed     []string
}

func (p *place) flags(cmd *cobra.Command, port string) {
	cmd.Flags().IntVar(&p.port, "port", config.DefaultPort, port)
	cmd.Flags().BoolVar(&p.lan, "lan", false, "open the page to the whole network instead of only this computer")
	cmd.Flags().StringVar(&p.cert, "cert", "", "the file of a certificate of your own, instead of the one Print Station makes")
	cmd.Flags().StringVar(&p.key, "key", "", "the file of the key to it")
	cmd.MarkFlagsRequiredTogether("cert", "key")
	cmd.Flags().StringSliceVar(&p.embed, "embed", nil, `the address of a page that may show this one inside it, such as https://localhost:8183, or "" for none`)
}

// apply puts what the command names into the settings. The rest stays.
func (p *place) apply(cmd *cobra.Command, c *config.Config) error {
	if cmd.Flags().Changed("port") {
		c.Port = p.port
	}
	if cmd.Flags().Changed("lan") {
		c.LAN = p.lan
	}
	if cmd.Flags().Changed("cert") {
		if p.cert == "" || p.key == "" {
			return errors.New("--cert and --key each need a file")
		}
		c.Cert, c.Key = p.cert, p.key
	}
	if cmd.Flags().Changed("embed") {
		c.Embed = nil
		for _, address := range p.embed {
			page, err := web.Embedder(address)
			if err != nil {
				return err
			}
			c.Embed = append(c.Embed, page)
		}
	}
	return nil
}

// address is where the page listens.
func address(c config.Config) string {
	host := "127.0.0.1"
	if c.LAN {
		host = ""
	}
	return net.JoinHostPort(host, strconv.Itoa(c.Port))
}

// newServe is the command print-station serve.
func newServe(version string) *cobra.Command {
	var at place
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
			settings := store.Get()
			if err := at.apply(cmd, &settings); err != nil {
				return err
			}
			listener, err := new(net.ListenConfig).Listen(cmd.Context(), "tcp", address(settings))
			if err != nil {
				return err
			}
			updates := update.New(version)
			err = serve(cmd.Context(), cmd.OutOrStdout(), listener, home, settings, store, updates)
			if errors.Is(err, errRestart) {
				return updates.Restart()
			}
			return err
		},
	}
	at.flags(cmd, "the port of the web page, instead of the one in the settings")
	return cmd
}

// errRestart is how serve ends when an update lies in place.
var errRestart = errors.New("restart")

// serve answers requests until the context ends or an update needs a new start.
func serve(ctx context.Context, out io.Writer, listener net.Listener, home string, settings config.Config, store *config.Store, updates *update.Updater) error {
	// The server closes it as well, which does no harm.
	defer func() { _ = listener.Close() }()
	pair, err := cert.Load(home, settings.Cert, settings.Key, cert.Hosts(ctx, settings.LAN))
	if err != nil {
		return fmt.Errorf("the certificate cannot be used: %w", err)
	}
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
		Handler: page.Handler(settings.Embed...), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 10 * time.Minute, IdleTimeout: 2 * time.Minute,
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12},
		ErrorLog:  log.New(quietTLS{}, "", 0),
	}
	if err := keepCode(home, page.SetupCode()); err != nil {
		return err
	}
	sayAddress(ctx, out, settings)
	_, _ = fmt.Fprintf(out, "The fingerprint of its certificate (SHA-256) is %s\n", cert.Fingerprint(pair))
	if code := page.SetupCode(); code != "" {
		sayCode(out, code)
	}
	go lookForUpdate(ctx, updates)
	ended := make(chan error, 1)
	go func() { ended <- server.ServeTLS(listener, "", "") }()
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

// quietTLS leaves out the messages every browser causes before someone trusts the certificate.
type quietTLS struct{}

func (quietTLS) Write(message []byte) (int, error) {
	if !bytes.Contains(message, []byte("TLS handshake error")) {
		slog.Warn("answer a connection", "error", strings.TrimSpace(string(message)))
	}
	return len(message), nil
}
