package docker

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	socketPath string
	http       *http.Client
	demoMode   bool
}

type EngineInfo struct {
	Available         bool   `json:"available"`
	Socket            string `json:"socket"`
	Runtime           string `json:"runtime"`
	Version           string `json:"version"`
	OS                string `json:"os"`
	Arch              string `json:"arch"`
	ContainersTotal   int    `json:"containers_total"`
	ContainersRunning int    `json:"containers_running"`
	ContainersStopped int    `json:"containers_stopped"`
	ImagesTotal       int    `json:"images_total"`
	ComposeAvailable  bool   `json:"compose_available"`
	ComposeVersion    string `json:"compose_version,omitempty"`
	Error             string `json:"error,omitempty"`
}

type PortBinding struct {
	IP          string `json:"ip,omitempty"`
	PrivatePort int    `json:"private_port"`
	PublicPort  int    `json:"public_port,omitempty"`
	Type        string `json:"type"`
}

type Container struct {
	ID             string            `json:"id"`
	ShortID        string            `json:"short_id"`
	Name           string            `json:"name"`
	Image          string            `json:"image"`
	State          string            `json:"state"`
	Status         string            `json:"status"`
	Health         string            `json:"health,omitempty"`
	Created        int64             `json:"created"`
	Ports          []PortBinding     `json:"ports"`
	WebPort        int               `json:"web_port,omitempty"`
	ComposeProject string            `json:"compose_project,omitempty"`
	ComposeService string            `json:"compose_service,omitempty"`
	Labels         map[string]string `json:"labels,omitempty"`
	ProxyURL       string            `json:"proxy_url,omitempty"`
}

type ContainerStats struct {
	ID       string  `json:"id"`
	CPUPct   float64 `json:"cpu_pct"`
	MemUsed  uint64  `json:"mem_used"`
	MemLimit uint64  `json:"mem_limit"`
	MemPct   float64 `json:"mem_pct"`
	NetRx    uint64  `json:"net_rx"`
	NetTx    uint64  `json:"net_tx"`
	PIDs     uint64  `json:"pids"`
}

type ContainerDetail struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Image         string            `json:"image"`
	Created       string            `json:"created"`
	State         string            `json:"state"`
	RestartPolicy string            `json:"restart_policy"`
	Cmd           []string          `json:"cmd"`
	Env           []string          `json:"env"`
	Mounts        []MountInfo       `json:"mounts"`
	Networks      []NetworkEndpoint `json:"networks"`
	Labels        map[string]string `json:"labels"`
	NetworkMode   string            `json:"network_mode,omitempty"`
	ExposedPorts  []int             `json:"exposed_ports,omitempty"`
}

type MountInfo struct {
	Type        string `json:"type"`
	Source      string `json:"source"`
	Destination string `json:"destination"`
	RW          bool   `json:"rw"`
}

type NetworkEndpoint struct {
	Name      string `json:"name"`
	IPAddress string `json:"ip_address"`
	Gateway   string `json:"gateway"`
}

type Image struct {
	ID      string   `json:"id"`
	ShortID string   `json:"short_id"`
	Tags    []string `json:"tags"`
	Size    int64    `json:"size"`
	Created int64    `json:"created"`
}

type Volume struct {
	Name       string `json:"name"`
	Driver     string `json:"driver"`
	Mountpoint string `json:"mountpoint"`
	CreatedAt  string `json:"created_at"`
}

type Network struct {
	ID       string `json:"id"`
	ShortID  string `json:"short_id"`
	Name     string `json:"name"`
	Driver   string `json:"driver"`
	Scope    string `json:"scope"`
	Internal bool   `json:"internal"`
}

func NewClient(socketPath string, demoMode bool) *Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socketPath)
		},
		MaxIdleConns:    8,
		IdleConnTimeout: 30 * time.Second,
	}
	return &Client{
		socketPath: socketPath,
		http:       &http.Client{Transport: tr, Timeout: 90 * time.Second},
		demoMode:   demoMode,
	}
}

