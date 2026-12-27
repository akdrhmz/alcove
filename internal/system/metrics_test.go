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

func TestParseProcMountsLineUnescapesOctal(t *testing.T) {
	line := `/dev/sdb1 /mnt/My\040Drive\011A\134B ext4 rw,relatime 0 0`
	dev, mount, fstype, ok := parseProcMountsLine(line)
	if !ok {
		t.Fatal("expected ok")
	}
	if dev != "/dev/sdb1" || mount != "/mnt/My Drive\tA\\B" || fstype != "ext4" {
		t.Fatalf("got dev=%q mount=%q fstype=%q", dev, mount, fstype)
	}
}

func TestCalcCPUPctGuardsIdleUnderflow(t *testing.T) {
	// If idle counter slightly decreases (e.g., iowait jitter), uint64 subtraction must not underflow.
	got := calcCPUPct(1000, 800, 1100, 795)
	if got != 100 {
		t.Fatalf("expected 100 on idle regression without underflow, got %v", got)
	}
	// Normal 25% utilization: dt=200, di=150 -> (200-150)/200 = 25%
	got2 := calcCPUPct(1000, 800, 1200, 950)
	if got2 != 25 {
		t.Fatalf("expected 25, got %v", got2)
	}
}
