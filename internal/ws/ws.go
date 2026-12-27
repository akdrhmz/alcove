// Package ws implements the RFC 6455 framing shared by the terminal and VNC bridges.
package ws

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
)

const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

func Hijack(w http.ResponseWriter, key, subprotocol string) (net.Conn, *bufio.ReadWriter, error) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "hijack desteklenmiyor", http.StatusInternalServerError)
		return nil, nil, errors.New("hijack desteklenmiyor")
	}
	conn, brw, err := hj.Hijack()
	if err != nil {
		return nil, nil, err
	}
	sum := sha1.Sum([]byte(key + wsGUID))
	accept := base64.StdEncoding.EncodeToString(sum[:])
	var sb strings.Builder
	sb.WriteString("HTTP/1.1 101 Switching Protocols\r\n")
	sb.WriteString("Upgrade: websocket\r\n")
	sb.WriteString("Connection: Upgrade\r\n")
	sb.WriteString("Sec-WebSocket-Accept: ")
	sb.WriteString(accept)
	sb.WriteString("\r\n")
	if subprotocol != "" {
		sb.WriteString("Sec-WebSocket-Protocol: ")
		sb.WriteString(subprotocol)
		sb.WriteString("\r\n")
	}
	sb.WriteString("\r\n")
	if _, err := brw.WriteString(sb.String()); err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	if err := brw.Flush(); err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	return conn, brw, nil
}

func ReadFrame(r io.Reader, maxBytes uint64, maskedClient bool) (fin bool, opcode byte, payload []byte, err error) {
	var hdr [2]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return false, 0, nil, err
	}
	fin = hdr[0]&0x80 != 0
	opcode = hdr[0] & 0x0F
	masked := hdr[1]&0x80 != 0
	if hdr[0]&0x70 != 0 || masked != maskedClient || (opcode > 2 && opcode < 8) || opcode > 10 {
		return false, 0, nil, errors.New("geçersiz websocket çerçevesi")
	}
	length := uint64(hdr[1] & 0x7F)
	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}
	if length > maxBytes {
		return false, 0, nil, errors.New("websocket çerçevesi çok büyük")
	}
	// Control frames cannot exceed 125 bytes per RFC 6455.
	if opcode >= 0x8 && (length > 125 || !fin) {
		return false, 0, nil, errors.New("geçersiz kontrol çerçevesi")
	}
	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(r, mask[:]); err != nil {
			return false, 0, nil, err
		}
	}
	if length > 0 {
		initCap := int(length)
		if initCap > 4096 {
			initCap = 4096
		}
		buf := make([]byte, 0, initCap)
		lr := io.LimitReader(r, int64(length))
		var chunk [4096]byte
		for uint64(len(buf)) < length {
			n, rerr := lr.Read(chunk[:])
			if n > 0 {
				buf = append(buf, chunk[:n]...)
			}
			if rerr != nil {
				if errors.Is(rerr, io.EOF) {
					break
				}
				return false, 0, nil, rerr
			}
		}
		if uint64(len(buf)) != length {
			return false, 0, nil, io.ErrUnexpectedEOF
		}
		payload = buf
	} else {
		payload = []byte{}
	}
	if masked {
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
	}
	return fin, opcode, payload, nil
}

func WriteFrame(w io.Writer, opcode byte, payload []byte) error {
	var hdr [10]byte
	hdr[0] = 0x80 | (opcode & 0x0F)
	n := len(payload)
	var hlen int
	switch {
	case n < 126:
		hdr[1] = byte(n)
		hlen = 2
	case n <= 65535:
		hdr[1] = 126
		binary.BigEndian.PutUint16(hdr[2:4], uint16(n))
		hlen = 4
	default:
		hdr[1] = 127
		binary.BigEndian.PutUint64(hdr[2:10], uint64(n))
		hlen = 10
	}
	if _, err := w.Write(hdr[:hlen]); err != nil {
		return err
	}
	if n > 0 {
		_, err := w.Write(payload)
		return err
	}
	return nil
}
