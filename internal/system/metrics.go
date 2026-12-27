package system

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type DiskMetric struct {
	Mount   string  `json:"mount"`
	Device  string  `json:"device"`
	FSType  string  `json:"fs_type"`
	Total   uint64  `json:"total"`
	Used    uint64  `json:"used"`
	Free    uint64  `json:"free"`
	UsedPct float64 `json:"used_pct"`
}

type NetMetric struct {
	RxBytes    uint64  `json:"rx_bytes"`
	TxBytes    uint64  `json:"tx_bytes"`
	RxPerSec   float64 `json:"rx_per_sec"`
	TxPerSec   float64 `json:"tx_per_sec"`
	Interfaces int     `json:"interfaces"`
}

type SamplePoint struct {
	TS     int64   `json:"ts"`
	CPUPct float64 `json:"cpu_pct"`
	MemPct float64 `json:"mem_pct"`
	RxRate float64 `json:"rx_rate"`
	TxRate float64 `json:"tx_rate"`
}

type Snapshot struct {
	Hostname   string        `json:"hostname"`
	OS         string        `json:"os"`
	Kernel     string        `json:"kernel"`
	Arch       string        `json:"arch"`
	UptimeSec  int64         `json:"uptime_sec"`
	CPUCores   int           `json:"cpu_cores"`
	CPUPct     float64       `json:"cpu_pct"`
	Load1      float64       `json:"load1"`
	Load5      float64       `json:"load5"`
	Load15     float64       `json:"load15"`
	TempC      float64       `json:"temp_c"`
	MemTotal   uint64        `json:"mem_total"`
	MemUsed    uint64        `json:"mem_used"`
	MemPct     float64       `json:"mem_pct"`
	SwapTotal  uint64        `json:"swap_total"`
	SwapUsed   uint64        `json:"swap_used"`
	Disks      []DiskMetric  `json:"disks"`
	Devices    []string      `json:"devices"`
	Network    NetMetric     `json:"network"`
	IPs        []string      `json:"ips"`
	History    []SamplePoint `json:"history"`
	MeasuredAt int64         `json:"measured_at"`
}

const maxHistoryPoints = 40

type Collector struct {
	snapMu       sync.Mutex
	cached       Snapshot
	cachedAt     time.Time
	mu           sync.Mutex
	prevTotal    uint64
	prevIdle     uint64
	prevRx       uint64
	prevTx       uint64
	prevSampleAt time.Time
	lastCPUPct   float64
	history      []SamplePoint
}

func NewCollector() *Collector {
	c := &Collector{}
	c.prevTotal, c.prevIdle = readCPUStat()
	c.prevRx, c.prevTx, _ = readNetDev()
	c.prevSampleAt = time.Now()
	return c
}

const snapshotTTL = 5 * time.Second

func (c *Collector) Snapshot() Snapshot {
	c.snapMu.Lock()
	defer c.snapMu.Unlock()
	now := time.Now()
	if !c.cachedAt.IsZero() && now.Sub(c.cachedAt) < snapshotTTL {
		return c.cached
	}
	host, _ := os.Hostname()

	c.mu.Lock()
	total, idle := readCPUStat()
	if total > c.prevTotal {
		c.lastCPUPct = calcCPUPct(c.prevTotal, c.prevIdle, total, idle)
		c.prevTotal, c.prevIdle = total, idle
	}
	cpuPct := c.lastCPUPct

	rx, tx, ifCount := readNetDev()
	elapsed := now.Sub(c.prevSampleAt).Seconds()
	var rxRate, txRate float64
	if elapsed >= 0.4 {
		if rx >= c.prevRx {
			rxRate = float64(rx-c.prevRx) / elapsed
		}
		if tx >= c.prevTx {
			txRate = float64(tx-c.prevTx) / elapsed
		}
		c.prevRx, c.prevTx, c.prevSampleAt = rx, tx, now
	}
	c.mu.Unlock()

	l1, l5, l15 := readLoadAvg()
	memTot, memUsed, swapTot, swapUsed := readMemInfo()
	memPct := 0.0
	if memTot > 0 {
		memPct = float64(memUsed) * 100.0 / float64(memTot)
	}

	c.mu.Lock()
	pt := SamplePoint{TS: now.Unix(), CPUPct: cpuPct, MemPct: memPct, RxRate: rxRate, TxRate: txRate}
	if len(c.history) == 0 || now.Unix()-c.history[len(c.history)-1].TS >= 3 {
		c.history = append(c.history, pt)
		if len(c.history) > maxHistoryPoints {
			c.history = c.history[len(c.history)-maxHistoryPoints:]
		}
	}
	histCopy := make([]SamplePoint, len(c.history))
	copy(histCopy, c.history)
	c.mu.Unlock()

	snap := Snapshot{
		Hostname:   host,
		OS:         readOSPrettyName(),
		Kernel:     readTrimmed("/proc/sys/kernel/osrelease"),
		Arch:       runtime.GOARCH,
		UptimeSec:  readUptime(),
		CPUCores:   runtime.NumCPU(),
		CPUPct:     cpuPct,
		Load1:      l1,
		Load5:      l5,
		Load15:     l15,
		TempC:      readCPUTemp(),
		MemTotal:   memTot,
		MemUsed:    memUsed,
		MemPct:     memPct,
		SwapTotal:  swapTot,
		SwapUsed:   swapUsed,
		Disks:      readDisks(),
		Devices:    readDevices(),
		Network:    NetMetric{RxBytes: rx, TxBytes: tx, RxPerSec: rxRate, TxPerSec: txRate, Interfaces: ifCount},
		IPs:        readHostIPs(),
		History:    histCopy,
		MeasuredAt: now.Unix(),
	}
	c.cached = snap
	c.cachedAt = now
	return snap
}

