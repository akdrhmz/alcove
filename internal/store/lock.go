package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// ErrDataLocked means another Alcove process (normally the running server)
// is using the same data directory.
var ErrDataLocked = errors.New("veri dizini başka bir Alcove süreci tarafından kullanılıyor")

// AcquireDataLock takes an exclusive, non-blocking lock for a data directory.
// The running server holds it for its lifetime; the auth CLI takes it briefly
// after the service is stopped so an offline password reset cannot be
// overwritten by the live process.
func AcquireDataLock(dataDir string) (func(), error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dataDir, "alcove.lock")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, ErrDataLocked
		}
		return nil, fmt.Errorf("veri kilidi alınamadı: %w", err)
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}
