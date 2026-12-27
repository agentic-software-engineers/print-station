package bambu

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"io"
	"net"
	"sync"
	"time"

	"github.com/agentic-software-engineers/print-station/internal/printer"
)

const (
	// cameraTimeout is how long the next picture may take.
	cameraTimeout = 10 * time.Second
	// pictureAge is how old a picture may be to be shown.
	pictureAge = 3 * time.Second
	// usualPatience is how long the camera goes on after the last one looked.
	usualPatience = 15 * time.Second
	// pictureLimit is the size no picture of the camera reaches.
	pictureLimit = 8 << 20
)

// shot is the next picture. Everyone who waits for it gets the same answer.
type shot struct {
	// done closes when the picture is there, or will not come.
	done    chan struct{}
	picture []byte
	err     error
}

func newShot() *shot { return &shot{done: make(chan struct{})} }

// camera keeps one connection open while someone watches, and shares its pictures.
type camera struct {
	address Address
	// patience replaces usualPatience when it is not 0.
	patience time.Duration

	mu      sync.Mutex
	picture []byte
	taken   time.Time
	looked  time.Time
	// stop ends the connection, and is nil while there is none.
	stop context.CancelFunc
	next *shot
}

// look gives the newest picture, and waits for one when there is none.
func (c *camera) look(ctx context.Context) ([]byte, error) {
	c.mu.Lock()
	c.looked = time.Now()
	if c.stop == nil {
		// The connection serves everyone, so it does not end with the request that started it.
		streaming, stop := context.WithCancel(context.WithoutCancel(ctx))
		c.stop, c.next = stop, newShot()
		go c.watch(streaming, stop)
	}
	if time.Since(c.taken) < pictureAge {
		defer c.mu.Unlock()
		return c.picture, nil
	}
	next := c.next
	c.mu.Unlock()
	select {
	case <-next.done:
		return next.picture, next.err
	case <-ctx.Done():
		return nil, printer.ErrNoPicture
	}
}

// watch takes in pictures until nobody looks any more, the connection breaks or close ends it.
func (c *camera) watch(ctx context.Context, stop context.CancelFunc) {
	defer stop()
	conn, err := c.address.dial(ctx, c.address.cameraPort())
	if err != nil {
		c.end(err)
		return
	}
	defer func() { _ = conn.Close() }()
	// Closing the connection ends a read in progress.
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()
	if _, err := conn.Write(signIn(c.address.AccessCode)); err != nil {
		c.end(printer.ErrNoPicture)
		return
	}
	for {
		picture, err := readPicture(conn)
		if err != nil {
			c.end(err)
			return
		}
		if !c.take(picture) {
			return
		}
	}
}

// take shows a picture to everyone who waits, and says whether to go on.
func (c *camera) take(picture []byte) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.picture, c.taken = picture, time.Now()
	c.next.picture = picture
	close(c.next.done)
	c.next = newShot()
	if time.Since(c.looked) > cmp.Or(c.patience, usualPatience) {
		c.stop = nil
		return false
	}
	return true
}

// end tells everyone who waits that no picture comes.
func (c *camera) end(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.next.err, c.stop = err, nil
	close(c.next.done)
}

func (c *camera) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stop != nil {
		c.stop()
	}
}

// signIn is the packet the camera expects first: a header of 16 bytes, then the user and the access code in fields of
// 32 bytes each.
func signIn(code string) []byte {
	packet := make([]byte, 80)
	binary.LittleEndian.PutUint32(packet[0:], 0x40)
	binary.LittleEndian.PutUint32(packet[4:], 0x3000)
	copy(packet[16:48], user)
	copy(packet[48:80], code)
	return packet
}

// readPicture reads the next picture: a header of 16 bytes that starts with its size, then the picture.
func readPicture(conn net.Conn) ([]byte, error) {
	if err := conn.SetReadDeadline(time.Now().Add(cameraTimeout)); err != nil {
		return nil, printer.ErrNoPicture
	}
	header := make([]byte, 16)
	if _, err := io.ReadFull(conn, header); err != nil {
		return nil, printer.ErrNoPicture
	}
	size := binary.LittleEndian.Uint32(header)
	if size > pictureLimit {
		return nil, printer.ErrNoPicture
	}
	picture := make([]byte, size)
	if _, err := io.ReadFull(conn, picture); err != nil || !bytes.HasPrefix(picture, []byte{0xff, 0xd8}) {
		return nil, printer.ErrNoPicture
	}
	return picture, nil
}