func readTrimmed(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func readOSPrettyName() string {
	b, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return runtime.GOOS
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "PRETTY_NAME=") {
			return strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), "\"'")
		}
	}
	return runtime.GOOS
}

func readUptime() int64 {
	fields := strings.Fields(readTrimmed("/proc/uptime"))
	if len(fields) == 0 {
		return 0
	}
	f, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0
	}
	return int64(f)
}

func readLoadAvg() (float64, float64, float64) {
	fields := strings.Fields(readTrimmed("/proc/loadavg"))
	if len(fields) < 3 {
		return 0, 0, 0
	}
	l1, _ := strconv.ParseFloat(fields[0], 64)
	l5, _ := strconv.ParseFloat(fields[1], 64)
	l15, _ := strconv.ParseFloat(fields[2], 64)
	return l1, l5, l15
}

func calcCPUPct(prevTotal, prevIdle, total, idle uint64) float64 {
	if total <= prevTotal {
		return 0
	}
	dt := float64(total - prevTotal)
	var di float64
	if idle >= prevIdle {
		di = float64(idle - prevIdle)
	}
	pct := (dt - di) * 100.0 / dt
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

func readCPUStat() (total, idle uint64) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	if sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 5 && fields[0] == "cpu" {
			for i := 1; i < len(fields); i++ {
				v, _ := strconv.ParseUint(fields[i], 10, 64)
				total += v
				if i == 4 || i == 5 { // idle + iowait
					idle += v
				}
			}
		}
	}
	return total, idle
}

func readMemInfo() (total, used, swapTotal, swapUsed uint64) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0, 0, 0
	}
	defer f.Close()
	vals := map[string]uint64{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		k := strings.TrimSuffix(fields[0], ":")
		v, _ := strconv.ParseUint(fields[1], 10, 64)
		vals[k] = v * 1024
	}
	total = vals["MemTotal"]
	avail := vals["MemAvailable"]
	if avail == 0 {
		avail = vals["MemFree"] + vals["Buffers"] + vals["Cached"]
	}
	if total > avail {
		used = total - avail
	}
	swapTotal = vals["SwapTotal"]
	if swapTotal > vals["SwapFree"] {
		swapUsed = swapTotal - vals["SwapFree"]
	}
	return total, used, swapTotal, swapUsed
}

func readCPUTemp() float64 {
	if matches, err := filepath.Glob("/sys/class/thermal/thermal_zone*/temp"); err == nil {
		for _, p := range matches {
			if v, err := strconv.ParseFloat(readTrimmed(p), 64); err == nil && v > 1000 && v < 130000 {
				return v / 1000.0
			}
		}
	}
	if matches, err := filepath.Glob("/sys/class/hwmon/hwmon*/temp1_input"); err == nil {
		for _, p := range matches {
			if v, err := strconv.ParseFloat(readTrimmed(p), 64); err == nil && v > 1000 && v < 130000 {
				return v / 1000.0
			}
		}
	}
	return 0
}

