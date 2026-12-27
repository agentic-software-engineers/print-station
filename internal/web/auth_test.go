package web

import (
	"fmt"
	"net/http"
	"testing"
)

func from(address string) *http.Request { return &http.Request{RemoteAddr: address} }

func TestWhereARequestComesFrom(t *testing.T) {
	for address, want := range map[string][2]string{
		"192.0.2.1:5":                {"192.0.2.1", ""},
		"[::ffff:192.0.2.1]:5":       {"192.0.2.1", ""},
		"[2001:db8:1:2::1]:5":        {"2001:db8:1:2::1", "2001:db8:1:2::/64"},
		"[fe80::1%eth0]:5":           {"fe80::1", "fe80::/64"},
		"something without a number": {"something without a number", ""},
	} {
		if device, network := origin(from(address)); device != want[0] || network != want[1] {
			t.Errorf("origin of %q = %q and %q, want %q", address, device, network, want)
		}
	}
}

func TestOneDeviceDoesNotLockOutTheOthers(t *testing.T) {
	g := guard{misses: map[string]miss{}}
	for range tries {
		g.open(from("[fe80::a]:5"))
	}
	if g.open(from("[fe80::a]:5")) {
		t.Error("a device goes on after too many wrong answers")
	}
	// Right answers never add up.
	for range 2 * networkTries {
		if !g.open(from("[fe80::b]:5")) {
			t.Fatal("another device is locked out")
		}
		g.right(from("[fe80::b]:5"))
	}
}

func TestChangingTheAddressDoesNotHelpForever(t *testing.T) {
	g := guard{misses: map[string]miss{}}
	guesses := 0
	for n := range 2 * networkTries {
		if g.open(from(fmt.Sprintf("[2001:db8::%x]:5", n+1))) {
			guesses++
		}
	}
	if guesses != networkTries {
		t.Errorf("one network got %d guesses, want %d", guesses, networkTries)
	}
	if !g.open(from("[2001:db8:0:1::1]:5")) || !g.open(from("192.0.2.1:5")) {
		t.Error("another network is locked out")
	}
}
