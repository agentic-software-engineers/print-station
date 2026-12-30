package bambu

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/agentic-software-engineers/print-station/internal/printer"
)

// replyTimeout is how long the storage may take for one answer.
const replyTimeout = 30 * time.Second

// freeTimeout is how long the question for the free space may take, since not every printer knows it.
const freeTimeout = 10 * time.Second

// folders are the places on the card of the printer that hold files to print. The first one takes new files.
var folders = []string{"/", "/cache/", "/model/"}

// storage is a signed-in connection to the card of the printer: FTP inside TLS from the first byte on.
type storage struct {
	address Address
	config  *tls.Config
	conn    net.Conn
	in      *bufio.Reader
}

// openStorage signs in. The connection ends with the context.
func openStorage(ctx context.Context, a Address) (*storage, error) {
	s := &storage{address: a, config: a.tlsConfig()}
	// The printer may want the connections for files to go on with the session of this one.
	s.config.ServerName, s.config.ClientSessionCache = a.Serial, tls.NewLRUClientSessionCache(4)
	conn, err := dial(ctx, a.Host, a.storagePort(), s.config)
	if err != nil {
		return nil, err
	}
	s.conn, s.in = conn, bufio.NewReader(conn)
	context.AfterFunc(ctx, s.close)
	if _, err := s.reply("220"); err != nil {
		s.close()
		return nil, err
	}
	for _, step := range []struct{ say, want string }{
		{"USER " + user, "331"}, {"PASS " + a.AccessCode, "230"}, {"PBSZ 0", "200"}, {"PROT P", "200"}, {"TYPE I", "200"},
	} {
		if _, err := s.ask(step.say, step.want); err != nil {
			s.close()
			if step.want == "230" {
				return nil, printer.ErrAccess
			}
			return nil, err
		}
	}
	return s, nil
}

func (s *storage) close() {
	_ = s.conn.Close()
}

// ask sends a command and wants one of the given codes as the answer.
func (s *storage) ask(command string, want ...string) (string, error) {
	if err := s.conn.SetDeadline(time.Now().Add(replyTimeout)); err != nil {
		return "", printer.ErrStorage
	}
	if _, err := io.WriteString(s.conn, command+"\r\n"); err != nil {
		return "", printer.ErrStorage
	}
	return s.reply(want...)
}

// reply reads an answer. One of several lines ends with the line that has a space behind the code.
func (s *storage) reply(want ...string) (string, error) {
	if err := s.conn.SetDeadline(time.Now().Add(replyTimeout)); err != nil {
		return "", printer.ErrStorage
	}
	for {
		line, err := s.in.ReadString('\n')
		if err != nil || len(line) < 4 {
			return "", printer.ErrStorage
		}
		if line[3] != ' ' && line[3] != '\r' {
			continue
		}
		for _, code := range want {
			if strings.HasPrefix(line, code) {
				return strings.TrimSpace(line[3:]), nil
			}
		}
		return "", printer.ErrStorage
	}
}

// transfer opens a connection for content, starts the command that uses it, and lets use read or write.
func (s *storage) transfer(ctx context.Context, command string, use func(*tls.Conn) error) error {
	said, err := s.ask("PASV", "227")
	if err != nil {
		return err
	}
	port, err := passivePort(said)
	if err != nil {
		return err
	}
	// The TLS handshake of this connection only starts after the command, so it is opened without one.
	raw, err := (&net.Dialer{Timeout: connectTimeout}).DialContext(ctx, "tcp", net.JoinHostPort(s.address.Host, strconv.Itoa(port)))
	if err != nil {
		return printer.ErrStorage
	}
	content := tls.Client(raw, s.config)
	defer func() { _ = content.Close() }()
	defer context.AfterFunc(ctx, func() { _ = raw.Close() })()
	if _, err := s.ask(command, "150", "125"); err != nil {
		return err
	}
	greeting, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	if err := content.HandshakeContext(greeting); err != nil {
		return printer.ErrStorage
	}
	if err := use(content); err != nil {
		return printer.ErrStorage
	}
	_ = content.Close()
	_, err = s.reply("226", "250")
	return err
}

// passivePort reads the port from an answer such as (192,0,2,1,7,232).
func passivePort(said string) (int, error) {
	_, inside, ok := strings.Cut(said, "(")
	numbers := strings.Split(strings.TrimRight(inside, ") ."), ",")
	if !ok || len(numbers) != 6 {
		return 0, printer.ErrStorage
	}
	high, highErr := strconv.Atoi(numbers[4])
	low, lowErr := strconv.Atoi(numbers[5])
	if highErr != nil || lowErr != nil || min(high, low) < 0 || max(high, low) > 255 {
		return 0, printer.ErrStorage
	}
	return high<<8 | low, nil
}

