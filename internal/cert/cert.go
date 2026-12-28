// Package cert loads the certificate of the page, or makes one that is signed by itself.
package cert

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/agentic-software-engineers/print-station/internal/config"
)

const (
	// valid is how long a new certificate lasts. Some systems take none that lasts longer.
	valid = 825 * 24 * time.Hour
	// renew is how long before its end a certificate is replaced.
	renew = 30 * 24 * time.Hour
)

// Load reads the named certificate, or the one Print Station made for itself in its folder when no files are named.
// That one is replaced only when it ends soon or lacks an address, since browsers warn again about every new one.
func Load(home, certFile, keyFile string, hosts []string) (tls.Certificate, error) {
	if certFile != "" || keyFile != "" {
		if certFile == "" || keyFile == "" {
			return tls.Certificate{}, errors.New("a certificate and its key belong together")
		}
		return tls.LoadX509KeyPair(certFile, keyFile)
	}
	certFile, keyFile = filepath.Join(home, "cert.pem"), filepath.Join(home, "key.pem")
	if held, err := tls.LoadX509KeyPair(certFile, keyFile); err == nil && usable(held.Leaf, hosts) {
		return held, nil
	}
	certPEM, keyPEM, err := selfSigned(hosts, valid)
	if err != nil {
		return tls.Certificate{}, err
	}
	if err := errors.Join(config.WriteFile(keyFile, keyPEM), config.WriteFile(certFile, certPEM)); err != nil {
		return tls.Certificate{}, err
	}
	return tls.X509KeyPair(certPEM, keyPEM)
}

// usable says whether a certificate lasts for a while and names all addresses.
func usable(held *x509.Certificate, hosts []string) bool {
	if time.Until(held.NotAfter) < renew {
		return false
	}
	for _, host := range hosts {
		if held.VerifyHostname(host) != nil {
			return false
		}
	}
	return true
}

func selfSigned(hosts []string, lasts time.Duration) (certPEM, keyPEM []byte, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return nil, nil, err
	}
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "Print Station"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(lasts),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	for _, host := range hosts {
		if ip := net.ParseIP(host); ip != nil {
			template.IPAddresses = append(template.IPAddresses, ip)
		} else {
			template.DNSNames = append(template.DNSNames, host)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		return nil, nil, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), nil
}

// Hosts are the names and addresses the page is reached at, which are more than localhost only in the network.
func Hosts(ctx context.Context, lan bool) []string {
	hosts := []string{"localhost", "127.0.0.1", "::1"}
	if !lan {
		return hosts
	}
	if name, err := os.Hostname(); err == nil && name != "" && name != "localhost" {
		hosts = append(hosts, name, name+".local")
	}
	if ip := OwnIP(ctx); ip != "" {
		hosts = append(hosts, ip)
	}
	return hosts
}

// OwnIP is the address other devices at home reach this one at, or empty without a network.
func OwnIP(ctx context.Context) string {
	// Nothing is sent: a UDP connection only picks the network card that leads out. The address is one for examples.
	conn, err := new(net.Dialer).DialContext(ctx, "udp4", "192.0.2.1:9")
	if err != nil {
		return ""
	}
	defer func() { _ = conn.Close() }()
	return conn.LocalAddr().(*net.UDPAddr).IP.String()
}

// Fingerprint is the checksum of a certificate, the way browsers show it.
func Fingerprint(c tls.Certificate) string {
	return strings.ReplaceAll(fmt.Sprintf("% X", sha256.Sum256(c.Certificate[0])), " ", ":")
}