func readNetDev() (rx, tx uint64, count int) {
	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return 0, 0, 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		colon := strings.IndexByte(line, ':')
		if colon < 0 {
			continue
		}
		iface := strings.TrimSpace(line[:colon])
		if iface == "lo" || strings.HasPrefix(iface, "veth") || strings.HasPrefix(iface, "docker") || strings.HasPrefix(iface, "br-") {
			continue
		}
		fields := strings.Fields(line[colon+1:])
		if len(fields) < 9 {
			continue
		}
		r, _ := strconv.ParseUint(fields[0], 10, 64)
		t, _ := strconv.ParseUint(fields[8], 10, 64)
		rx += r
		tx += t
		count++
	}
	return rx, tx, count
}

// readDevices lists the device paths a Compose service may commonly request.
// It never opens devices; only names already present on the host are returned.
func readDevices() []string {
	out := []string{}
	add := func(path string) {
		if info, err := os.Stat(path); err == nil && (info.Mode().IsDir() || info.Mode()&os.ModeDevice != 0) {
			out = append(out, path)
		}
	}
	entries, err := os.ReadDir("/dev")
	if err != nil {
		return out
	}
	for _, e := range entries {
		name := e.Name()
		rel := "/dev/" + name
		keep := name == "dri" || name == "kfd" || name == "snd" || name == "bus" ||
			strings.HasPrefix(name, "nvidia") || strings.HasPrefix(name, "video") ||
			strings.HasPrefix(name, "ttyUSB") || strings.HasPrefix(name, "ttyACM")
		if !keep {
			continue
		}
		add(rel)
		if e.IsDir() && (name == "dri" || name == "snd") {
			if sub, err := os.ReadDir(rel); err == nil {
				for _, child := range sub {
					add(rel + "/" + child.Name())
				}
			}
		}
	}
	add("/dev/bus/usb")
	if sub, err := os.ReadDir("/dev/bus/usb"); err == nil {
		for _, child := range sub {
			rel := "/dev/bus/usb/" + child.Name()
			add(rel)
			if sub2, err := os.ReadDir(rel); err == nil {
				for _, leaf := range sub2 {
					add(rel + "/" + leaf.Name())
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

func parseProcMountsLine(line string) (dev, mount, fstype string, ok bool) {
	fields := strings.Fields(line)
	if len(fields) < 3 {
		return "", "", "", false
	}
	return unescapeMountField(fields[0]), unescapeMountField(fields[1]), fields[2], true
}

func readDisks() []DiskMetric {
	f, err := os.Open("/proc/mounts")
	if err != nil {
		return nil
	}
	defer f.Close()
	seenDev := map[string]bool{}
	var out []DiskMetric
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		dev, mount, fstype, ok := parseProcMountsLine(sc.Text())
		if !ok {
			continue
		}
		if !strings.HasPrefix(dev, "/dev/") {
			continue
		}
		if strings.HasPrefix(mount, "/boot") || strings.HasPrefix(mount, "/snap") || strings.Contains(mount, "/docker/overlay") {
			continue
		}
		if seenDev[dev] {
			continue
		}
		if fi, err := os.Stat(mount); err != nil || !fi.IsDir() {
			continue
		}
		var st syscall.Statfs_t
		if err := syscall.Statfs(mount, &st); err != nil || st.Blocks == 0 {
			continue
		}
		seenDev[dev] = true
		total := st.Blocks * uint64(st.Bsize)
		free := st.Bavail * uint64(st.Bsize)
		used := uint64(0)
		if total > free {
			used = total - free
		}
		pct := 0.0
		if total > 0 {
			pct = float64(used) * 100.0 / float64(total)
		}
		out = append(out, DiskMetric{
			Mount:   mount,
			Device:  dev,
			FSType:  fstype,
			Total:   total,
			Used:    used,
			Free:    free,
			UsedPct: pct,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Mount == "/" {
			return true
		}
		if out[j].Mount == "/" {
			return false
		}
		return out[i].Mount < out[j].Mount
	})
	return out
}

func readHostIPs() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var ips []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if strings.HasPrefix(iface.Name, "veth") || strings.HasPrefix(iface.Name, "br-") || strings.HasPrefix(iface.Name, "docker") {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP.To4() != nil && !ipnet.IP.IsLoopback() {
				ips = append(ips, fmt.Sprintf("%s (%s)", ipnet.IP.String(), iface.Name))
			}
		}
	}
	sort.Strings(ips)
	return ips
}
