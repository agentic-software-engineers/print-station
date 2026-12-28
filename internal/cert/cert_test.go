package cert

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// load gives the fingerprint of the certificate in a folder, which has to name all hosts.
func load(t *testing.T, home string, hosts ...string) string {
	t.Helper()
	c, err := Load(home, "", "", hosts)
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range hosts {
		if err := c.Leaf.VerifyHostname(host); err != nil {
			t.Error(err)
		}
	}
	return Fingerprint(c)
}

func TestTheCertificateStaysUntilAnAddressIsMissing(t *testing.T) {
	home := filepath.Join(t.TempDir(), "print-station")
	first := load(t, home, "localhost", "127.0.0.1")

	if load(t, home, "localhost") != first {
		t.Error("a good certificate is replaced")
	}
	if load(t, home, "localhost", "192.0.2.5") == first {
		t.Error("the certificate stays without the new address")
	}
	info, err := os.Stat(filepath.Join(home, "key.pem"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the key has the rights %v and %v, want 0600", info.Mode().Perm(), err)
	}
}

func TestACertificateIsRenewedBeforeItEnds(t *testing.T) {
	home := t.TempDir()
	certFile, keyFile := filepath.Join(home, "cert.pem"), filepath.Join(home, "key.pem")
	certPEM, keyPEM, err := selfSigned([]string{"localhost"}, renew-time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{certFile: certPEM, keyFile: keyPEM} {
		if err := os.WriteFile(name, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// One that is named belongs to someone else, and is taken the way it is.
	named, err := Load(home, certFile, keyFile, []string{"elsewhere"})
	if err != nil {
		t.Fatal(err)
	}
	if load(t, home, "localhost") == Fingerprint(named) {
		t.Error("a certificate that ends soon stays")
	}
}

func TestACertificateNeedsItsKey(t *testing.T) {
	if _, err := Load(t.TempDir(), "only.pem", "", nil); err == nil {
		t.Error("a certificate without its key is taken")
	}
}
