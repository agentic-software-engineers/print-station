// Package bambu speaks to the printers of Bambu Lab over the home network: MQTT for the status, and a protocol of
// their own for the camera.
package bambu

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"github.com/agentic-software-engineers/print-station/internal/printer"
)

const (
	// Type names these printers in the settings.
	Type = "bambu"
	// user is the name every printer takes over the home network.
	user = "bblp"
	// connectTimeout is how long a printer may take to answer.
	connectTimeout = 8 * time.Second
	// retryPause is the pause before a printer that is away is tried again.
	retryPause = 15 * time.Second
	// fullStatus asks the printer for its whole status. It does not touch the print.
	fullStatus = `{"pushing":{"sequence_id":"0","command":"pushall"}}`
)

// Address is where a printer is and how to sign in. The ports are the ones of the maker when they are 0.
type Address struct {
	Host, Serial, AccessCode string

	MQTTPort, CameraPort, StoragePort int
}

func (a Address) mqttPort() int    { return cmp.Or(a.MQTTPort, 8883) }
func (a Address) cameraPort() int  { return cmp.Or(a.CameraPort, 6000) }
func (a Address) storagePort() int { return cmp.Or(a.StoragePort, 990) }

// tlsConfig accepts the certificate that names the serial number of the printer. Bambu Lab signs with an authority of
// its own that no system knows, so the chain stays unchecked.
func (a Address) tlsConfig() *tls.Config {
	return &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true, //nolint:gosec // VerifyConnection checks the name instead, see above.
		VerifyConnection: func(state tls.ConnectionState) error {
			if named(state.PeerCertificates) != a.Serial {
				return printer.ErrOther
			}
			return nil
		},
	}
}

// dial opens an encrypted connection to a port of the printer.
func (a Address) dial(ctx context.Context, port int) (net.Conn, error) {
	return dial(ctx, a.Host, port, a.tlsConfig())
}

func dial(ctx context.Context, host string, port int, config *tls.Config) (*tls.Conn, error) {
	raw, err := (&net.Dialer{Timeout: connectTimeout}).DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return nil, printer.ErrUnreachable
	}
	conn := tls.Client(raw, config)
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	if err := conn.HandshakeContext(ctx); err != nil {
		_ = raw.Close()
		if ctx.Err() != nil {
			return nil, printer.ErrUnreachable
		}
		return nil, printer.ErrOther
	}
	return conn, nil
}

func named(chain []*x509.Certificate) string {
	if len(chain) == 0 {
		return ""
	}
	return chain[0].Subject.CommonName
}

// Find reads the serial number of the printer at an address from its certificate, and checks the access code.
func Find(ctx context.Context, a Address) (serial string, err error) {
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	//nolint:gosec // The certificate is only read here. Nothing secret is sent before its name is known.
	conn, err := dial(ctx, a.Host, a.mqttPort(), &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true})
	if err != nil {
		return "", err
	}
	a.Serial = named(conn.ConnectionState().PeerCertificates)
	_ = conn.Close()
	if !plausible(a.Serial) {
		return "", printer.ErrOther
	}
	client := mqtt.NewClient(options(a))
	token := client.Connect()
	defer client.Disconnect(100)
	select {
	case <-token.Done():
	case <-ctx.Done():
		return "", printer.ErrUnreachable
	}
	if token.Error() == nil {
		return a.Serial, nil
	}
	if refused(token) {
		return "", printer.ErrAccess
	}
	return "", printer.ErrUnreachable
}

// refused says whether the printer turned down the user or the access code.
func refused(token mqtt.Token) bool {
	connect, ok := token.(*mqtt.ConnectToken)
	return ok && (connect.ReturnCode() == 4 || connect.ReturnCode() == 5)
}