// list names the files to print in all folders. A folder the card lacks has none.
func (s *storage) list(ctx context.Context) ([]printer.Stored, error) {
	files := []printer.Stored{}
	for i, folder := range folders {
		var lines []byte
		err := s.transfer(ctx, "LIST "+folder, func(content *tls.Conn) (err error) {
			if err := content.SetDeadline(time.Now().Add(replyTimeout)); err != nil {
				return err
			}
			lines, err = io.ReadAll(io.LimitReader(content, 4<<20))
			return err
		})
		if err != nil && i == 0 {
			return nil, err
		}
		for line := range strings.Lines(string(lines)) {
			if name, size, ok := readLine(line); ok {
				files = append(files, printer.Stored{Path: folder + name, Size: size})
			}
		}
	}
	return files, nil
}

// readLine reads a line of a list: the rights, a count, the owner, the group, the size, three parts of a date, the name.
func readLine(line string) (name string, size int64, ok bool) {
	rest := strings.TrimRight(line, "\r\n")
	if !strings.HasPrefix(rest, "-") {
		return "", 0, false
	}
	for column := range 8 {
		var value string
		value, rest, ok = strings.Cut(strings.TrimLeft(rest, " "), " ")
		if !ok {
			return "", 0, false
		}
		if column == 4 {
			var err error
			if size, err = strconv.ParseInt(value, 10, 64); err != nil {
				return "", 0, false
			}
		}
	}
	return rest, size, strings.EqualFold(path.Ext(rest), ".3mf")
}

// checkPath turns down what is no file to print in one of the folders. Nothing else on the card is touched.
func checkPath(name string) error {
	folder, file := path.Split(name)
	if !slices.Contains(folders, folder) || !strings.EqualFold(path.Ext(file), ".3mf") || strings.ContainsAny(file, "\r\n\x00") {
		return printer.ErrNoStored
	}
	return nil
}

// Stored lists the files to print on the card of the printer.
func (p *Printer) Stored(ctx context.Context) (files []printer.Stored, err error) {
	err = p.withStorage(ctx, func(s *storage) (err error) {
		files, err = s.list(ctx)
		return err
	})
	return files, err
}

// Free is how many bytes the card has left. Newer printers report it, and others are asked.
func (p *Printer) Free(ctx context.Context) (size int64, ok bool) {
	p.mu.Lock()
	said := value[int64](p.report, freeKey)
	p.mu.Unlock()
	if said != nil && *said >= 0 {
		return *said << 10, true
	}
	ctx, cancel := context.WithTimeout(ctx, freeTimeout)
	defer cancel()
	err := p.withStorage(ctx, func(s *storage) error {
		answer, err := s.ask("AVBL", "213")
		if err != nil {
			return err
		}
		size, err = strconv.ParseInt(answer, 10, 64)
		return err
	})
	return size, err == nil && size >= 0
}

// Fetch copies a file from the card of the printer.
func (p *Printer) Fetch(ctx context.Context, name string, to io.Writer) error {
	if err := checkPath(name); err != nil {
		return err
	}
	return p.withStorage(ctx, func(s *storage) error {
		return s.transfer(ctx, "RETR "+name, func(content *tls.Conn) error {
			_, err := io.Copy(to, content)
			return err
		})
	})
}

// Send copies a file to the card of the printer and gives its path there.
func (p *Printer) Send(ctx context.Context, name string, content io.Reader) (string, error) {
	to := folders[0] + name
	if err := checkPath(to); err != nil {
		return "", err
	}
	err := p.withStorage(ctx, func(s *storage) error {
		return s.transfer(ctx, "STOR "+to, func(out *tls.Conn) error {
			_, err := io.Copy(out, content)
			return err
		})
	})
	if err != nil {
		return "", err
	}
	return to, nil
}

// Delete removes a file from the card of the printer.
func (p *Printer) Delete(ctx context.Context, name string) error {
	if err := checkPath(name); err != nil {
		return err
	}
	return p.withStorage(ctx, func(s *storage) error {
		_, err := s.ask("DELE "+name, "250")
		return err
	})
}

// withStorage uses the card. One connection at a time is enough for a small printer.
func (p *Printer) withStorage(ctx context.Context, use func(*storage) error) error {
	select {
	case p.card <- struct{}{}:
		defer func() { <-p.card }()
	case <-ctx.Done():
		return errors.Join(printer.ErrStorage, ctx.Err())
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s, err := openStorage(ctx, p.address)
	if err != nil {
		return err
	}
	defer s.close()
	err = use(s)
	if err != nil && ctx.Err() != nil {
		return errors.Join(printer.ErrStorage, ctx.Err())
	}
	return err
}
