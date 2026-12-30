// Package bambutest plays a printer of Bambu Lab for the tests.
package bambutest

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"io"
	"math/big"
	"net"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eclipse/paho.mqtt.golang/packets"
)

// What the printer goes by. All of it is made up.
const (
	Serial     = "0300TEST0000001"
	AccessCode = "12345678"
)

var sequence = regexp.MustCompile(`"sequence_id":"(\d+)"`)

// Printer is a printer that answers on this machine.
type Printer struct {
	MQTTPort, CameraPort, StoragePort int
	// Report is what it answers when it is asked for its whole status.
	Report string
	// Answer is what it says to a command. Nothing keeps it silent, and SEQUENCE stands for the number of the command.
	Answer string
	// Free is the space it says its card has left. Without one it does not know the question.
	Free string
	// Image is the picture of its camera.
	Image []byte

	mu       sync.Mutex
	requests []string
	viewers  int
	files    map[string]string
}

// Start starts a printer with the given serial number in its certificate. It ends with the test.
func Start(t *testing.T, serial string) *Printer {
	t.Helper()
	p := &Printer{
		Report: `{"print":{"gcode_state":"RUNNING","mc_percent":42}}`,
		Answer: `{"print":{"command":"any","sequence_id":"SEQUENCE","result":"success"}}`,
		files:  map[string]string{},
		Image:  append([]byte{0xff, 0xd8}, "a picture"...),
	}
	config := &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{certificate(t, serial)}}
	p.MQTTPort = listen(t, config, p.answerMQTT)
	p.CameraPort = listen(t, config, p.answerCamera)
	p.StoragePort = listen(t, config, func(conn net.Conn) { p.answerStorage(conn, config) })
	return p
}

// Requests are the messages the printer got.
func (p *Printer) Requests() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.requests...)
}

// Viewers is how often someone signed in to the camera.
func (p *Printer) Viewers() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.viewers
}

func certificate(t *testing.T, serial string) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	about := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: serial}, NotAfter: time.Now().Add(time.Hour)}
	signed, err := x509.CreateCertificate(rand.Reader, about, about, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{signed}, PrivateKey: key}
}

func listen(t *testing.T, config *tls.Config, answer func(net.Conn)) int {
	t.Helper()
	listener, err := tls.Listen("tcp", "127.0.0.1:0", config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				answer(conn)
			}()
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port
}

func (p *Printer) answerMQTT(conn net.Conn) {
	for {
		packet, err := packets.ReadPacket(conn)
		if err != nil {
			return
		}
		switch got := packet.(type) {
		case *packets.ConnectPacket:
			answer := packets.NewControlPacket(packets.Connack).(*packets.ConnackPacket)
			if got.Username != "bblp" || string(got.Password) != AccessCode {
				answer.ReturnCode = packets.ErrRefusedNotAuthorised
			}
			_ = answer.Write(conn)
			if answer.ReturnCode != 0 {
				return
			}
		case *packets.SubscribePacket:
			answer := packets.NewControlPacket(packets.Suback).(*packets.SubackPacket)
			answer.MessageID, answer.ReturnCodes = got.MessageID, []byte{0}
			_ = answer.Write(conn)
		case *packets.PublishPacket:
			p.mu.Lock()
			p.requests = append(p.requests, got.TopicName+" "+string(got.Payload))
			p.mu.Unlock()
			said := p.Report
			if m := sequence.FindSubmatch(got.Payload); !bytes.Contains(got.Payload, []byte("pushall")) && m != nil {
				said = strings.ReplaceAll(p.Answer, "SEQUENCE", string(m[1]))
			}
			if said == "" {
				continue
			}
			answer := packets.NewControlPacket(packets.Publish).(*packets.PublishPacket)
			answer.TopicName, answer.Payload = "device/"+Serial+"/report", []byte(said)
			_ = answer.Write(conn)
		case *packets.PingreqPacket:
			_ = packets.NewControlPacket(packets.Pingresp).Write(conn)
		case *packets.DisconnectPacket:
			return
		}
	}
}

func (p *Printer) answerCamera(conn net.Conn) {
	in := make([]byte, 80)
	if _, err := io.ReadFull(conn, in); err != nil {
		return
	}
	// A wrong access code gets no picture.
	if string(bytes.TrimRight(in[16:48], "\x00")) != "bblp" || string(bytes.TrimRight(in[48:], "\x00")) != AccessCode {
		return
	}
	header := make([]byte, 16)
	binary.LittleEndian.PutUint32(header, uint32(len(p.Image))) //nolint:gosec // The pictures of the tests are small.
	p.mu.Lock()
	p.viewers++
	p.mu.Unlock()
	// The pictures go on until the other side hangs up.
	for {
		if _, err := conn.Write(append(header, p.Image...)); err != nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}
