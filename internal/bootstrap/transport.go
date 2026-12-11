package bootstrap

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync/atomic"
	"time"

	"github.com/i-execute/GTG/core"
)

type Transport uint8

const (
	Abridged Transport = iota
	Intermediate
	PaddedIntermediate
)

var ErrTransport = errors.New("gtg: bootstrap transport rejected")

// TransportError retains the signed server status from a framed four-byte
// transport error. It is not an RPC error and contains no FloodWait duration.
type TransportError struct{ Code int32 }

func (e *TransportError) Error() string { return fmt.Sprintf("gtg: transport status %d", e.Code) }

func framedTransportError(packet []byte, padded bool) error {
	// Padded transport errors may have 0–15 padding bytes. Padded quick ACKs
	// have the reserved -1 marker, not a transport status. Bare intermediate
	// and abridged quick ACKs are recognized before this function is called.
	if len(packet) < 4 || (!padded && len(packet) != 4) || (padded && len(packet) > 19) {
		return nil
	}
	code := int32(binary.LittleEndian.Uint32(packet))
	if code < 0 && code != -1 {
		return &TransportError{Code: code}
	}
	return nil
}

type Connection struct {
	connection  net.Conn
	transport   Transport
	box         *core.Obfuscation
	records     bool
	source      io.Reader
	packetCheck atomic.Pointer[packetCheck]
}

type packetCheck func([]byte) error

func Dial(ctx context.Context, address string, transport Transport) (*Connection, error) {
	dialer := net.Dialer{Timeout: 10 * time.Second}
	connection, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	result := &Connection{
		connection: connection,
		transport:  transport,
		source:     bufio.NewReaderSize(connection, 32*1024),
	}
	if err := result.writeOpening(); err != nil {
		_ = connection.Close()
		return nil, err
	}
	return result, nil
}

func (x *Connection) Close() error {
	if x == nil || x.connection == nil {
		return nil
	}
	err := x.connection.Close()
	if x.box != nil {
		x.box.Destroy()
		x.box = nil
	}
	return err
}

func (x *Connection) SetDeadline(deadline time.Time) error {
	if x == nil || x.connection == nil {
		return ErrTransport
	}
	return x.connection.SetDeadline(deadline)
}

func (x *Connection) WritePacket(packet []byte) error {
	_, err := x.WritePacketTracked(packet)
	return err
}

// WritePacketTracked frames and writes packet, returning the exact byte count
// handed to the underlying socket after transport framing and obfuscation.
func (x *Connection) WritePacketTracked(packet []byte) (int, error) {
	if x == nil || x.connection == nil || len(packet) == 0 || len(packet) > 1<<20 || len(packet)&3 != 0 {
		return 0, ErrTransport
	}
	if check := x.packetCheck.Load(); check != nil {
		if err := (*check)(packet); err != nil {
			return 0, err
		}
	}
	if x.box != nil {
		framed, err := encodeTransport(x.transport, packet, time.Now())
		if err != nil {
			return 0, err
		}
		sealed := make([]byte, len(framed))
		if err := x.box.Encrypt(sealed, framed); err != nil {
			clear(framed)
			clear(sealed)
			return 0, ErrTransport
		}
		clear(framed)
		outbound := sealed
		if x.records {
			outbound = frameAppData(sealed)
			clear(sealed)
		}
		n := len(outbound)
		err = writeAll(x.connection, outbound)
		clear(outbound)
		return n, err
	}
	switch x.transport {
	case Abridged:
		return x.writeAbridged(packet)
	case Intermediate:
		return x.writeIntermediate(packet, false)
	case PaddedIntermediate:
		return x.writeIntermediate(packet, true)
	default:
		return 0, ErrTransport
	}
}

func (x *Connection) ReadPacket() ([]byte, error) {
	if x == nil || x.connection == nil {
		return nil, ErrTransport
	}
	switch x.transport {
	case Abridged:
		return x.readAbridged()
	case Intermediate, PaddedIntermediate:
		return x.readIntermediate()
	default:
		return nil, ErrTransport
	}
}

func (x *Connection) writeOpening() error {
	switch x.transport {
	case Abridged:
		return writeAll(x.connection, []byte{0xef})
	case Intermediate:
		var opening [4]byte
		binary.LittleEndian.PutUint32(opening[:], 0xeeeeeeee)
		return writeAll(x.connection, opening[:])
	case PaddedIntermediate:
		var opening [4]byte
		binary.LittleEndian.PutUint32(opening[:], 0xdddddddd)
		return writeAll(x.connection, opening[:])
	default:
		return ErrTransport
	}
}

func writeFrame(conn net.Conn, header, payload []byte) error {
	total := len(header) + len(payload)
	if total <= 1024 {
		var stack [1024]byte
		n := copy(stack[:], header)
		n += copy(stack[n:], payload)
		err := writeAll(conn, stack[:n])
		clear(stack[:n])
		return err
	}
	buffers := net.Buffers{header, payload}
	_, err := buffers.WriteTo(conn)
	return err
}

