package bootstrap

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/i-execute/GTG/core"
)

var ErrWS = errors.New("gtg: websocket transport rejected")

var ErrWSPadded = errors.New("gtg: padded intermediate is not supported on websocket: the /apiws gateway resets the stream; use intermediate or abridged")

type wsCloseError struct {
	code uint16
}

func (e wsCloseError) Error() string {
	return fmt.Sprintf("gtg: websocket closed by server (close code %d)", e.code)
}

func (e wsCloseError) Unwrap() error {
	return io.EOF
}

const (
	wsMaxMessage = 1 << 21
	wsMaxFrame   = 1 << 21
	wsGUID       = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

	wsText         = 0x1
	wsBinary       = 0x2
	wsContinuation = 0x0
	wsClose        = 0x8
	wsPing         = 0x9
	wsPong         = 0xA
)

var wsDCHosts = map[int]string{
	1: "pluto.web.telegram.org",
	2: "venus.web.telegram.org",
	3: "aurora.web.telegram.org",
	4: "vesta.web.telegram.org",
	5: "flora.web.telegram.org",
}

func wsTagFor(transport Transport) ([4]byte, bool) {
	switch transport {
	case Abridged:
		return [4]byte{0xef, 0xef, 0xef, 0xef}, true
	case Intermediate:
		return [4]byte{0xee, 0xee, 0xee, 0xee}, true
	case PaddedIntermediate:
		return [4]byte{0xdd, 0xdd, 0xdd, 0xdd}, true
	default:
		return [4]byte{}, false
	}
}

type wsConn struct {
	raw    net.Conn
	wmu    sync.Mutex
	rbuf   []byte
	frag   []byte
	closed atomic.Bool
}

func (x *wsConn) Read(p []byte) (int, error) {
	for len(x.rbuf) == 0 {
		if err := x.readMessage(); err != nil {
			return 0, err
		}
	}
	n := copy(p, x.rbuf)
	x.rbuf = x.rbuf[n:]
	if len(x.rbuf) == 0 {
		x.rbuf = nil
	}
	return n, nil
}