// plausible says whether a name has the form of a serial number: capital letters and digits. The A1 mini has 15 of them,
// and the A2L 18.
func plausible(serial string) bool {
	return len(serial) >= 15 && len(serial) <= 20 && strings.Trim(serial, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") == ""
}

func options(a Address) *mqtt.ClientOptions {
	return mqtt.NewClientOptions().
		AddBroker("ssl://" + net.JoinHostPort(a.Host, strconv.Itoa(a.mqttPort()))).
		SetClientID("print-station-" + rand.Text()[:8]).
		SetUsername(user).
		SetPassword(a.AccessCode).
		SetTLSConfig(a.tlsConfig()).
		SetProtocolVersion(4).
		SetConnectTimeout(connectTimeout).
		SetKeepAlive(20 * time.Second).
		SetPingTimeout(8 * time.Second)
}

// Printer is a connection to one printer. It comes back by itself when the printer was away.
type Printer struct {
	address Address
	client  mqtt.Client

	mu     sync.Mutex
	report report
	at     time.Time
	// started is when the last print was started from here.
	started time.Time
	// job is the name of that print until it ends, and ran says whether a report has shown it.
	job string
	ran bool
	// round counts the prints, and resting says whether the last report showed none.
	round   int
	resting bool
	// sequence is the number of the last command, and waiting has who waits for an answer. It starts at the time, since
	// the answers to other programs arrive here too.
	sequence int
	waiting  map[string]chan answer

	// card has room for the one who uses the card of the printer.
	card chan struct{}

	camera camera
}

// Connect starts a connection and does not wait for the printer.
func Connect(a Address) *Printer {
	p := &Printer{address: a, report: report{}, sequence: int(time.Now().Unix()), waiting: map[string]chan answer{}, card: make(chan struct{}, 1), camera: camera{address: a}}
	opts := options(a).
		SetConnectRetry(true).
		SetConnectRetryInterval(retryPause).
		SetAutoReconnect(true).
		SetMaxReconnectInterval(retryPause).
		SetOnConnectHandler(p.greet)
	p.client = mqtt.NewClient(opts)
	p.client.Connect()
	return p
}

// greet listens to the reports of the printer and asks for a full one.
func (p *Printer) greet(client mqtt.Client) {
	p.mu.Lock()
	p.report = report{}
	// Another print may have begun meanwhile.
	p.round++
	p.mu.Unlock()
	client.Subscribe(p.topic("report"), 0, func(_ mqtt.Client, m mqtt.Message) { p.hear(m.Payload()) })
	client.Publish(p.topic("request"), 0, false, fullStatus)
}

func (p *Printer) topic(name string) string {
	return fmt.Sprintf("device/%s/%s", p.address.Serial, name)
}

func (p *Printer) hear(message []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.answered(message) || !p.report.merge(message) {
		return
	}
	p.at = time.Now()
	switch state := p.report.status(p.at).State; {
	case state == printer.Unknown:
	case state.Free():
		if p.ran {
			p.job = ""
		}
		p.resting = true
		// The pieces of this print say nothing about the next one.
		delete(p.report, "s_obj")
	default:
		if p.resting {
			p.resting = false
			p.round++
		}
		// A print that shows up this late is another one.
		if !p.ran && time.Since(p.started) > startTimeout {
			p.job = ""
		}
		p.ran, p.started = true, time.Time{}
	}
}

// Mine says whether the print that runs was started from here. The name tells a print from elsewhere that began while
// the connection was away.
func (p *Printer) Mine() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	name := value[string](p.report, "subtask_name")
	return p.job != "" && name != nil && *name == p.job && !p.report.status(p.at).State.Free()
}

// Status is the last known status, without asking the printer.
func (p *Printer) Status() printer.Status {
	if !p.client.IsConnectionOpen() {
		return printer.Status{State: printer.Offline}
	}
	return p.current()
}

func (p *Printer) current() printer.Status {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.report.status(p.at)
	s.Round = p.round
	// The reports take a moment to show a new print.
	if s.State.Free() && time.Since(p.started) < startTimeout {
		return printer.Status{State: printer.Preparing, Nozzle: s.Nozzle, NozzleTarget: s.NozzleTarget, Bed: s.Bed, BedTarget: s.BedTarget, Light: s.Light, Errors: s.Errors, Problems: s.Problems}
	}
	return s
}

// Picture is a recent picture of the camera. Everyone who looks at the same time gets the same one.
func (p *Printer) Picture(ctx context.Context) ([]byte, error) {
	return p.camera.look(ctx)
}

// Close ends the connection.
func (p *Printer) Close() {
	p.camera.close()
	p.client.Disconnect(250)
}
