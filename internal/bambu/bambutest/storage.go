package bambutest

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"io"
	"maps"
	"net"
	"path"
	"strings"
)

// Put lays a file on the card of the printer.
func (p *Printer) Put(name, content string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.files[name] = content
}

// Files are the files on the card, by their paths.
func (p *Printer) Files() map[string]string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return maps.Clone(p.files)
}

// answerStorage speaks as much FTP as the printer does. The card has the folders / and /cache.
func (p *Printer) answerStorage(conn net.Conn, config *tls.Config) {
	say := func(line string) { _, _ = io.WriteString(conn, line+"\r\n") }
	say("220-Welcome")
	say("220 ready")
	var content net.Listener
	defer func() {
		if content != nil {
			_ = content.Close()
		}
	}()
	in := bufio.NewScanner(conn)
	for in.Scan() {
		command, value, _ := strings.Cut(in.Text(), " ")
		switch command {
		case "USER":
			say("331 the password")
		case "PASS":
			if value != AccessCode {
				say("530 no")
				return
			}
			say("230 hello")
		case "PBSZ", "PROT", "TYPE":
			say("200 fine")
		case "PASV":
			var err error
			if content, err = tls.Listen("tcp", "127.0.0.1:0", config); err != nil {
				return
			}
			port := content.Addr().(*net.TCPAddr).Port
			// The address inside is wrong on purpose: the one the printer was reached at counts.
			say(fmt.Sprintf("227 Entering Passive Mode (0,0,0,0,%d,%d)", port>>8, port&0xff))
		case "LIST", "RETR", "STOR":
			p.transfer(command, value, content, say)
		case "AVBL":
			if p.Free == "" {
				say("502 unknown")
				continue
			}
			say("213 " + p.Free)
		case "DELE":
			if _, ok := p.Files()[value]; !ok {
				say("550 there is no such thing")
				continue
			}
			p.mu.Lock()
			delete(p.files, value)
			p.mu.Unlock()
			say("250 gone")
		default:
			say("502 unknown")
		}
	}
}

func (p *Printer) transfer(command, name string, listener net.Listener, say func(string)) {
	defer func() { _ = listener.Close() }()
	out, known := p.Files()[name]
	if command == "LIST" {
		out, known = p.list(name), name == "/" || name == "/cache/"
	}
	if command != "STOR" && !known {
		say("550 there is no such thing")
		return
	}
	say("150 here it comes")
	conn, err := listener.Accept()
	if err != nil {
		return
	}
	if command == "STOR" {
		got, _ := io.ReadAll(conn)
		p.Put(name, string(got))
	} else {
		_, _ = io.WriteString(conn, out)
	}
	// The real one hangs up without a word as well.
	_ = conn.(*tls.Conn).NetConn().Close()
	say("226 done")
}

func (p *Printer) list(folder string) string {
	var lines strings.Builder
	lines.WriteString("drwxr-xr-x   1 root  root         0 Jan 01  2026 some folder.3mf\r\n")
	for name, content := range p.Files() {
		if in, file := path.Split(name); in == folder {
			_, _ = fmt.Fprintf(&lines, "-rw-r--r--   1 root  root  %8d Jan 01 12:00 %s\r\n", len(content), file)
		}
	}
	return lines.String()
}