func (c *Client) SocketPath() string { return c.socketPath }

func (c *Client) do(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, "http://docker"+path, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.http.Do(req)
}

func (c *Client) doJSON(ctx context.Context, method, path string, out any) error {
	resp, err := c.do(ctx, method, path, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("docker %s %s: %s (%s)", method, path, resp.Status, strings.TrimSpace(string(msg)))
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out)
}

func (c *Client) Info(ctx context.Context) EngineInfo {
	if c.demoMode {
		return demoInfo()
	}
	var raw struct {
		ServerVersion     string `json:"ServerVersion"`
		OperatingSystem   string `json:"OperatingSystem"`
		Architecture      string `json:"Architecture"`
		Containers        int    `json:"Containers"`
		ContainersRunning int    `json:"ContainersRunning"`
		ContainersStopped int    `json:"ContainersStopped"`
		Images            int    `json:"Images"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/info", &raw); err != nil {
		return EngineInfo{
			Available: false,
			Socket:    c.socketPath,
			Error:     err.Error(),
		}
	}
	rt := "Docker"
	if strings.Contains(strings.ToLower(c.socketPath), "podman") {
		rt = "Podman"
	}
	return EngineInfo{
		Available:         true,
		Socket:            c.socketPath,
		Runtime:           rt,
		Version:           raw.ServerVersion,
		OS:                raw.OperatingSystem,
		Arch:              raw.Architecture,
		ContainersTotal:   raw.Containers,
		ContainersRunning: raw.ContainersRunning,
		ContainersStopped: raw.ContainersStopped,
		ImagesTotal:       raw.Images,
	}
}

func (c *Client) Containers(ctx context.Context) ([]Container, error) {
	if c.demoMode {
		return demoContainers(), nil
	}
	var raw []struct {
		ID      string            `json:"Id"`
		Names   []string          `json:"Names"`
		Image   string            `json:"Image"`
		State   string            `json:"State"`
		Status  string            `json:"Status"`
		Created int64             `json:"Created"`
		Labels  map[string]string `json:"Labels"`
		Ports   []struct {
			IP          string `json:"IP"`
			PrivatePort int    `json:"PrivatePort"`
			PublicPort  int    `json:"PublicPort"`
			Type        string `json:"Type"`
		} `json:"Ports"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/containers/json?all=true", &raw); err != nil {
		return nil, err
	}
	out := make([]Container, 0, len(raw))
	for _, r := range raw {
		name := r.ID
		if len(r.Names) > 0 {
			name = strings.TrimPrefix(r.Names[0], "/")
		}
		shortID := r.ID
		if len(shortID) > 12 {
			shortID = shortID[:12]
		}
		ports := make([]PortBinding, 0, len(r.Ports))
		seenPort := map[string]bool{}
		webPort := 0
		for _, p := range r.Ports {
			key := fmt.Sprintf("%s/%d/%d/%s", p.IP, p.PublicPort, p.PrivatePort, p.Type)
			if seenPort[key] {
				continue
			}
			seenPort[key] = true
			ports = append(ports, PortBinding{
				IP:          p.IP,
				PrivatePort: p.PrivatePort,
				PublicPort:  p.PublicPort,
				Type:        p.Type,
			})
			if p.PublicPort > 0 && p.Type == "tcp" {
				webPort = pickPreferredWebPort(webPort, p.PublicPort, p.PrivatePort)
			}
		}
		sort.Slice(ports, func(i, j int) bool { return ports[i].PublicPort < ports[j].PublicPort })
		// Nginx Proxy Manager admin arayüzü (konteyner içi 81) genellikle 80/443 dışında yayınlanır.
		for _, p := range ports {
			if p.PrivatePort == 81 && p.PublicPort > 0 && p.Type == "tcp" {
				webPort = p.PublicPort
			}
		}

		health := ""
		stLow := strings.ToLower(r.Status)
		switch {
		case strings.Contains(stLow, "(unhealthy)"):
			health = "unhealthy"
		case strings.Contains(stLow, "(healthy)"):
			health = "healthy"
		case strings.Contains(stLow, "(starting)"), strings.Contains(stLow, "(health: starting)"):
			health = "starting"
		}

		out = append(out, Container{
			ID:             r.ID,
			ShortID:        shortID,
			Name:           name,
			Image:          r.Image,
			State:          strings.ToLower(r.State),
			Status:         r.Status,
			Health:         health,
			Created:        r.Created,
			Ports:          ports,
			WebPort:        webPort,
			ComposeProject: r.Labels["com.docker.compose.project"],
			ComposeService: r.Labels["com.docker.compose.service"],
			Labels:         r.Labels,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i].State == "running") != (out[j].State == "running") {
			return out[i].State == "running"
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

func pickPreferredWebPort(current, pub, priv int) int {
	if current == 0 {
		return pub
	}
	isHTTP := func(p int) bool {
		switch p {
		case 80, 443, 3000, 3001, 5000, 8000, 8080, 8081, 8096, 8123, 8384, 8443, 9000, 9443:
			return true
		}
		return false
	}
	if isHTTP(priv) && !isHTTP(current) {
		return pub
	}
	if pub < current && !isHTTP(current) {
		return pub
	}
	return current
}

func (c *Client) Action(ctx context.Context, id, action string) error {
	if c.demoMode {
		return nil
	}
	esc := url.PathEscape(id)
	switch action {
	case "start":
		return c.doJSON(ctx, http.MethodPost, "/containers/"+esc+"/start", nil)
	case "stop":
		return c.doJSON(ctx, http.MethodPost, "/containers/"+esc+"/stop?t=10", nil)
	case "restart":
		return c.doJSON(ctx, http.MethodPost, "/containers/"+esc+"/restart?t=10", nil)
	case "remove":
		return c.doJSON(ctx, http.MethodDelete, "/containers/"+esc+"?force=true", nil)
	default:
		return fmt.Errorf("geçersiz işlem: %s", action)
	}
}

func (c *Client) Inspect(ctx context.Context, id string) (ContainerDetail, error) {
	if c.demoMode {
		return demoDetail(id), nil
	}
	var raw struct {
		ID      string `json:"Id"`
		Name    string `json:"Name"`
		Created string `json:"Created"`
		State   struct {
			Status string `json:"Status"`
		} `json:"State"`
		Config struct {
			Image        string              `json:"Image"`
			Cmd          []string            `json:"Cmd"`
			Env          []string            `json:"Env"`
			Labels       map[string]string   `json:"Labels"`
			ExposedPorts map[string]struct{} `json:"ExposedPorts"`
		} `json:"Config"`
		HostConfig struct {
			NetworkMode   string `json:"NetworkMode"`
			RestartPolicy struct {
				Name string `json:"Name"`
			} `json:"RestartPolicy"`
		} `json:"HostConfig"`
		Mounts []struct {
			Type        string `json:"Type"`
			Source      string `json:"Source"`
			Destination string `json:"Destination"`
			RW          bool   `json:"RW"`
		} `json:"Mounts"`
		NetworkSettings struct {
			Networks map[string]struct {
				IPAddress string `json:"IPAddress"`
				Gateway   string `json:"Gateway"`
			} `json:"Networks"`
		} `json:"NetworkSettings"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/containers/"+url.PathEscape(id)+"/json", &raw); err != nil {
		return ContainerDetail{}, err
	}
	mounts := make([]MountInfo, 0, len(raw.Mounts))
	for _, m := range raw.Mounts {
		mounts = append(mounts, MountInfo{Type: m.Type, Source: m.Source, Destination: m.Destination, RW: m.RW})
	}
	nets := make([]NetworkEndpoint, 0, len(raw.NetworkSettings.Networks))
	for name, n := range raw.NetworkSettings.Networks {
		nets = append(nets, NetworkEndpoint{Name: name, IPAddress: n.IPAddress, Gateway: n.Gateway})
	}
	sort.Slice(nets, func(i, j int) bool { return nets[i].Name < nets[j].Name })
	exposed := make([]int, 0, len(raw.Config.ExposedPorts))
	for k := range raw.Config.ExposedPorts {
		parts := strings.Split(k, "/")
		if len(parts) == 2 && parts[1] != "tcp" {
			continue
		}
		if p, err := strconv.Atoi(parts[0]); err == nil && p > 0 {
			exposed = append(exposed, p)
		}
	}
	sort.Ints(exposed)
	return ContainerDetail{
		ID:            raw.ID,
		Name:          strings.TrimPrefix(raw.Name, "/"),
		Image:         raw.Config.Image,
		Created:       raw.Created,
		State:         raw.State.Status,
		RestartPolicy: raw.HostConfig.RestartPolicy.Name,
		Cmd:           raw.Config.Cmd,
		Env:           raw.Config.Env,
		Mounts:        mounts,
		Networks:      nets,
		Labels:        raw.Config.Labels,
		NetworkMode:   raw.HostConfig.NetworkMode,
		ExposedPorts:  exposed,
	}, nil
}

func (c *Client) Logs(ctx context.Context, id string, tail int, timestamps bool) (string, error) {
	if c.demoMode {
		return demoLogs(id), nil
	}
	if tail <= 0 || tail > 5000 {
		tail = 200
	}
	q := fmt.Sprintf("/containers/%s/logs?stdout=true&stderr=true&tail=%d&timestamps=%t",
		url.PathEscape(id), tail, timestamps)
	resp, err := c.do(ctx, http.MethodGet, q, nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", fmt.Errorf("loglar okunamadı: %s (%s)", resp.Status, strings.TrimSpace(string(b)))
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", err
	}
	return demuxDockerLogs(raw), nil
}

// demuxDockerLogs strips Docker's 8-byte multiplexed stream frames when present.
func demuxDockerLogs(raw []byte) string {
	if len(raw) < 8 || (raw[0] != 1 && raw[0] != 2 && raw[0] != 0) || raw[1] != 0 || raw[2] != 0 || raw[3] != 0 {
		return string(raw)
	}
	var out bytes.Buffer
	pos := 0
	for pos+8 <= len(raw) {
		stream := raw[pos]
		if (stream != 0 && stream != 1 && stream != 2) || raw[pos+1] != 0 || raw[pos+2] != 0 || raw[pos+3] != 0 {
			return string(raw)
		}
		sz := int(binary.BigEndian.Uint32(raw[pos+4 : pos+8]))
		pos += 8
		if sz < 0 || pos+sz > len(raw) {
			out.Write(raw[pos:])
			break
		}
		out.Write(raw[pos : pos+sz])
		pos += sz
	}
	return out.String()
}

func (c *Client) Stats(ctx context.Context, id string) (ContainerStats, error) {
	if c.demoMode {
		return demoStats(id), nil
	}
	var raw struct {
		CPUStats struct {
			CPUUsage struct {
				TotalUsage  uint64   `json:"total_usage"`
				PercpuUsage []uint64 `json:"percpu_usage"`
			} `json:"cpu_usage"`
			SystemUsage uint64 `json:"system_cpu_usage"`
			OnlineCPUs  uint64 `json:"online_cpus"`
		} `json:"cpu_stats"`
		PreCPUStats struct {
			CPUUsage struct {
				TotalUsage uint64 `json:"total_usage"`
			} `json:"cpu_usage"`
			SystemUsage uint64 `json:"system_cpu_usage"`
		} `json:"precpu_stats"`
		MemoryStats struct {
			Usage uint64            `json:"usage"`
			Limit uint64            `json:"limit"`
			Stats map[string]uint64 `json:"stats"`
		} `json:"memory_stats"`
		Networks map[string]struct {
			RxBytes uint64 `json:"rx_bytes"`
			TxBytes uint64 `json:"tx_bytes"`
		} `json:"networks"`
		PidsStats struct {
			Current uint64 `json:"current"`
		} `json:"pids_stats"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/containers/"+url.PathEscape(id)+"/stats?stream=false", &raw); err != nil {
		return ContainerStats{}, err
	}
	cpuDelta := float64(raw.CPUStats.CPUUsage.TotalUsage) - float64(raw.PreCPUStats.CPUUsage.TotalUsage)
	sysDelta := float64(raw.CPUStats.SystemUsage) - float64(raw.PreCPUStats.SystemUsage)
	cpus := float64(raw.CPUStats.OnlineCPUs)
	if cpus == 0 {
		cpus = float64(len(raw.CPUStats.CPUUsage.PercpuUsage))
	}
	if cpus == 0 {
		cpus = 1
	}
	cpuPct := 0.0
	if sysDelta > 0 && cpuDelta > 0 {
		cpuPct = (cpuDelta / sysDelta) * cpus * 100.0
	}
	memUsed := raw.MemoryStats.Usage
	if cache := raw.MemoryStats.Stats["cache"]; cache > 0 && memUsed > cache {
		memUsed -= cache
	} else if inactive := raw.MemoryStats.Stats["inactive_file"]; inactive > 0 && memUsed > inactive {
		memUsed -= inactive
	}
	memPct := 0.0
	if raw.MemoryStats.Limit > 0 {
		memPct = float64(memUsed) * 100.0 / float64(raw.MemoryStats.Limit)
	}
	var rx, tx uint64
	for _, n := range raw.Networks {
		rx += n.RxBytes
		tx += n.TxBytes
	}
	return ContainerStats{
		ID:       id,
		CPUPct:   cpuPct,
		MemUsed:  memUsed,
		MemLimit: raw.MemoryStats.Limit,
		MemPct:   memPct,
		NetRx:    rx,
		NetTx:    tx,
		PIDs:     raw.PidsStats.Current,
	}, nil
}

// ImageDigests returns the RepoDigests recorded for a local image reference.
func (c *Client) ImageDigests(ctx context.Context, ref string) ([]string, error) {
	if c.demoMode {
		return nil, nil
	}
	var raw struct {
		RepoDigests []string `json:"RepoDigests"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/images/"+url.PathEscape(strings.TrimSpace(ref))+"/json", &raw); err != nil {
		return nil, err
	}
	return raw.RepoDigests, nil
}

func (c *Client) Images(ctx context.Context) ([]Image, error) {
	if c.demoMode {
		return demoImages(), nil
	}
	var raw []struct {
		ID       string   `json:"Id"`
		RepoTags []string `json:"RepoTags"`
		Size     int64    `json:"Size"`
		Created  int64    `json:"Created"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/images/json", &raw); err != nil {
		return nil, err
	}
	out := make([]Image, 0, len(raw))
	for _, r := range raw {
		short := strings.TrimPrefix(r.ID, "sha256:")
		if len(short) > 12 {
			short = short[:12]
		}
		tags := r.RepoTags
		if len(tags) == 0 {
			tags = []string{"<none>:<none>"}
		}
		out = append(out, Image{ID: r.ID, ShortID: short, Tags: tags, Size: r.Size, Created: r.Created})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Size > out[j].Size })
	return out, nil
}

func (c *Client) RemoveImage(ctx context.Context, id string) error {
	if c.demoMode {
		return nil
	}
	return c.doJSON(ctx, http.MethodDelete, "/images/"+url.PathEscape(id)+"?force=false", nil)
}

func (c *Client) PruneImages(ctx context.Context) (uint64, error) {
	if c.demoMode {
		return 0, nil
	}
	var res struct {
		SpaceReclaimed uint64 `json:"SpaceReclaimed"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/images/prune", &res); err != nil {
		return 0, err
	}
	return res.SpaceReclaimed, nil
}

func (c *Client) Volumes(ctx context.Context) ([]Volume, error) {
	if c.demoMode {
		return demoVolumes(), nil
	}
	var raw struct {
		Volumes []struct {
			Name       string `json:"Name"`
			Driver     string `json:"Driver"`
			Mountpoint string `json:"Mountpoint"`
			CreatedAt  string `json:"CreatedAt"`
		} `json:"Volumes"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/volumes", &raw); err != nil {
		return nil, err
	}
	out := make([]Volume, 0, len(raw.Volumes))
	for _, v := range raw.Volumes {
		out = append(out, Volume{Name: v.Name, Driver: v.Driver, Mountpoint: v.Mountpoint, CreatedAt: v.CreatedAt})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (c *Client) RemoveVolume(ctx context.Context, name string) error {
	if c.demoMode {
		return nil
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("birim adı boş")
	}
	return c.doJSON(ctx, http.MethodDelete, "/volumes/"+url.PathEscape(name), nil)
}

func (c *Client) PruneVolumes(ctx context.Context) (uint64, error) {
	if c.demoMode {
		return 0, nil
	}
	var res struct {
		SpaceReclaimed uint64 `json:"SpaceReclaimed"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/volumes/prune", &res); err != nil {
		return 0, err
	}
	return res.SpaceReclaimed, nil
}

func (c *Client) Networks(ctx context.Context) ([]Network, error) {
	if c.demoMode {
		return demoNetworks(), nil
	}
	var raw []struct {
		ID       string `json:"Id"`
		Name     string `json:"Name"`
		Driver   string `json:"Driver"`
		Scope    string `json:"Scope"`
		Internal bool   `json:"Internal"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/networks", &raw); err != nil {
		return nil, err
	}
	out := make([]Network, 0, len(raw))
	for _, n := range raw {
		short := n.ID
		if len(short) > 12 {
			short = short[:12]
		}
		out = append(out, Network{ID: n.ID, ShortID: short, Name: n.Name, Driver: n.Driver, Scope: n.Scope, Internal: n.Internal})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// ---- Optional Demo Mode (ALCOVE_DEMO=1) for UI preview without Docker ----

func demoInfo() EngineInfo {
	return EngineInfo{
		Available: true, Socket: "demo://local", Runtime: "Docker (Demo)",
		Version: "27.5.1", OS: "Linux Homelab", Arch: "x86_64",
		ContainersTotal: 6, ContainersRunning: 5, ContainersStopped: 1, ImagesTotal: 6,
	}
}

func demoContainers() []Container {
	now := time.Now().Unix()
	return []Container{
		{ID: "demo-adguard", ShortID: "a1b2c3d4e5f6", Name: "adguardhome", Image: "adguard/adguardhome:latest", State: "running", Status: "Up 14 days (healthy)", Health: "healthy", Created: now - 86400*14, Ports: []PortBinding{{PrivatePort: 3000, PublicPort: 3000, Type: "tcp"}}, WebPort: 3000, ComposeProject: "adguard", ComposeService: "adguardhome"},
		{ID: "demo-jellyfin", ShortID: "b2c3d4e5f6a1", Name: "jellyfin", Image: "jellyfin/jellyfin:latest", State: "running", Status: "Up 9 days (healthy)", Health: "healthy", Created: now - 86400*9, Ports: []PortBinding{{PrivatePort: 8096, PublicPort: 8096, Type: "tcp"}}, WebPort: 8096, ComposeProject: "media", ComposeService: "jellyfin"},
		{ID: "demo-kuma", ShortID: "c3d4e5f6a1b2", Name: "uptime-kuma", Image: "louislam/uptime-kuma:1", State: "running", Status: "Up 21 days (healthy)", Health: "healthy", Created: now - 86400*21, Ports: []PortBinding{{PrivatePort: 3001, PublicPort: 3001, Type: "tcp"}}, WebPort: 3001, ComposeProject: "monitoring", ComposeService: "uptime-kuma"},
		{ID: "demo-vault", ShortID: "d4e5f6a1b2c3", Name: "vaultwarden", Image: "vaultwarden/server:latest", State: "running", Status: "Up 21 days", Created: now - 86400*21, Ports: []PortBinding{{PrivatePort: 80, PublicPort: 8222, Type: "tcp"}}, WebPort: 8222, ComposeProject: "vaultwarden", ComposeService: "vaultwarden"},
		{ID: "demo-pdf", ShortID: "e5f6a1b2c3d4", Name: "stirling-pdf", Image: "frooodle/s-pdf:latest", State: "running", Status: "Up 4 days", Created: now - 86400*4, Ports: []PortBinding{{PrivatePort: 8080, PublicPort: 8085, Type: "tcp"}}, WebPort: 8085, ComposeProject: "tools", ComposeService: "stirling-pdf"},
		{ID: "demo-sync", ShortID: "f6a1b2c3d4e5", Name: "syncthing", Image: "lscr.io/linuxserver/syncthing:latest", State: "exited", Status: "Exited (0) 2 hours ago", Created: now - 86400*30, Ports: []PortBinding{{PrivatePort: 8384, PublicPort: 8384, Type: "tcp"}}, WebPort: 8384, ComposeProject: "backup", ComposeService: "syncthing"},
	}
}

func demoStats(id string) ContainerStats {
	seed := uint64(len(id) * 17)
	return ContainerStats{
		ID: id, CPUPct: float64(1+seed%7) + 0.4,
		MemUsed: (85 + seed%220) << 20, MemLimit: 8 << 30, MemPct: 2.3,
		NetRx: 42 << 20, NetTx: 18 << 20, PIDs: 14,
	}
}

func demoDetail(id string) ContainerDetail {
	return ContainerDetail{
		ID: id, Name: strings.TrimPrefix(id, "demo-"), Image: "demo/service:latest",
		Created: time.Now().Add(-72 * time.Hour).Format(time.RFC3339), State: "running",
		RestartPolicy: "unless-stopped", Env: []string{"TZ=Europe/Istanbul", "PUID=1000"},
		Mounts:   []MountInfo{{Type: "bind", Source: "/data/apps/" + id, Destination: "/config", RW: true}},
		Networks: []NetworkEndpoint{{Name: "alcove_default", IPAddress: "172.18.0.5", Gateway: "172.18.0.1"}},
	}
}

func demoLogs(id string) string {
	t := time.Now().Format("2006-01-02 15:04:05")
	return fmt.Sprintf("%s [INFO] %s started cleanly\n%s [INFO] Listening on HTTP interface\n%s [INFO] Health check OK (status=200)\n", t, id, t, t)
}

func demoImages() []Image {
	now := time.Now().Unix()
	return []Image{
		{ID: "sha256:111111111111", ShortID: "111111111111", Tags: []string{"jellyfin/jellyfin:latest"}, Size: 940 << 20, Created: now - 86400*10},
		{ID: "sha256:222222222222", ShortID: "222222222222", Tags: []string{"frooodle/s-pdf:latest"}, Size: 620 << 20, Created: now - 86400*6},
		{ID: "sha256:333333333333", ShortID: "333333333333", Tags: []string{"louislam/uptime-kuma:1"}, Size: 410 << 20, Created: now - 86400*20},
		{ID: "sha256:444444444444", ShortID: "444444444444", Tags: []string{"adguard/adguardhome:latest"}, Size: 74 << 20, Created: now - 86400*14},
	}
}

func demoVolumes() []Volume {
	return []Volume{
		{Name: "adguard_work", Driver: "local", Mountpoint: "/var/lib/docker/volumes/adguard_work/_data"},
		{Name: "jellyfin_config", Driver: "local", Mountpoint: "/var/lib/docker/volumes/jellyfin_config/_data"},
		{Name: "uptime_kuma_data", Driver: "local", Mountpoint: "/var/lib/docker/volumes/uptime_kuma_data/_data"},
	}
}

func demoNetworks() []Network {
	return []Network{
		{ID: "net111111111", ShortID: "net111111111", Name: "bridge", Driver: "bridge", Scope: "local"},
		{ID: "net222222222", ShortID: "net222222222", Name: "alcove_default", Driver: "bridge", Scope: "local"},
	}
}