func (x *wsConn) Write(p []byte) (int, error) {
	if err := x.writeFrame(wsBinary, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (x *wsConn) Close() error {
	if x == nil || x.raw == nil {
		return nil
	}
	if x.closed.CompareAndSwap(false, true) {
		_ = x.writeFrame(wsClose, []byte{0x03, 0xe8})
	}
	return x.raw.Close()
}

func (x *wsConn) LocalAddr() net.Addr                { return x.raw.LocalAddr() }
func (x *wsConn) RemoteAddr() net.Addr               { return x.raw.RemoteAddr() }
func (x *wsConn) SetDeadline(t time.Time) error      { return x.raw.SetDeadline(t) }
func (x *wsConn) SetReadDeadline(t time.Time) error  { return x.raw.SetReadDeadline(t) }
func (x *wsConn) SetWriteDeadline(t time.Time) error { return x.raw.SetWriteDeadline(t) }

func (x *wsConn) readMessage() error {
	for {
		fin, opcode, payload, err := x.readFrame()
		if err != nil {
			return err
		}
		switch {
		case opcode == wsClose:
			code := uint16(0)
			if len(payload) >= 2 {
				code = binary.BigEndian.Uint16(payload[:2])
			}
			clear(payload)
			if x.closed.CompareAndSwap(false, true) {
				_ = x.writeFrame(wsClose, []byte{0x03, 0xe8})
			}
			return wsCloseError{code}
		case opcode == wsPing:
			if err := x.writeFrame(wsPong, payload); err != nil {
				clear(payload)
				return err
			}
			clear(payload)
		case opcode == wsPong:
			clear(payload)
		case opcode == wsText || opcode == wsBinary || opcode == wsContinuation:
			if opcode == wsContinuation {
				if x.frag == nil {
					clear(payload)
					return ErrWS
				}
				x.frag = append(x.frag, payload...)
				clear(payload)
				if len(x.frag) > wsMaxMessage {
					clear(x.frag)
					x.frag = nil
					return ErrWS
				}
				if fin {
					x.rbuf = append(x.rbuf, x.frag...)
					clear(x.frag)
					x.frag = nil
					return nil
				}
				continue
			}
			if x.frag != nil {
				clear(payload)
				return ErrWS
			}
			if len(payload) > wsMaxMessage {
				clear(payload)
				return ErrWS
			}
			if !fin {
				x.frag = append(x.frag, payload...)
				clear(payload)
				continue
			}
			x.rbuf = append(x.rbuf, payload...)
			clear(payload)
			return nil
		default:
			clear(payload)
			return ErrWS
		}
	}
}

func (x *wsConn) readFrame() (bool, byte, []byte, error) {
	var header [2]byte
	if _, err := io.ReadFull(x.raw, header[:]); err != nil {
		return false, 0, nil, err
	}
	if header[0]&0x70 != 0 {
		return false, 0, nil, ErrWS
	}
	fin := header[0]&0x80 != 0
	opcode := header[0] & 0x0f
	if header[1]&0x80 != 0 {
		return false, 0, nil, ErrWS
	}
	length := uint64(header[1] & 0x7f)
	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(x.raw, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(x.raw, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
		if length>>63 != 0 {
			return false, 0, nil, ErrWS
		}
	}
	if length > wsMaxFrame {
		return false, 0, nil, ErrWS
	}
	if opcode >= 0x8 && (!fin || length > 125) {
		return false, 0, nil, ErrWS
	}
	payload := make([]byte, int(length))
	if _, err := io.ReadFull(x.raw, payload); err != nil {
		clear(payload)
		return false, 0, nil, err
	}
	return fin, opcode, payload, nil
}

func (x *wsConn) writeFrame(opcode byte, payload []byte) error {
	x.wmu.Lock()
	defer x.wmu.Unlock()
	if x.raw == nil {
		return ErrWS
	}
	length := uint64(len(payload))
	header := []byte{0x80 | opcode}
	switch {
	case length <= 125:
		header = append(header, byte(0x80)|byte(length))
	case length <= 0xffff:
		header = append(header, 0x80|126, byte(length>>8), byte(length))
	default:
		header = append(header, 0x80|127)
		var ext [8]byte
		binary.BigEndian.PutUint64(ext[:], length)
		header = append(header, ext[:]...)
	}
	mask := make([]byte, 4)
	if _, err := rand.Read(mask); err != nil {
		clear(header)
		return err
	}
	header = append(header, mask...)
	framed := make([]byte, 0, len(header)+len(payload))
	framed = append(framed, header...)
	masked := make([]byte, len(payload))
	for index, value := range payload {
		masked[index] = value ^ mask[index%4]
	}
	framed = append(framed, masked...)
	_, err := x.raw.Write(framed)
	clear(header)
	clear(masked)
	clear(framed)
	return err
}

func wsAcceptKey(key string) string {
	digest := sha1.Sum([]byte(key + wsGUID))
	return base64.StdEncoding.EncodeToString(digest[:])
}

func wsHandshake(ctx context.Context, raw net.Conn, host string) (*wsConn, error) {
	deadline := time.Now().Add(15 * time.Second)
	if value, ok := ctx.Deadline(); ok && value.Before(deadline) {
		deadline = value
	}
	if err := raw.SetDeadline(deadline); err != nil {
		return nil, err
	}
	key := make([]byte, 16)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	encoded := base64.StdEncoding.EncodeToString(key)
	clear(key)
	request := "GET /apiws HTTP/1.1\r\n" +
		"Host: " + host + "\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Key: " + encoded + "\r\n" +
		"Sec-WebSocket-Version: 13\r\n" +
		"Sec-WebSocket-Protocol: binary\r\n" +
		"Origin: https://web.telegram.org\r\n\r\n"
	if _, err := io.WriteString(raw, request); err != nil {
		return nil, err
	}
	reader := bufio.NewReaderSize(raw, 8192)
	response, err := http.ReadResponse(reader, &http.Request{Method: "GET"})
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusSwitchingProtocols {
		return nil, ErrWS
	}
	if !strings.EqualFold(response.Header.Get("Upgrade"), "websocket") {
		return nil, ErrWS
	}
	if response.Header.Get("Sec-WebSocket-Accept") != wsAcceptKey(encoded) {
		return nil, ErrWS
	}
	if !strings.EqualFold(response.Header.Get("Sec-WebSocket-Protocol"), "binary") {
		return nil, ErrWS
	}
	if err := raw.SetDeadline(time.Time{}); err != nil {
		return nil, err
	}
	return &wsConn{raw: raw}, nil
}

func DialWebSocket(ctx context.Context, dc int, transport Transport) (*Connection, error) {
	if transport == PaddedIntermediate {
		return nil, ErrWSPadded
	}
	if dc == 0 {
		return nil, ErrWS
	}
	abs := dc
	if abs < 0 {
		abs = -abs
	}
	host, ok := wsDCHosts[abs]
	if !ok {
		return nil, ErrWS
	}
	tag, ok := wsTagFor(transport)
	if !ok {
		return nil, ErrWS
	}
	dialer := net.Dialer{Timeout: 10 * time.Second}
	raw, err := tls.DialWithDialer(&dialer, "tcp", host+":443", &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	if err != nil {
		return nil, err
	}
	conn, err := wsHandshake(ctx, raw, host)
	if err != nil {
		_ = raw.Close()
		return nil, err
	}
	init, box, err := core.NewObfuscatedInit(int32(dc), tag, nil)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := writeAll(conn, init); err != nil {
		box.Destroy()
		_ = conn.Close()
		return nil, err
	}
	return &Connection{connection: conn, transport: transport, box: box, records: false, source: newDecryptReader(conn, box, false)}, nil
}

func DialWebSocketExistingAuth(ctx context.Context, dc int, transport Transport, authKey []byte, serverSalt [8]byte, timeOffset int64) (*EncryptedSession, error) {
	if transport == PaddedIntermediate {
		return nil, ErrWSPadded
	}
	if transport != Abridged && transport != Intermediate {
		return nil, ErrWS
	}
	connection, err := DialWebSocket(ctx, dc, transport)
	if err != nil {
		return nil, err
	}
	endpoint, err := WSHandshakeEndpoint(dc)
	if err != nil {
		_ = connection.Close()
		return nil, err
	}
	return DialEncrypted(ctx, AuthResult{AuthKey: authKey, ServerSalt: serverSalt, TimeOffset: timeOffset, Endpoint: endpoint, Transport: transport, connection: connection})
}

func absDC(dc int) int {
	if dc < 0 {
		return -dc
	}
	return dc
}

func WSHandshakeEndpoint(dc int) (string, error) {
	abs := absDC(dc)
	host, ok := wsDCHosts[abs]
	if !ok {
		return "", ErrWS
	}
	return "wss://" + host + "/apiws", nil
}
