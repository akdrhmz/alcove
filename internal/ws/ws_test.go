package ws

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"runtime"
	"testing"
)

func TestReadFrameValidation(t *testing.T) {
	for _, raw := range [][]byte{
		{0x81, 0},                // unmasked client frame
		{0x09, 0x80, 0, 0, 0, 0}, // fragmented ping
		{0x89, 0xfe, 0, 126},     // oversized ping
		{0xc1, 0x80, 0, 0, 0, 0}, // reserved bit
		{0x83, 0x80, 0, 0, 0, 0}, // reserved opcode
	} {
		if _, _, _, err := ReadFrame(bytes.NewReader(raw), 1024, true); err == nil {
			t.Errorf("accepted invalid frame %x", raw)
		}
	}
	fin, op, got, err := ReadFrame(bytes.NewReader([]byte{0x81, 0x81, 1, 2, 3, 4, 'x' ^ 1}), 1024, true)
	if err != nil || !fin || op != 1 || string(got) != "x" {
		t.Fatalf("masked frame: %v %d %q %v", fin, op, got, err)
	}
}

func TestReadFrameTruncatedLargeHeaderNoPrealloc(t *testing.T) {
	// 16 MiB frame header (masked client binary frame) with only 4 bytes of payload.
	var hdr [14]byte
	hdr[0] = 0x82
	hdr[1] = 0x80 | 127
	binary.BigEndian.PutUint64(hdr[2:10], 16<<20)
	copy(hdr[10:14], []byte{1, 2, 3, 4})
	raw := append(hdr[:], 'a', 'b', 'c', 'd')

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)

	_, _, _, err := ReadFrame(bytes.NewReader(raw), 16<<20, true)
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("expected io.ErrUnexpectedEOF, got %v", err)
	}

	runtime.ReadMemStats(&after)
	allocDelta := after.TotalAlloc - before.TotalAlloc
	if allocDelta > 1<<20 {
		t.Fatalf("truncated 16 MiB frame allocated %d bytes (should not preallocate 16 MiB)", allocDelta)
	}
}
