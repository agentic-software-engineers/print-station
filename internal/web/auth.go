package web

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/agentic-software-engineers/print-station/internal/config"
)

const (
	cookieName = "print-station"
	// signedInFor is how long a device stays signed in.
	signedInFor = 365 * 24 * time.Hour
	// rounds is the work a guess at the password costs.
	rounds = 600_000
	// tries is how many wrong answers a device may give before it waits.
	tries = 10
	// networkTries is the same for all devices of a network with IPv6 together. It is higher, so one of them does not
	// lock out the others.
	networkTries = 100
	pause        = 10 * time.Minute
)

// hashPassword is a salted hash of a password, as salt and key in one text.
func hashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	key, err := pbkdf2.Key(sha256.New, password, salt, rounds, 32)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(salt) + "." + hex.EncodeToString(key), nil
}

func passwordFits(password, hash string) bool {
	saltText, keyText, _ := strings.Cut(hash, ".")
	salt, saltErr := hex.DecodeString(saltText)
	want, keyErr := hex.DecodeString(keyText)
	if saltErr != nil || keyErr != nil || len(want) == 0 {
		return false
	}
	key, err := pbkdf2.Key(sha256.New, password, salt, rounds, len(want))
	return err == nil && subtle.ConstantTimeCompare(key, want) == 1
}

// newToken is a token of the interface and its hash. A token is long and random, so a plain hash is enough.
func newToken() (token, hash string) {
	token = "ps_" + rand.Text()
	return token, hashToken(token)
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// signature signs the end of a sign-in. It holds the hash of the password, so a new password ends every sign-in.
func signature(c config.Config, until string) string {
	mac := hmac.New(sha256.New, c.SessionKey)
	mac.Write([]byte(until + "\n" + c.Password))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func signIn(w http.ResponseWriter, r *http.Request, c config.Config) {
	until := strconv.FormatInt(time.Now().Add(signedInFor).Unix(), 10)
	setCookie(w, r, until+"."+signature(c, until), int(signedInFor.Seconds()))
}

func signOut(w http.ResponseWriter, r *http.Request) {
	setCookie(w, r, "", -1)
}

func setCookie(w http.ResponseWriter, r *http.Request, value string, age int) {
	//nolint:gosec // In the home network the page also runs without TLS, where a secure cookie would not arrive.
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: value, Path: "/", MaxAge: age,
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil,
	})
}

// signedIn says whether a request comes from a device that signed in with the password.
func signedIn(r *http.Request, c config.Config) bool {
	cookie, err := r.Cookie(cookieName)
	if err != nil || c.Password == "" || len(c.SessionKey) == 0 {
		return false
	}
	until, signed, _ := strings.Cut(cookie.Value, ".")
	if subtle.ConstantTimeCompare([]byte(signed), []byte(signature(c, until))) != 1 {
		return false
	}
	end, err := strconv.ParseInt(until, 10, 64)
	return err == nil && time.Now().Unix() < end
}

// withToken says whether a request carries the token of the interface.
func withToken(r *http.Request, c config.Config) bool {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return ok && c.Token != "" && subtle.ConstantTimeCompare([]byte(hashToken(token)), []byte(c.Token)) == 1
}

// guard counts the wrong answers of every device, and of every network with IPv6.
type guard struct {
	mu     sync.Mutex
	misses map[string]miss
}

type miss struct {
	count int
	last  time.Time
}

// open says whether a device may answer, and counts the answer as a wrong one until right takes it back.
func (g *guard) open(r *http.Request) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for from, m := range g.misses {
		if time.Since(m.last) > pause {
			delete(g.misses, from)
		}
	}
	device, network := origin(r)
	if g.misses[device].count >= tries || network != "" && g.misses[network].count >= networkTries {
		return false
	}
	g.count(device, 1)
	if network != "" {
		g.count(network, 1)
	}
	return true
}

// right forgets the wrong answers of a device, also in the count of its network.
func (g *guard) right(r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	device, network := origin(r)
	if network != "" {
		g.count(network, -g.misses[device].count)
	}
	delete(g.misses, device)
}

func (g *guard) count(from string, more int) {
	g.misses[from] = miss{count: max(0, g.misses[from].count+more), last: time.Now()}
}

// origin is the device a request comes from, and its network with IPv6. There a device chooses freely among the
// addresses of its network, so counting the devices alone would not stop it.
func origin(r *http.Request) (device, network string) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr, ""
	}
	address, err := netip.ParseAddr(host)
	if err != nil {
		return host, ""
	}
	address = address.Unmap().WithZone("")
	if address.Is4() {
		return address.String(), ""
	}
	return address.String(), netip.PrefixFrom(address, 64).Masked().String()
}