func (x *Connection) writeAbridged(packet []byte) (int, error) {
	words := len(packet) >> 2
	if words >= 1<<24 {
		return 0, ErrTransport
	}
	var hdr [4]byte
	var hdrLen int
	if words < 0x7f {
		hdrLen = 1
		hdr[0] = byte(words)
	} else {
		hdrLen = 4
		hdr[0] = 0x7f
		hdr[1] = byte(words)
		hdr[2] = byte(words >> 8)
		hdr[3] = byte(words >> 16)
	}
	err := writeFrame(x.connection, hdr[:hdrLen], packet)
	return hdrLen + len(packet), err
}

func padTransportPacket(packet []byte, pad int) ([]byte, error) {
	if pad <= 0 {
		return packet, nil
	}
	if pad > 3 {
		return nil, ErrTransport
	}
	padding := make([]byte, pad)
	if _, err := io.ReadFull(rand.Reader, padding); err != nil {
		return nil, err
	}
	return append(append([]byte(nil), packet...), padding...), nil
}

func (x *Connection) writeIntermediate(packet []byte, padded bool) (int, error) {
	pad := 0
	if padded {
		pad = int(time.Now().UnixNano() % 4)
	}
	body, err := padTransportPacket(packet, pad)
	if err != nil {
		return 0, err
	}
	if len(body) == 0 || len(body) > 1<<20 {
		return 0, ErrTransport
	}
	var header [4]byte
	binary.LittleEndian.PutUint32(header[:], uint32(len(body)))
	err = writeFrame(x.connection, header[:], body)
	return 4 + len(body), err
}

func (x *Connection) readAbridged() ([]byte, error) {
	var first [1]byte
	if _, err := io.ReadFull(x.src(), first[:]); err != nil {
		return nil, err
	}
	words := int(first[0])
	if words&0x80 != 0 {
		// Abridged quick ACK tokens are byte-swapped and have the first MSB set.
		ack := make([]byte, 4)
		ack[0] = first[0]
		if _, err := io.ReadFull(x.src(), ack[1:]); err != nil {
			clear(ack)
			return nil, err
		}
		return ack, nil
	}
	if words == 0x7f {
		var length [3]byte
		if _, err := io.ReadFull(x.src(), length[:]); err != nil {
			return nil, err
		}
		words = int(length[0]) | int(length[1])<<8 | int(length[2])<<16
	}
	if words == 0 || words > 1<<18 {
		return nil, ErrTransport
	}
	packet := make([]byte, words*4)
	if _, err := io.ReadFull(x.src(), packet); err != nil {
		clear(packet)
		return nil, err
	}
	if err := framedTransportError(packet, false); err != nil {
		clear(packet)
		return nil, err
	}
	return packet, nil
}

func (x *Connection) readIntermediate() ([]byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(x.src(), header[:]); err != nil {
		return nil, err
	}
	value := binary.LittleEndian.Uint32(header[:])
	if value&0x80000000 != 0 {
		return append([]byte(nil), header[:]...), nil
	}
	length := int(value)
	if length == 0 || length > 1<<20 {
		return nil, ErrTransport
	}
	packet := make([]byte, length)
	if _, err := io.ReadFull(x.src(), packet); err != nil {
		clear(packet)
		return nil, err
	}
	if err := framedTransportError(packet, x.transport == PaddedIntermediate); err != nil {
		clear(packet)
		return nil, err
	}
	if pad := length % 4; pad > 0 {
		if x.transport == Intermediate {
			clear(packet)
			return nil, ErrTransport
		}
		clear(packet[length-pad:])
		packet = packet[:length-pad]
	}
	return packet, nil
}

// The encrypted envelope is 24 bytes followed by a multiple of 16 bytes.
// Padded-intermediate framing can append up to 15 unauthenticated transport
// bytes. readIntermediate removes byte misalignment; remove the remaining
// aligned transport padding before the authenticated crypto decoder sees it.
func encryptedTransportPacket(packet []byte, transport Transport) []byte {
	if transport == PaddedIntermediate && len(packet) >= 40 {
		padding := (len(packet) - 24) & 15
		clear(packet[len(packet)-padding:])
		return packet[:len(packet)-padding]
	}
	return packet
}

func plainTransportPacket(packet []byte, transport Transport) []byte {
	if transport == PaddedIntermediate && len(packet) >= 20 && binary.LittleEndian.Uint64(packet[:8]) == 0 {
		length := int64(binary.LittleEndian.Uint32(packet[16:20]))
		end := 20 + length
		if length >= 4 && length&3 == 0 && end <= int64(len(packet)) && int64(len(packet))-end <= 15 {
			clear(packet[end:])
			return packet[:end]
		}
	}
	return packet
}

func writeAll(writer io.Writer, data []byte) error {
	for len(data) != 0 {
		count, err := writer.Write(data)
		if err != nil {
			return err
		}
		if count <= 0 || count > len(data) {
			return ErrTransport
		}
		data = data[count:]
	}
	return nil
}

func (x *Connection) src() io.Reader {
	if x.source != nil {
		return x.source
	}
	return x.connection
}
