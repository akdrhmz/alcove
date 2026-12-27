package ws

import (
	"bytes"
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
