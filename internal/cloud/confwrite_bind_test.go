package cloud

import (
	"errors"
	"os"
	"syscall"
	"testing"
)

func TestConfwriteKeepsOriginalWhenAtomicReplaceFails(t *testing.T) {
	if os.Getenv("ALCOVE_TEST_RCLONE_BIND") != "1" {
		t.Skip("requires a disposable container with a file bind mount at /fixture/rclone.conf")
	}
	const path = "/fixture/rclone.conf"
	const original = "[fixture]\ntype = webdav\nurl = http://example.invalid/original\n"
	before, err := os.ReadFile(path)
	if err != nil || string(before) != original {
		t.Fatalf("unexpected disposable config fixture: %v", err)
	}
	// Linux refuses rename over the single-file bind mount, but WriteFile
	// would succeed. Even a writable filesystem must preserve the old bytes.
	err = updateRemoteSection(t.Context(), "unused", path, "fixture", [][2]string{{"url", "http://example.invalid/new"}}, false)
	after, readErr := os.ReadFile(path)
	if !errors.Is(err, syscall.EBUSY) || readErr != nil || string(after) != original {
		t.Fatalf("bind-mount error=%v, read error=%v, preserved=%v", err, readErr, string(after) == original)
	}
}
