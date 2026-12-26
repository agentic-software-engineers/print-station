package bambu

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"time"

	"github.com/agentic-software-engineers/print-station/internal/printer"
)

const (
	// cameraTimeout is how long a picture may take.
	cameraTimeout = 10 * time.Second
	// pictureAge is how long a picture is shown before a new one is taken.
	pictureAge = 3 * time.Second
	// pictureLimit is the size no picture of the camera reaches.
	pictureLimit = 8 << 20
)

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

// takePicture signs in to the camera, reads one picture and hangs up.
func takePicture(ctx context.Context, to Address) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, cameraTimeout)
	defer cancel()
	conn, err := to.dial(ctx, to.cameraPort())
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	// The deadline ends a read the camera leaves open.
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return nil, printer.ErrNoPicture
	}
	if _, err := conn.Write(signIn(to.AccessCode)); err != nil {
		return nil, printer.ErrNoPicture
	}
	// A header of 16 bytes leads every picture and starts with its size.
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
