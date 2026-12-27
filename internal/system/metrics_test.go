package system

import "testing"

func TestSnapshotSanity(t *testing.T) {
	c := NewCollector()
	snap := c.Snapshot()
	if snap.CPUCores < 1 {
		t.Fatalf("expected CPUCores >= 1, got %d", snap.CPUCores)
	}
	if snap.MemTotal == 0 {
		t.Fatalf("expected MemTotal > 0 on Linux host")
	}
	if snap.MeasuredAt == 0 {
		t.Fatalf("expected non-zero MeasuredAt")
	}
	if len(snap.History) == 0 {
		t.Fatalf("expected at least 1 history sample point")
	}
}
