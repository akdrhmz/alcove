package server

import (
	"testing"
	"time"

	"github.com/akdrhmz/alcove/internal/updater"
)

func TestInvalidateImageUpdatesClearsCache(t *testing.T) {
	s := &Server{}
	s.imgUpdCache = &updater.Result{Updates: 2}
	s.imgUpdAt = time.Now()
	s.invalidateImageUpdates()
	if s.imgUpdCache != nil || !s.imgUpdAt.IsZero() {
		t.Fatalf("cache not cleared: %+v at=%v", s.imgUpdCache, s.imgUpdAt)
	}
	if s.imgUpdGen != 1 {
		t.Fatalf("generation = %d, want 1", s.imgUpdGen)
	}
}
