// Package update finds newer releases of Print Station on GitHub and puts them in place of the running program.
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/agentic-software-engineers/print-station/internal/fault"
)

// releases is the address of the releases.
const releases = "https://github.com/agentic-software-engineers/print-station/releases"

// largest is the most bytes a program may have.
const largest = 200 << 20

// The errors of an update.
var (
	ErrSource = fault.New(fault.ErrUnavailable, "update_source", "this build is no release and does not update itself")
	ErrAsk    = fault.New(fault.ErrUnavailable, "update_ask", "GitHub does not answer")
	ErrNone   = fault.New(fault.ErrNotExist, "update_none", "there is no newer version")
	ErrFolder = fault.New(fault.ErrUnavailable, "update_folder", "the folder of the program cannot be written to")
	ErrBroken = fault.New(fault.ErrUnavailable, "update_broken", "the new version is damaged or does not run here, so nothing was changed")
)

// Updater knows the running version and the newer one, if there is any.
type Updater struct {
	version  string
	releases string
	program  string

	mu    sync.Mutex
	newer string
}

// New is an updater of the running program.
func New(version string) *Updater {
	// The path is read before an update, as the running file has none afterwards.
	program, err := os.Executable()
	if err == nil {
		program, err = filepath.EvalSymlinks(program)
	}
	if err != nil {
		program = ""
	}
	return &Updater{version: version, releases: releases, program: program}
}

// Version is the running version.
func (u *Updater) Version() string { return u.version }

// Newer is the newer version the last check found, or empty.
func (u *Updater) Newer() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.newer
}

// Check asks GitHub once which release is the newest, and remembers it when it is newer than the running one.
func (u *Updater) Check(ctx context.Context) error {
	running, ok := numbers(u.version)
	if !ok {
		return ErrSource
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	// GitHub leads from this address to the newest release, whose address ends with its version.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	// It holds on to its answer for minutes, but not for an address it has not seen yet.
	answer, err := get(ctx, client, u.releases+"/latest?at="+strconv.FormatInt(time.Now().UnixNano(), 10))
	if err != nil {
		return ErrAsk
	}
	_ = answer.Body.Close()
	newest := strings.TrimPrefix(path.Base(answer.Header.Get("Location")), "v")
	found, ok := numbers(newest)
	if !ok {
		return ErrAsk
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.newer = ""
	if slices.Compare(found, running) > 0 {
		u.newer = newest
	}
	return nil
}

// Install puts the newer version in place of the program. The running one goes on until Restart.
func (u *Updater) Install(ctx context.Context) error {
	version := u.Newer()
	if version == "" {
		return ErrNone
	}
	// The download lies beside the program, so it takes its place in one step.
	work, err := os.MkdirTemp(filepath.Dir(u.program), ".print-station.")
	if err != nil {
		return ErrFolder
	}
	defer func() { _ = os.RemoveAll(work) }()

	name := "print-station-linux-" + runtime.GOARCH
	from := u.releases + "/download/v" + version + "/"
	fresh := filepath.Join(work, name)
	sum, err := download(ctx, from+name, fresh)
	if err != nil {
		return err
	}
	list := filepath.Join(work, "checksums.txt")
	if _, err := download(ctx, from+"checksums.txt", list); err != nil {
		return err
	}
	sums, err := os.ReadFile(list)
	if err != nil {
		return err
	}
	if !slices.Contains(strings.Split(string(sums), "\n"), sum+"  "+name) {
		return ErrBroken
	}
	// A program that cannot run here must not replace one that does.
	said, err := exec.CommandContext(ctx, fresh, "--version").Output()
	if err != nil || strings.TrimSpace(string(said)) != "print-station "+version {
		return ErrBroken
	}
	if err := os.Rename(fresh, u.program); err != nil {
		return ErrFolder
	}
	return nil
}

// Restart turns this process into the program that now lies in its place. It only returns when that fails.
func (u *Updater) Restart() error {
	return fmt.Errorf("restart: %w", syscall.Exec(u.program, os.Args, os.Environ())) //nolint:gosec // The program starts itself.
}

// numbers reads a version of three numbers. Others, such as the one of a build from the source, have none.
func numbers(version string) ([]int, bool) {
	parts := strings.Split(version, ".")
	if len(parts) != 3 {
		return nil, false
	}
	read := make([]int, 0, len(parts))
	for _, part := range parts {
		n, err := strconv.ParseUint(part, 10, 31)
		if err != nil {
			return nil, false
		}
		read = append(read, int(n))
	}
	return read, true
}

func get(ctx context.Context, client *http.Client, address string) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("User-Agent", "print-station")
	return client.Do(r)
}

// download writes a file of a release, which may be run, and gives its checksum.
func download(ctx context.Context, address, to string) (string, error) {
	answer, err := get(ctx, http.DefaultClient, address)
	if err != nil {
		return "", ErrAsk
	}
	defer func() { _ = answer.Body.Close() }()
	if answer.StatusCode != http.StatusOK {
		return "", ErrAsk
	}
	file, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700) //nolint:gosec // The program has to be allowed to run.
	if err != nil {
		return "", ErrFolder
	}
	hash := sha256.New()
	_, err = io.Copy(io.MultiWriter(file, hash), io.LimitReader(answer.Body, largest))
	if err := errors.Join(err, file.Close()); err != nil {
		return "", ErrAsk
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
