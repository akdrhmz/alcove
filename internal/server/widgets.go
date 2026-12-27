package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/akdrhmz/alcove/internal/store"
)

const (
	widgetTimeout      = 5 * time.Second
	widgetMaxRespBytes = 256 << 10 // 256 KiB
	widgetCacheTTL     = 15 * time.Second
)

type WidgetData struct {
	ID         string              `json:"id"`
	Kind       string              `json:"kind"`
	OK         bool                `json:"ok"`
	StatusText string              `json:"status_text,omitempty"`
	Tone       string              `json:"tone,omitempty"` // ok | warn | err
	Condition  string              `json:"condition,omitempty"`
	Metrics    []WidgetMetric      `json:"metrics,omitempty"`
	Alerts     []string            `json:"alerts,omitempty"`
	Monitors   []WidgetMonitor     `json:"monitors,omitempty"`
	Forecast   []WidgetForecastDay `json:"forecast,omitempty"`
	Notes      string              `json:"notes,omitempty"`
	Error      string              `json:"error,omitempty"`
	FetchedAt  time.Time           `json:"fetched_at"`

	StatCards  []WidgetStat      `json:"stat_cards,omitempty"`
	Charts     []WidgetChart     `json:"charts,omitempty"`
	Boards     []WidgetBoard     `json:"boards,omitempty"`
	Nodes      []WidgetNode      `json:"nodes,omitempty"`
	Containers []WidgetContainer `json:"containers,omitempty"`
}

type WidgetMetric struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Tone  string `json:"tone,omitempty"`
}

type WidgetMonitor struct {
	Name      string  `json:"name"`
	Status    string  `json:"status"` // up | down | pending
	Ping      string  `json:"ping,omitempty"`
	Uptime    string  `json:"uptime,omitempty"`
	PingMs    float64 `json:"ping_ms,omitempty"`
	UptimePct float64 `json:"uptime_pct,omitempty"`
	History   []int   `json:"history,omitempty"`
	LastCheck string  `json:"last_check,omitempty"`
	Message   string  `json:"message,omitempty"`
}

type WidgetStat struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Sub   string `json:"sub,omitempty"`
	Tone  string `json:"tone,omitempty"`
}

type WidgetChartSeries struct {
	Name   string    `json:"name"`
	Tone   string    `json:"tone,omitempty"`
	Values []float64 `json:"values"`
}

type WidgetChart struct {
	Title  string              `json:"title"`
	Sub    string              `json:"sub,omitempty"`
	Style  string              `json:"style"` // bars | lines
	Unit   string              `json:"unit,omitempty"`
	Series []WidgetChartSeries `json:"series"`
}

type WidgetBoardItem struct {
	Label string  `json:"label"`
	Value string  `json:"value,omitempty"`
	Pct   float64 `json:"pct,omitempty"`
	Sub   string  `json:"sub,omitempty"`
	Tone  string  `json:"tone,omitempty"`
}

type WidgetBoard struct {
	Title string            `json:"title"`
	Sub   string            `json:"sub,omitempty"`
	Tone  string            `json:"tone,omitempty"`
	Items []WidgetBoardItem `json:"items"`
}

type WidgetNode struct {
	Name   string         `json:"name"`
	Sub    string         `json:"sub,omitempty"`
	Status string         `json:"status,omitempty"`
	Tone   string         `json:"tone,omitempty"`
	CPU    float64        `json:"cpu"`
	Mem    float64        `json:"mem"`
	Disk   float64        `json:"disk"`
	Facts  []WidgetMetric `json:"facts,omitempty"`
}

type WidgetContainer struct {
	Name   string `json:"name"`
	Status string `json:"status,omitempty"`
	Tone   string `json:"tone,omitempty"`
	Memory string `json:"memory,omitempty"`
	CPU    string `json:"cpu,omitempty"`
	Sub    string `json:"sub,omitempty"`
}

type WidgetForecastDay struct {
	Date   string   `json:"date"`
	Code   int      `json:"code"`
	Desc   string   `json:"desc"`
	Max    *float64 `json:"max,omitempty"`
	Min    *float64 `json:"min,omitempty"`
	Precip *float64 `json:"precip,omitempty"`
}

type widgetCacheEntry struct {
	data      WidgetData
	expiresAt time.Time
}

type widgetCache struct {
	mu      sync.Mutex
	entries map[string]widgetCacheEntry
}

func newWidgetCache() *widgetCache {
	return &widgetCache{entries: make(map[string]widgetCacheEntry)}
}

func (c *widgetCache) get(id string) (WidgetData, bool) {
	if c == nil {
		return WidgetData{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[id]
	if !ok || time.Now().After(e.expiresAt) {
		if ok {
			delete(c.entries, id)
		}
		return WidgetData{}, false
	}
	return e.data, true
}

func (c *widgetCache) setTTL(id string, d WidgetData, ttl time.Duration) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[id] = widgetCacheEntry{
		data:      d,
		expiresAt: time.Now().Add(ttl),
	}
}

func (c *widgetCache) delete(id string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, id)
}

func (s *Server) handleListWidgets(w http.ResponseWriter, _ *http.Request, sess store.Session) {
	isAdmin := s.store.IsAdminUsername(sess.Username)
	writeJSON(w, http.StatusOK, map[string]any{"items": s.store.ListWidgetsFor(sess.Username, isAdmin)})
}

func (s *Server) handleUpsertWidget(w http.ResponseWriter, r *http.Request, sess store.Session) {
	var body struct {
		store.CustomWidget
		ClearSecret bool `json:"clear_secret"`
	}
	if err := decodeJSON(w, r, &body, 32<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	isAdmin := s.store.IsAdminUsername(sess.Username)
	id := strings.ToLower(strings.TrimSpace(body.ID))
	var existing store.CustomWidget
	hasExisting := false
	if id != "" {
		existing, hasExisting = s.store.GetWidgetRaw(id)
	}
	kind := strings.ToLower(strings.TrimSpace(body.Kind))
	if !isAdmin {
		if hasExisting && !strings.EqualFold(existing.Owner, sess.Username) {
			writeErr(w, http.StatusForbidden, "bu widget'ı düzenleme iznin yok")
			return
		}
		if !store.IsPersonalWidgetKind(kind) {
			writeErr(w, http.StatusForbidden, "bu widget türünü yalnız yönetici ekleyebilir")
			return
		}
		// Kişisel widget'lar her zaman sahibine aittir ve paylaşılmaz.
		body.Owner = sess.Username
		body.SharedWith = nil
	} else if hasExisting {
		// Sahiplik yönetici düzenlemesiyle değişmez; paylaşım listesi yalnız
		// gönderildiyse güncellenir (nil = dokunma, [] = temizle).
		body.Owner = existing.Owner
		if body.SharedWith == nil {
			body.SharedWith = existing.SharedWith
		}
	} else {
		body.Owner = ""
	}
	if isAdmin && !store.IsPersonalWidgetKind(kind) {
		for _, u := range body.SharedWith {
			name := strings.ToLower(strings.TrimSpace(u))
			if name == "" {
				continue
			}
			if !s.store.HasFamilyUser(name) {
				writeErr(w, http.StatusBadRequest, "paylaşılacak kullanıcı bulunamadı: "+name)
				return
			}
		}
	}
	keepSecret := !body.ClearSecret
	if body.ClearSecret {
		body.Secret = ""
	}
	saved, err := s.store.UpsertWidget(body.CustomWidget, keepSecret)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.widgetCache.delete(saved.ID)
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteWidget(w http.ResponseWriter, r *http.Request, sess store.Session) {
	id := strings.ToLower(strings.TrimSpace(r.PathValue("id")))
	existing, ok := s.store.GetWidgetRaw(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "widget bulunamadı")
		return
	}
	if !s.store.IsAdminUsername(sess.Username) && !strings.EqualFold(existing.Owner, sess.Username) {
		writeErr(w, http.StatusForbidden, "bu widget'ı silme iznin yok")
		return
	}
	if err := s.store.DeleteWidget(id); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.widgetCache.delete(id)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleWidgetData(w http.ResponseWriter, r *http.Request, sess store.Session) {
	id := strings.ToLower(strings.TrimSpace(r.PathValue("id")))
	cfg, ok := s.store.GetWidgetRaw(id)
	if !ok || !store.WidgetVisible(cfg, sess.Username, s.store.IsAdminUsername(sess.Username)) {
		writeErr(w, http.StatusNotFound, "widget bulunamadı")
		return
	}
	if cfg.Kind == "notes" {
		writeJSON(w, http.StatusOK, WidgetData{
			ID:        cfg.ID,
			Kind:      cfg.Kind,
			OK:        true,
			Notes:     cfg.Notes,
			FetchedAt: time.Now().UTC(),
		})
		return
	}
	force := r.URL.Query().Get("refresh") == "1"
	if !force {
		if cached, hit := s.widgetCache.get(cfg.ID); hit {
			writeJSON(w, http.StatusOK, cached)
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), widgetTimeout)
	defer cancel()
	var data WidgetData
	if cfg.URL == "" && cfg.Container != "" {
		urls, err := s.widgetContainerURLs(ctx, cfg)
		if err != nil {
			writeJSON(w, http.StatusOK, WidgetData{
				ID: cfg.ID, Kind: cfg.Kind, OK: false, Tone: "err", StatusText: "Hata",
				Error: err.Error(), FetchedAt: time.Now().UTC(),
			})
			return
		}
		for _, u := range urls {
			cfg.URL = u
			data = fetchWidgetData(ctx, cfg)
			if data.OK {
				break
			}
		}
	} else {
		data = fetchWidgetData(ctx, cfg)
	}
	ttl := widgetCacheTTLFor(cfg.Kind)
	if !data.OK && ttl > widgetCacheTTL {
		ttl = widgetCacheTTL
	}
	s.widgetCache.setTTL(cfg.ID, data, ttl)
	writeJSON(w, http.StatusOK, data)
}

var widgetTransport = &http.Transport{
	DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		for _, ip := range ips {
			if ip.Unmap().IsLinkLocalUnicast() || ip.Unmap().IsLinkLocalMulticast() {
				return nil, errors.New("link-local widget adresi engellendi")
			}
		}
		dialer := net.Dialer{Timeout: widgetTimeout}
		var lastErr error
		for _, ip := range ips {
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		if lastErr == nil {
			lastErr = errors.New("widget adresi çözümlenemedi")
		}
		return nil, lastErr
	},
	IdleConnTimeout: 90 * time.Second,
}

func newWidgetHTTPClient(jar http.CookieJar) *http.Client {
	return &http.Client{
		Timeout:   widgetTimeout,
		Jar:       jar,
		Transport: widgetTransport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("çok fazla widget yönlendirmesi")
			}
			for _, previous := range via {
				if !strings.EqualFold(req.URL.Host, previous.URL.Host) || req.URL.Scheme != previous.URL.Scheme {
					if jar != nil || (req.Method != http.MethodGet && req.Method != http.MethodHead) {
						return errors.New("widget kimlik bilgileri başka bir adrese yönlendirilemez")
					}
					req.Header = make(http.Header)
					req.Header.Set("Accept", "application/json")
					break
				}
			}
			return nil
		},
	}
}

func redactSecret(msg, secret string) string {
	if secret != "" && len(secret) >= 3 && strings.Contains(msg, secret) {
		return strings.ReplaceAll(msg, secret, "[gizli]")
	}
	return msg
}

func widgetGetBytes(ctx context.Context, client *http.Client, targetURL string, headers map[string]string, basicUser, basicPass string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/json")
	for k, v := range headers {
		if k != "" && v != "" {
			req.Header.Set(k, v)
		}
	}
	if basicUser != "" || basicPass != "" {
		req.SetBasicAuth(basicUser, basicPass)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, widgetMaxRespBytes))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return body, resp.StatusCode, nil
}

func fetchWidgetData(ctx context.Context, w store.CustomWidget) WidgetData {
	now := time.Now().UTC()
	out := WidgetData{
		ID:        w.ID,
		Kind:      w.Kind,
		FetchedAt: now,
	}
	var err error
	switch w.Kind {
	case "uptime_kuma":
		err = resolveUptimeKuma(ctx, w, &out)
	case "beszel":
		err = resolveBeszel(ctx, w, &out)
	case "weather":
		err = resolveWeather(ctx, w, &out)
	case "adguard":
		err = resolveAdGuard(ctx, w, &out)
	case "jellyfin":
		err = resolveJellyfin(ctx, w, &out)
	case "qbittorrent":
		err = resolveQBittorrent(ctx, w, &out)
	case "custom_json":
		err = resolveCustomJSON(ctx, w, &out)
	case "notes":
		out.OK = true
		out.Notes = w.Notes
		return out
	default:
		err = errors.New("desteklenmeyen widget türü")
	}
	if err != nil {
		out.OK = false
		out.Tone = "err"
		out.StatusText = "Hata"
		out.Error = redactSecret(err.Error(), w.Secret)
	} else {
		out.OK = true
	}
	return out
}

func resolveUptimeKuma(ctx context.Context, w store.CustomWidget, out *WidgetData) error {
	client := newWidgetHTTPClient(nil)
	slug := w.Slug
	if slug == "" {
		slug = "default"
	}
	hbURL := fmt.Sprintf("%s/api/status-page/heartbeat/%s", w.URL, url.PathEscape(slug))
	raw, code, err := widgetGetBytes(ctx, client, hbURL, nil, "", "")
	if err != nil {
		return fmt.Errorf("bağlantı hatası: %w", err)
	}
	if code == http.StatusNotFound {
		return fmt.Errorf("status sayfası yok: Uptime Kuma'da '%s' bulunamadı; Status Pages bölümünden oluşturun", slug)
	}
	if code == http.StatusUnauthorized || code == http.StatusForbidden {
		return fmt.Errorf("erişim reddedildi: Uptime Kuma (HTTP %d)", code)
	}
	if code < 200 || code >= 300 {
		return fmt.Errorf("istek başarısız: Uptime Kuma HTTP %d döndü", code)
	}
	var hb struct {
		HeartbeatList map[string][]struct {
			Status int      `json:"status"`
			Ping   *float64 `json:"ping"`
			Time   string   `json:"time"`
			Msg    string   `json:"msg"`
		} `json:"heartbeatList"`
		UptimeList map[string]float64 `json:"uptimeList"`
	}
	if err := json.Unmarshal(raw, &hb); err != nil {
		return errors.New("heartbeat JSON ayrıştırılamadı — adres Authelia/ters proxy arkasında olabilir; konteyner iç adresini kullanın veya doğrudan Uptime Kuma adresini girin")
	}

	// Best-effort monitor name lookup
	names := map[string]string{}
	pageURL := fmt.Sprintf("%s/api/status-page/%s", w.URL, url.PathEscape(slug))
	if pageRaw, pageCode, pageErr := widgetGetBytes(ctx, client, pageURL, nil, "", ""); pageErr == nil && pageCode >= 200 && pageCode < 300 {
		var page struct {
			PublicGroupList []struct {
				MonitorList []struct {
					ID   json.RawMessage `json:"id"`
					Name string          `json:"name"`
				} `json:"monitorList"`
			} `json:"publicGroupList"`
		}
		if json.Unmarshal(pageRaw, &page) == nil {
			for _, grp := range page.PublicGroupList {
				for _, m := range grp.MonitorList {
					mid := strings.Trim(string(m.ID), `" `)
					if mid != "" && strings.TrimSpace(m.Name) != "" {
						names[mid] = strings.TrimSpace(m.Name)
					}
				}
			}
		}
	}

	var upCount, downCount, pendingCount int
	var pingSum float64
	var pingCount int
	var uptimeSum float64
	var uptimeCount int
	var slowestName string
	var slowestPing float64
	var alerts []string
	var monitors []WidgetMonitor

	keys := make([]string, 0, len(hb.HeartbeatList))
	for k := range hb.HeartbeatList {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, id := range keys {
		list := hb.HeartbeatList[id]
		if len(list) == 0 {
			continue
		}
		last := list[len(list)-1]
		label := names[id]
		if label == "" {
			label = "Monitör #" + id
		}
		status := "pending"
		switch last.Status {
		case 1:
			status = "up"
			upCount++
		case 0:
			status = "down"
			downCount++
			alerts = append(alerts, label)
		case 2:
			status = "pending"
			pendingCount++
		}
		m := WidgetMonitor{Name: label, Status: status}
		if last.Ping != nil && *last.Ping >= 0 {
			pingSum += *last.Ping
			pingCount++
			m.PingMs = *last.Ping
			m.Ping = fmt.Sprintf("%.0f ms", *last.Ping)
			if *last.Ping > slowestPing {
				slowestPing = *last.Ping
				slowestName = label
			}
		}
		if p, ok := hb.UptimeList[id+"_24"]; ok {
			m.UptimePct = p * 100
			m.Uptime = fmt.Sprintf("%.1f%%", m.UptimePct)
			uptimeSum += m.UptimePct
			uptimeCount++
		}
		hist := list
		if len(hist) > 40 {
			hist = hist[len(hist)-40:]
		}
		m.History = make([]int, 0, len(hist))
		for _, h := range hist {
			code := 2
			if h.Status == 1 {
				code = 1
			} else if h.Status == 0 {
				code = 0
			}
			m.History = append(m.History, code)
		}
		if t := strings.TrimSpace(last.Time); t != "" {
			if i := strings.IndexByte(t, ' '); i >= 0 && len(t) >= i+6 {
				m.LastCheck = t[i+1 : i+6]
			} else if len(t) >= 5 {
				m.LastCheck = t[len(t)-5:]
			}
		}
		if msg := strings.TrimSpace(last.Msg); msg != "" {
			r := []rune(msg)
			if len(r) > 160 {
				msg = string(r[:160]) + "…"
			}
			m.Message = msg
		}
		monitors = append(monitors, m)
	}
	out.Monitors = monitors

	total := upCount + downCount + pendingCount
	avgPingStr := "—"
	if pingCount > 0 {
		avgPingStr = fmt.Sprintf("%.0f ms", pingSum/float64(pingCount))
	}
	avgUptimeStr := "—"
	if uptimeCount > 0 {
		avgUptimeStr = fmt.Sprintf("%.1f%%", uptimeSum/float64(uptimeCount))
	}
	slowestSub := "Ölçüm yok"
	if slowestName != "" {
		slowestSub = fmt.Sprintf("En yavaş: %s · %.0f ms", slowestName, slowestPing)
	}
	onlineTone := "ok"
	switch {
	case downCount > 0:
		onlineTone = "err"
		out.Tone = "err"
		out.StatusText = fmt.Sprintf("%d kesinti", downCount)
		out.Alerts = alerts
	case pendingCount > 0:
		onlineTone = "warn"
		out.Tone = "warn"
		out.StatusText = fmt.Sprintf("%d bekliyor", pendingCount)
	case total > 0:
		out.Tone = "ok"
		out.StatusText = "Tümü çevrimiçi"
	default:
		out.Tone = "warn"
		out.StatusText = "Monitör yok"
	}

	out.Metrics = []WidgetMetric{
		{Label: "Çevrimiçi", Value: fmt.Sprintf("%d/%d", upCount, total), Tone: onlineTone},
		{Label: "Ortalama Ping", Value: avgPingStr},
	}
	if downCount > 0 {
		out.Metrics = append(out.Metrics, WidgetMetric{Label: "Kesinti", Value: strconv.Itoa(downCount), Tone: "err"})
	} else if pendingCount > 0 {
		out.Metrics = append(out.Metrics, WidgetMetric{Label: "Bekleyen", Value: strconv.Itoa(pendingCount), Tone: "warn"})
	}
	downTone := "ok"
	downSub := "Aktif sorun yok"
	if downCount > 0 {
		downTone = "err"
		downSub = fmt.Sprintf("%d monitör çevrimdışı", downCount)
	} else if pendingCount > 0 {
		downTone = "warn"
		downSub = fmt.Sprintf("%d monitör bekliyor", pendingCount)
	}
	uptimeTone := "ok"
	if uptimeCount > 0 && uptimeSum/float64(uptimeCount) < 99 {
		uptimeTone = "warn"
	}
	out.StatCards = []WidgetStat{
		{Label: "Çevrimiçi", Value: fmt.Sprintf("%d/%d", upCount, total), Sub: downSub, Tone: onlineTone},
		{Label: "Ortalama Ping", Value: avgPingStr, Sub: slowestSub},
		{Label: "Ortalama Erişim", Value: avgUptimeStr, Sub: "Son 24 saat", Tone: uptimeTone},
		{Label: "Kesinti", Value: strconv.Itoa(downCount), Sub: downSub, Tone: downTone},
	}
	return nil
}

type adgPair struct {
	Name  string
	Value float64
}

func adgTopPairs(items []map[string]float64, limit int) []adgPair {
	seen := map[string]float64{}
	for _, m := range items {
		for k, v := range m {
			k = strings.TrimSpace(k)
			if k != "" {
				seen[k] += v
			}
		}
	}
	pairs := make([]adgPair, 0, len(seen))
	for k, v := range seen {
		pairs = append(pairs, adgPair{Name: k, Value: v})
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].Value == pairs[j].Value {
			return pairs[i].Name < pairs[j].Name
		}
		return pairs[i].Value > pairs[j].Value
	})
	if limit > 0 && len(pairs) > limit {
		pairs = pairs[:limit]
	}
	return pairs
}

func adgBoard(title, sub, tone string, pairs []adgPair) WidgetBoard {
	maxV := 0.0
	if len(pairs) > 0 {
		maxV = pairs[0].Value
	}
	items := make([]WidgetBoardItem, 0, len(pairs))
	for _, p := range pairs {
		pct := 0.0
		if maxV > 0 {
			pct = p.Value * 100 / maxV
		}
		items = append(items, WidgetBoardItem{
			Label: p.Name,
			Value: formatCompactInt(int64(p.Value + 0.5)),
			Pct:   pct,
		})
	}
	return WidgetBoard{Title: title, Sub: sub, Tone: tone, Items: items}
}

func resolveAdGuard(ctx context.Context, w store.CustomWidget, out *WidgetData) error {
	client := newWidgetHTTPClient(nil)
	raw, code, err := widgetGetBytes(ctx, client, w.URL+"/control/stats", nil, w.Username, w.Secret)
	if err != nil {
		return fmt.Errorf("bağlantı hatası: %w", err)
	}
	if code == http.StatusUnauthorized || code == http.StatusForbidden {
		return errors.New("AdGuard kimlik doğrulaması reddedildi")
	}
	if code < 200 || code >= 300 {
		return fmt.Errorf("AdGuard HTTP %d döndü", code)
	}
	var stats struct {
		NumDNSQueries         int64                `json:"num_dns_queries"`
		NumBlockedFiltering   int64                `json:"num_blocked_filtering"`
		AvgProcessingTime     float64              `json:"avg_processing_time"`
		TopQueriedDomains     []map[string]float64 `json:"top_queried_domains"`
		TopBlockedDomains     []map[string]float64 `json:"top_blocked_domains"`
		TopClients            []map[string]float64 `json:"top_clients"`
		TopUpstreamsResponses []map[string]float64 `json:"top_upstreams_responses"`
		TopUpstreamsAvgTime   []map[string]float64 `json:"top_upstreams_avg_time"`
		DNSQueries            []float64            `json:"dns_queries"`
		BlockedFiltering      []float64            `json:"blocked_filtering"`
	}
	if err := json.Unmarshal(raw, &stats); err != nil {
		return errors.New("AdGuard JSON ayrıştırılamadı")
	}
	var pct float64
	if stats.NumDNSQueries > 0 {
		pct = float64(stats.NumBlockedFiltering) * 100 / float64(stats.NumDNSQueries)
	}
	avgMs := stats.AvgProcessingTime * 1000
	out.Tone = "ok"
	out.StatusText = "Aktif"
	out.Metrics = []WidgetMetric{
		{Label: "Toplam Sorgu", Value: formatCompactInt(stats.NumDNSQueries)},
		{Label: "Engellenen", Value: fmt.Sprintf("%s (%.1f%%)", formatCompactInt(stats.NumBlockedFiltering), pct), Tone: "ok"},
		{Label: "Ort. Süre", Value: fmt.Sprintf("%.1f ms", avgMs)},
	}

	// Best-effort: koruma durumu, sürüm ve filtre özeti.
	statusOK := false
	var st struct {
		Version           string `json:"version"`
		Running           bool   `json:"running"`
		ProtectionEnabled bool   `json:"protection_enabled"`
	}
	if sRaw, sCode, sErr := widgetGetBytes(ctx, client, w.URL+"/control/status", nil, w.Username, w.Secret); sErr == nil && sCode >= 200 && sCode < 300 {
		if json.Unmarshal(sRaw, &st) == nil {
			statusOK = true
		}
	}
	filterOK := false
	filterCount := 0
	var filterRules int64
	var fs struct {
		Filters []struct {
			Enabled    bool  `json:"enabled"`
			RulesCount int64 `json:"rules_count"`
		} `json:"filters"`
	}
	if fRaw, fCode, fErr := widgetGetBytes(ctx, client, w.URL+"/control/filtering/status", nil, w.Username, w.Secret); fErr == nil && fCode >= 200 && fCode < 300 {
		if json.Unmarshal(fRaw, &fs) == nil {
			filterOK = true
			for _, f := range fs.Filters {
				if f.Enabled {
					filterCount++
					filterRules += f.RulesCount
				}
			}
		}
	}
	protValue, protTone := "Açık", "ok"
	if statusOK {
		switch {
		case !st.Running:
			out.Tone = "err"
			out.StatusText = "Durduruldu"
			protValue, protTone = "Durduruldu", "err"
		case !st.ProtectionEnabled:
			out.Tone = "warn"
			out.StatusText = "Koruma kapalı"
			protValue, protTone = "Kapalı", "warn"
		}
	}
	var protParts []string
	if statusOK && strings.TrimSpace(st.Version) != "" {
		protParts = append(protParts, strings.TrimSpace(st.Version))
	}
	if filterOK {
		protParts = append(protParts, fmt.Sprintf("%d filtre · %s kural", filterCount, formatCompactInt(filterRules)))
	}
	protSub := strings.Join(protParts, " · ")
	if protSub == "" {
		protSub = "AdGuard Home"
	}

	var total24, blocked24 float64
	for _, v := range stats.DNSQueries {
		total24 += v
	}
	for _, v := range stats.BlockedFiltering {
		blocked24 += v
	}
	totalSub := "Tüm zamanlar"
	if total24 > 0 {
		totalSub = "Son 24 saat: " + formatCompactInt(int64(total24+0.5))
	}
	out.StatCards = []WidgetStat{
		{Label: "Toplam Sorgu", Value: formatCompactInt(stats.NumDNSQueries), Sub: totalSub},
		{Label: "Engellenen", Value: formatCompactInt(stats.NumBlockedFiltering), Sub: fmt.Sprintf("%.1f%% engelleme oranı", pct)},
		{Label: "Ortalama Süre", Value: fmt.Sprintf("%.1f ms", avgMs), Sub: "DNS işlem süresi"},
		{Label: "Koruma", Value: protValue, Sub: protSub, Tone: protTone},
	}

	if len(stats.DNSQueries) > 0 || len(stats.BlockedFiltering) > 0 {
		n := len(stats.DNSQueries)
		if len(stats.BlockedFiltering) > n {
			n = len(stats.BlockedFiltering)
		}
		q := make([]float64, n)
		b := make([]float64, n)
		copy(q, stats.DNSQueries)
		copy(b, stats.BlockedFiltering)
		out.Charts = append(out.Charts, WidgetChart{
			Title: "Sorgu yoğunluğu",
			Sub:   "Son 24 saat · saatlik",
			Style: "bars",
			Series: []WidgetChartSeries{
				{Name: "Sorgular", Tone: "accent", Values: q},
				{Name: "Engellenen", Tone: "err", Values: b},
			},
		})
	}

	if pairs := adgTopPairs(stats.TopQueriedDomains, 5); len(pairs) > 0 {
		out.Boards = append(out.Boards, adgBoard("En Çok Sorgulananlar", "Son 24 saat", "accent", pairs))
	}
	if pairs := adgTopPairs(stats.TopBlockedDomains, 5); len(pairs) > 0 {
		out.Boards = append(out.Boards, adgBoard("Engellenen Alan Adları", "Son 24 saat", "err", pairs))
	}
	if pairs := adgTopPairs(stats.TopClients, 5); len(pairs) > 0 {
		out.Boards = append(out.Boards, adgBoard("İstemciler", "Son 24 saat", "accent", pairs))
	}
	if pairs := adgTopPairs(stats.TopUpstreamsResponses, 5); len(pairs) > 0 {
		avg := map[string]float64{}
		for _, m := range stats.TopUpstreamsAvgTime {
			for k, v := range m {
				avg[strings.TrimSpace(k)] = v
			}
		}
		maxV := pairs[0].Value
		items := make([]WidgetBoardItem, 0, len(pairs))
		for _, p := range pairs {
			pctBar := 0.0
			if maxV > 0 {
				pctBar = p.Value * 100 / maxV
			}
			sub := ""
			if v, ok := avg[p.Name]; ok {
				sub = fmt.Sprintf("ort. %.1f ms", v*1000)
			}
			items = append(items, WidgetBoardItem{
				Label: p.Name,
				Value: formatCompactInt(int64(p.Value+0.5)) + " yanıt",
				Pct:   pctBar,
				Sub:   sub,
			})
		}
		out.Boards = append(out.Boards, WidgetBoard{Title: "Yukarı Akış Sunucuları", Sub: "Yanıt sayısı", Tone: "ok", Items: items})
	}
	return nil
}

func resolveJellyfin(ctx context.Context, w store.CustomWidget, out *WidgetData) error {
	client := newWidgetHTTPClient(nil)
	headers := map[string]string{}
	if w.Secret != "" {
		headers["X-Emby-Token"] = w.Secret
	}
	sessRaw, sessCode, sessErr := widgetGetBytes(ctx, client, w.URL+"/Sessions", headers, "", "")
	if sessErr != nil {
		return fmt.Errorf("bağlantı hatası: %w", sessErr)
	}
	if sessCode == http.StatusUnauthorized || sessCode == http.StatusForbidden {
		return errors.New("geçersiz API anahtarı (Jellyfin)")
	}
	if sessCode < 200 || sessCode >= 300 {
		return fmt.Errorf("oturum isteği HTTP %d döndü (Jellyfin /Sessions)", sessCode)
	}
	var sessions []struct {
		NowPlayingItem map[string]any `json:"NowPlayingItem"`
	}
	if err := json.Unmarshal(sessRaw, &sessions); err != nil {
		return errors.New("oturum JSON'u ayrıştırılamadı (Jellyfin)")
	}
	activeStreams := 0
	for _, s := range sessions {
		if len(s.NowPlayingItem) > 0 {
			activeStreams++
		}
	}

	var movieCount, seriesCount int
	if cntRaw, cntCode, cntErr := widgetGetBytes(ctx, client, w.URL+"/Items/Counts", headers, "", ""); cntErr == nil && cntCode >= 200 && cntCode < 300 {
		var counts struct {
			MovieCount  int `json:"MovieCount"`
			SeriesCount int `json:"SeriesCount"`
		}
		if json.Unmarshal(cntRaw, &counts) == nil {
			movieCount = counts.MovieCount
			seriesCount = counts.SeriesCount
		}
	}

	streamTone := ""
	if activeStreams > 0 {
		streamTone = "ok"
	}
	out.Tone = "ok"
	if activeStreams > 0 {
		out.StatusText = fmt.Sprintf("%d aktif akış", activeStreams)
	} else {
		out.StatusText = "Hazır"
	}
	out.Metrics = []WidgetMetric{
		{Label: "Aktif Akış", Value: strconv.Itoa(activeStreams), Tone: streamTone},
		{Label: "Film", Value: formatCompactInt(int64(movieCount))},
		{Label: "Dizi", Value: formatCompactInt(int64(seriesCount))},
	}
	return nil
}

func resolveQBittorrent(ctx context.Context, w store.CustomWidget, out *WidgetData) error {
	jar, _ := cookiejar.New(nil)
	client := newWidgetHTTPClient(jar)
	if w.Username != "" || w.Secret != "" {
		form := url.Values{
			"username": {w.Username},
			"password": {w.Secret},
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.URL+"/api/v2/auth/login", strings.NewReader(form.Encode()))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Referer", w.URL)
		resp, err := client.Do(req)
		if err != nil {
			return fmt.Errorf("giriş bağlantı hatası: %w", err)
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 || strings.EqualFold(strings.TrimSpace(string(body)), "Fails.") {
			return errors.New("qBittorrent girişi başarısız")
		}
	}

	raw, code, err := widgetGetBytes(ctx, client, w.URL+"/api/v2/transfer/info", nil, "", "")
	if err != nil {
		return fmt.Errorf("bağlantı hatası: %w", err)
	}
	if code == http.StatusForbidden || code == http.StatusUnauthorized {
		return errors.New("qBittorrent kimlik doğrulaması gerekli")
	}
	if code < 200 || code >= 300 {
		return fmt.Errorf("qBittorrent HTTP %d döndü", code)
	}
	var info struct {
		DLInfoSpeed      int64  `json:"dl_info_speed"`
		UPInfoSpeed      int64  `json:"up_info_speed"`
		ConnectionStatus string `json:"connection_status"`
	}
	if err := json.Unmarshal(raw, &info); err != nil {
		return errors.New("qBittorrent JSON ayrıştırılamadı")
	}
	statusLabel := strings.TrimSpace(info.ConnectionStatus)
	if statusLabel == "" {
		statusLabel = "bilinmiyor"
	}
	statusTone := "ok"
	switch strings.ToLower(statusLabel) {
	case "connected":
		statusTone = "ok"
		out.Tone = "ok"
		out.StatusText = "Bağlı"
	case "firewalled":
		statusTone = "warn"
		out.Tone = "warn"
		out.StatusText = "Güvenlik duvarı"
	case "disconnected":
		statusTone = "err"
		out.Tone = "err"
		out.StatusText = "Bağlantı yok"
	default:
		out.Tone = "ok"
		out.StatusText = statusLabel
	}
	out.Metrics = []WidgetMetric{
		{Label: "İndirme", Value: formatByteRate(info.DLInfoSpeed)},
		{Label: "Yükleme", Value: formatByteRate(info.UPInfoSpeed)},
		{Label: "Durum", Value: statusLabel, Tone: statusTone},
	}
	return nil
}

func resolveCustomJSON(ctx context.Context, w store.CustomWidget, out *WidgetData) error {
	client := newWidgetHTTPClient(nil)
	headers := map[string]string{}
	if w.HeaderName != "" && w.Secret != "" {
		headers[w.HeaderName] = w.Secret
	}
	raw, code, err := widgetGetBytes(ctx, client, w.URL, headers, "", "")
	if err != nil {
		return fmt.Errorf("bağlantı hatası: %w", err)
	}
	if code < 200 || code >= 300 {
		return fmt.Errorf("API HTTP %d döndü", code)
	}
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return errors.New("geçersiz JSON yanıtı")
	}
	fields := parseWidgetFields(w.Fields)
	if len(fields) == 0 {
		out.Tone = "ok"
		out.StatusText = "JSON OK"
		out.Metrics = []WidgetMetric{{Label: "Durum", Value: fmt.Sprintf("HTTP %d", code), Tone: "ok"}}
		return nil
	}
	metrics := make([]WidgetMetric, 0, len(fields))
	matched := 0
	for _, f := range fields {
		if val, ok := extractJSONPath(doc, f.path); ok {
			metrics = append(metrics, WidgetMetric{Label: f.label, Value: val})
			matched++
		} else {
			metrics = append(metrics, WidgetMetric{Label: f.label, Value: "—", Tone: "warn"})
		}
	}
	out.Metrics = metrics
	if matched == 0 {
		out.Tone = "warn"
		out.StatusText = "Alan bulunamadı"
	} else {
		out.Tone = "ok"
		out.StatusText = "Canlı"
	}
	return nil
}

type widgetFieldSpec struct {
	label string
	path  string
}

func parseWidgetFields(raw string) []widgetFieldSpec {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n'
	})
	out := make([]widgetFieldSpec, 0, min(len(parts), 4))
	for _, part := range parts {
		item := strings.TrimSpace(part)
		if item == "" {
			continue
		}
		label, path := item, item
		if idx := strings.IndexByte(item, '='); idx >= 0 {
			label = strings.TrimSpace(item[:idx])
			path = strings.TrimSpace(item[idx+1:])
		}
		if path == "" {
			continue
		}
		if label == "" {
			label = path
		}
		out = append(out, widgetFieldSpec{label: label, path: path})
		if len(out) >= 4 {
			break
		}
	}
	return out
}

func extractJSONPath(doc any, path string) (string, bool) {
	p := strings.TrimSpace(path)
	p = strings.TrimPrefix(p, "$.")
	p = strings.TrimPrefix(p, "$")
	p = strings.TrimPrefix(p, ".")
	if p == "" {
		return "", false
	}
	cur := doc
	for _, seg := range strings.Split(p, ".") {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			return "", false
		}
		switch node := cur.(type) {
		case map[string]any:
			val, ok := node[seg]
			if !ok {
				return "", false
			}
			cur = val
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(node) {
				return "", false
			}
			cur = node[idx]
		default:
			return "", false
		}
	}
	switch v := cur.(type) {
	case nil:
		return "", false
	case string:
		return v, true
	case bool:
		return strconv.FormatBool(v), true
	case float64:
		if v == float64(int64(v)) && v >= -1e15 && v <= 1e15 {
			return strconv.FormatInt(int64(v), 10), true
		}
		return strconv.FormatFloat(v, 'f', -1, 64), true
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return "", false
		}
		return string(b), true
	}
}

func formatCompactInt(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	if len(s) <= 3 {
		if neg {
			return "-" + s
		}
		return s
	}
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	rem := len(s) % 3
	if rem > 0 {
		b.WriteString(s[:rem])
		if len(s) > rem {
			b.WriteByte('.')
		}
	}
	for i := rem; i < len(s); i += 3 {
		b.WriteString(s[i : i+3])
		if i+3 < len(s) {
			b.WriteByte('.')
		}
	}
	return b.String()
}

func formatByteRate(bps int64) string {
	if bps < 0 {
		bps = 0
	}
	const unit = 1024.0
	f := float64(bps)
	switch {
	case f >= unit*unit*unit:
		return fmt.Sprintf("%.2f GB/s", f/(unit*unit*unit))
	case f >= unit*unit:
		return fmt.Sprintf("%.1f MB/s", f/(unit*unit))
	case f >= unit:
		return fmt.Sprintf("%.1f KB/s", f/unit)
	default:
		return fmt.Sprintf("%d B/s", bps)
	}
}

var widgetContainerPorts = map[string]int{
	"uptime_kuma": 3001,
	"beszel":      8090,
	"adguard":     3000,
	"jellyfin":    8096,
	"qbittorrent": 8080,
}

func widgetEnvPort(env []string, key string) int {
	prefix := key + "="
	for _, kv := range env {
		if strings.HasPrefix(kv, prefix) {
			if p, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(kv, prefix))); err == nil && p > 0 && p <= 65535 {
				return p
			}
		}
	}
	return 0
}

func hasPortInt(ports []int, target int) bool {
	for _, p := range ports {
		if p == target {
			return true
		}
	}
	return false
}

// widgetContainerURLs resolves a configured Docker container to candidate
// internal addresses (supporting bridge networks, network_mode: host,
// qBittorrent WEBUI_PORT / published ports, and AdGuard fallback port 80).
func (s *Server) widgetContainerURLs(ctx context.Context, w store.CustomWidget) ([]string, error) {
	if s.docker == nil {
		return nil, errors.New("docker bağlantısı yok")
	}
	defaultPort := widgetContainerPorts[w.Kind]
	if defaultPort == 0 {
		return nil, errors.New("bu widget türü için konteyner adresi desteklenmiyor")
	}
	detail, err := s.docker.Inspect(ctx, w.Container)
	if err != nil {
		return nil, fmt.Errorf("%s konteyneri bulunamadı", w.Container)
	}
	if detail.State != "" && detail.State != "running" {
		return nil, fmt.Errorf("%s konteyneri çalışmıyor", w.Container)
	}
	host := ""
	for _, n := range detail.Networks {
		if ip := strings.TrimSpace(n.IPAddress); ip != "" {
			host = ip
			break
		}
	}
	isHostNet := strings.EqualFold(strings.TrimSpace(detail.NetworkMode), "host")
	if host == "" && isHostNet {
		host = "127.0.0.1"
	}
	if host == "" {
		return nil, fmt.Errorf("%s konteynerinin ağ IP adresi bulunamadı", w.Container)
	}

	ports := []int{}
	addPort := func(p int) {
		if p <= 0 || p > 65535 || hasPortInt(ports, p) {
			return
		}
		ports = append(ports, p)
	}

	switch w.Kind {
	case "qbittorrent":
		if p := widgetEnvPort(detail.Env, "WEBUI_PORT"); p > 0 {
			addPort(p)
		}
		if cs, cerr := s.docker.Containers(ctx); cerr == nil {
			for _, c := range cs {
				if c.ID != detail.ID && !strings.EqualFold(strings.TrimPrefix(c.Name, "/"), strings.TrimPrefix(w.Container, "/")) {
					continue
				}
				for _, pb := range c.Ports {
					if pb.Type != "" && pb.Type != "tcp" {
						continue
					}
					if isHostNet && pb.PublicPort > 0 {
						addPort(pb.PublicPort)
					} else if pb.PrivatePort == 8090 || pb.PrivatePort == 8080 {
						addPort(pb.PrivatePort)
					} else if pb.PublicPort == 8090 || pb.PublicPort == 8080 {
						addPort(pb.PublicPort)
					}
				}
				break
			}
		}
		if hasPortInt(detail.ExposedPorts, 8090) {
			addPort(8090)
		}
		if hasPortInt(detail.ExposedPorts, 8080) {
			addPort(8080)
		}
		addPort(defaultPort)
	case "adguard":
		if hasPortInt(detail.ExposedPorts, 3000) || !hasPortInt(detail.ExposedPorts, 80) {
			addPort(3000)
		}
		addPort(80)
		addPort(3000)
	default:
		addPort(defaultPort)
	}

	out := make([]string, 0, len(ports))
	for _, p := range ports {
		out = append(out, "http://"+net.JoinHostPort(host, strconv.Itoa(p)))
	}
	return out, nil
}

func widgetCacheTTLFor(kind string) time.Duration {
	if kind == "weather" {
		return 10 * time.Minute
	}
	return widgetCacheTTL
}

func resolveBeszel(ctx context.Context, w store.CustomWidget, out *WidgetData) error {
	if strings.TrimSpace(w.Secret) == "" {
		return errors.New("geçerli bir API anahtarı gerekli (Beszel → Ayarlar → API Keys)")
	}
	base := strings.TrimRight(w.URL, "/")
	headers := map[string]string{"Authorization": "Bearer " + strings.TrimSpace(w.Secret)}
	client := newWidgetHTTPClient(nil)
	endpoint := base + "/api/collections/systems/records?perPage=100&sort=-updated"
	raw, code, err := widgetGetBytes(ctx, client, endpoint, headers, "", "")
	if err != nil {
		return fmt.Errorf("bağlantı hatası: %w", err)
	}
	if code == http.StatusUnauthorized || code == http.StatusForbidden {
		return fmt.Errorf("kimlik doğrulaması başarısız (Beszel, HTTP %d) — API anahtarını kontrol edin", code)
	}
	if code < 200 || code >= 300 {
		return fmt.Errorf("istek başarısız: Beszel HTTP %d döndü", code)
	}
	var payload struct {
		Items []struct {
			ID     string `json:"id"`
			Name   string `json:"name"`
			Host   string `json:"host"`
			Status string `json:"status"`
			Info   struct {
				Host    string    `json:"h"`
				CPU     float64   `json:"cpu"`
				MemPct  float64   `json:"mp"`
				DiskPct float64   `json:"dp"`
				Uptime  int64     `json:"u"`
				LoadAvg []float64 `json:"la"`
				Version string    `json:"v"`
			} `json:"info"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return errors.New("geçersiz JSON yanıtı (Beszel)")
	}
	total := len(payload.Items)
	up, down := 0, 0
	var sumCPU, sumMem, sumDisk float64
	var alerts []string
	var nodes []WidgetNode
	var loadSub = "Anlık kullanım"
	systemID := ""
	systemUp := false
	for _, it := range payload.Items {
		name := strings.TrimSpace(it.Name)
		if name == "" {
			name = strings.TrimSpace(it.Host)
		}
		if name == "" {
			name = "sistem"
		}
		tone := ""
		switch strings.ToLower(strings.TrimSpace(it.Status)) {
		case "up":
			up++
			sumCPU += it.Info.CPU
			sumMem += it.Info.MemPct
			sumDisk += it.Info.DiskPct
			tone = "ok"
		case "down":
			down++
			alerts = append(alerts, name)
			tone = "err"
		default:
			tone = "warn"
		}
		isUp := strings.EqualFold(it.Status, "up")
		if it.ID != "" && (systemID == "" || (isUp && !systemUp)) {
			systemID = it.ID
			if isUp {
				systemUp = true
			}
		}
		facts := make([]WidgetMetric, 0, 4)
		if len(it.Info.LoadAvg) >= 3 {
			load := fmt.Sprintf("%.2f / %.2f / %.2f", it.Info.LoadAvg[0], it.Info.LoadAvg[1], it.Info.LoadAvg[2])
			facts = append(facts, WidgetMetric{Label: "Yük (1/5/15 dk)", Value: load})
			if strings.EqualFold(it.Status, "up") && loadSub == "Anlık kullanım" {
				loadSub = "Yük: " + load
			}
		}
		if it.Info.Uptime > 0 {
			facts = append(facts, WidgetMetric{Label: "Çalışma süresi", Value: formatDurationCompact(it.Info.Uptime)})
		}
		if v := strings.TrimSpace(it.Info.Version); v != "" {
			if !strings.HasPrefix(v, "v") {
				v = "v" + v
			}
			facts = append(facts, WidgetMetric{Label: "Ajan", Value: v})
		}
		sub := strings.TrimSpace(it.Host)
		nodes = append(nodes, WidgetNode{
			Name: name, Sub: sub, Status: strings.ToLower(strings.TrimSpace(it.Status)), Tone: tone,
			CPU: it.Info.CPU, Mem: it.Info.MemPct, Disk: it.Info.DiskPct, Facts: facts,
		})
	}
	out.Alerts = alerts
	out.Nodes = nodes
	if total == 0 {
		out.StatusText = "Sistem yok"
		out.Metrics = []WidgetMetric{{Label: "Sistem", Value: "0"}}
		return nil
	}
	cpuAvg, memAvg, diskAvg := 0.0, 0.0, 0.0
	if up > 0 {
		cpuAvg = sumCPU / float64(up)
		memAvg = sumMem / float64(up)
		diskAvg = sumDisk / float64(up)
	}
	out.StatusText = fmt.Sprintf("%d/%d çevrimiçi", up, total)
	out.Tone = "ok"
	if down > 0 {
		out.Tone = "warn"
	}
	out.Metrics = []WidgetMetric{
		{Label: "Sistem", Value: fmt.Sprintf("%d/%d", up, total)},
		{Label: "CPU", Value: fmt.Sprintf("%.0f%%", cpuAvg), Tone: metricTone(cpuAvg)},
		{Label: "RAM", Value: fmt.Sprintf("%.0f%%", memAvg), Tone: metricTone(memAvg)},
		{Label: "Disk", Value: fmt.Sprintf("%.0f%%", diskAvg), Tone: metricTone(diskAvg)},
	}

	// Sistem geçmişi: son 2 saat, 1 dakikalık örnekler.
	memSub := "Sistem geneli"
	diskSub := "Sistem geneli"
	if systemID != "" {
		q := url.Values{}
		q.Set("perPage", "120")
		q.Set("sort", "-created")
		q.Set("filter", fmt.Sprintf("(system='%s')", systemID))
		if sRaw, sCode, sErr := widgetGetBytes(ctx, client, base+"/api/collections/system_stats/records?"+q.Encode(), headers, "", ""); sErr == nil && sCode >= 200 && sCode < 300 {
			var sp struct {
				Items []struct {
					Stats struct {
						CPU float64 `json:"cpu"`
						MP  float64 `json:"mp"`
						DP  float64 `json:"dp"`
						Mu  float64 `json:"mu"`
						Du  float64 `json:"du"`
					} `json:"stats"`
				} `json:"items"`
			}
			if json.Unmarshal(sRaw, &sp) == nil && len(sp.Items) > 0 {
				latest := sp.Items[0].Stats
				if latest.Mu > 0 {
					memSub = fmt.Sprintf("%.1f GB kullanılıyor", latest.Mu)
				}
				if latest.Du > 0 {
					diskSub = fmt.Sprintf("%.1f GB kullanılıyor", latest.Du)
				}
				if len(sp.Items) >= 2 {
					n := len(sp.Items)
					cpu := make([]float64, n)
					mem := make([]float64, n)
					disk := make([]float64, n)
					for i := 0; i < n; i++ {
						st := sp.Items[n-1-i].Stats
						cpu[i] = st.CPU
						mem[i] = st.MP
						disk[i] = st.DP
					}
					out.Charts = append(out.Charts, WidgetChart{
						Title: "Kaynak kullanımı",
						Sub:   "Son 2 saat · 1 dakikalık örnekler",
						Style: "lines",
						Unit:  "%",
						Series: []WidgetChartSeries{
							{Name: "CPU", Tone: "accent", Values: cpu},
							{Name: "RAM", Tone: "violet", Values: mem},
							{Name: "Disk", Tone: "ok", Values: disk},
						},
					})
				}
			}
		}
	}

	// Konteynerler: bellek kullanımına göre sıralı.
	if cRaw, cCode, cErr := widgetGetBytes(ctx, client, base+"/api/collections/containers/records?perPage=100", headers, "", ""); cErr == nil && cCode >= 200 && cCode < 300 {
		var cp struct {
			Items []struct {
				Name   string  `json:"name"`
				Status string  `json:"status"`
				CPU    float64 `json:"cpu"`
				Memory float64 `json:"memory"`
				Ports  string  `json:"ports"`
				Image  string  `json:"image"`
			} `json:"items"`
		}
		if json.Unmarshal(cRaw, &cp) == nil && len(cp.Items) > 0 {
			sort.SliceStable(cp.Items, func(i, j int) bool {
				return cp.Items[i].Memory > cp.Items[j].Memory
			})
			containers := make([]WidgetContainer, 0, len(cp.Items))
			for _, c := range cp.Items {
				status := strings.TrimSpace(c.Status)
				tone := ""
				ls := strings.ToLower(status)
				switch {
				case strings.Contains(ls, "up"):
					tone = "ok"
				case strings.Contains(ls, "restart") || strings.Contains(ls, "paus") || strings.Contains(ls, "created"):
					tone = "warn"
				case strings.Contains(ls, "exit") || strings.Contains(ls, "dead") || strings.Contains(ls, "down"):
					tone = "err"
				}
				sub := strings.TrimSpace(c.Ports)
				containers = append(containers, WidgetContainer{
					Name:   strings.TrimSpace(c.Name),
					Status: status,
					Tone:   tone,
					Memory: formatMB(c.Memory),
					CPU:    formatCPUPercent(c.CPU),
					Sub:    sub,
				})
			}
			out.Containers = containers
		}
	}

	systemTone := "ok"
	if down > 0 {
		systemTone = "warn"
	}
	if up == 0 {
		systemTone = "err"
	}
	out.StatCards = []WidgetStat{
		{Label: "Sistem", Value: fmt.Sprintf("%d/%d", up, total), Sub: "Çevrimiçi", Tone: systemTone},
		{Label: "CPU", Value: fmt.Sprintf("%.0f%%", cpuAvg), Sub: loadSub, Tone: metricTone(cpuAvg)},
		{Label: "RAM", Value: fmt.Sprintf("%.0f%%", memAvg), Sub: memSub, Tone: metricTone(memAvg)},
		{Label: "Disk", Value: fmt.Sprintf("%.0f%%", diskAvg), Sub: diskSub, Tone: metricTone(diskAvg)},
	}
	return nil
}

func formatDurationCompact(sec int64) string {
	if sec <= 0 {
		return "—"
	}
	d := sec / 86400
	h := (sec % 86400) / 3600
	m := (sec % 3600) / 60
	if d > 0 {
		return fmt.Sprintf("%dg %ds", d, h)
	}
	if h > 0 {
		return fmt.Sprintf("%ds %ddk", h, m)
	}
	return fmt.Sprintf("%ddk", m)
}

func formatMB(v float64) string {
	if v >= 1024 {
		return fmt.Sprintf("%.1f GB", v/1024)
	}
	if v >= 100 {
		return fmt.Sprintf("%.0f MB", v)
	}
	if v <= 0 {
		return "0 MB"
	}
	return fmt.Sprintf("%.1f MB", v)
}

func formatCPUPercent(v float64) string {
	if v >= 10 {
		return fmt.Sprintf("%.0f%%", v)
	}
	if v > 0 && v < 0.05 {
		return "<0.1%"
	}
	return fmt.Sprintf("%.1f%%", v)
}

func metricTone(pct float64) string {
	if pct >= 90 {
		return "err"
	}
	if pct >= 80 {
		return "warn"
	}
	return ""
}

var (
	weatherGeocodeEndpoint  = "https://geocoding-api.open-meteo.com/v1/search"
	weatherForecastEndpoint = "https://api.open-meteo.com/v1/forecast"
)

func weatherCodeText(code int) string {
	switch code {
	case 0:
		return "Açık"
	case 1:
		return "Az bulutlu"
	case 2:
		return "Parçalı bulutlu"
	case 3:
		return "Kapalı"
	case 45, 48:
		return "Sisli"
	case 51, 53, 55:
		return "Çisenti"
	case 56, 57:
		return "Dondurucu çisenti"
	case 61, 63, 65:
		return "Yağmurlu"
	case 66, 67:
		return "Dondurucu yağmur"
	case 71, 73, 75:
		return "Karlı"
	case 77:
		return "Kar taneleri"
	case 80, 81, 82:
		return "Sağanak yağış"
	case 85, 86:
		return "Kar sağanağı"
	case 95:
		return "Fırtına"
	case 96, 99:
		return "Dolu fırtınası"
	default:
		return "Hava durumu"
	}
}

func (s *Server) handleWeatherPlaces(w http.ResponseWriter, r *http.Request, _ store.Session) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len([]rune(q)) < 2 {
		writeJSON(w, http.StatusOK, map[string]any{"items": []any{}})
		return
	}
	if len([]rune(q)) > 80 {
		q = string([]rune(q)[:80])
	}
	ctx, cancel := context.WithTimeout(r.Context(), widgetTimeout)
	defer cancel()
	gq := url.Values{"name": {q}, "count": {"6"}, "language": {"tr"}, "format": {"json"}}
	raw, code, err := widgetGetBytes(ctx, newWidgetHTTPClient(nil), weatherGeocodeEndpoint+"?"+gq.Encode(), nil, "", "")
	if err != nil || code < 200 || code >= 300 {
		writeJSON(w, http.StatusOK, map[string]any{"items": []any{}})
		return
	}
	var geo struct {
		Results []struct {
			Name    string `json:"name"`
			Admin1  string `json:"admin1"`
			Country string `json:"country"`
		} `json:"results"`
	}
	if json.Unmarshal(raw, &geo) != nil {
		writeJSON(w, http.StatusOK, map[string]any{"items": []any{}})
		return
	}
	items := make([]map[string]string, 0, len(geo.Results))
	seen := map[string]bool{}
	for _, r := range geo.Results {
		name := strings.TrimSpace(r.Name)
		if name == "" {
			continue
		}
		admin := strings.TrimSpace(r.Admin1)
		label := name
		if admin != "" && !strings.EqualFold(admin, name) {
			label += ", " + admin
		}
		if seen[label] {
			continue
		}
		seen[label] = true
		items = append(items, map[string]string{
			"name": name, "admin1": admin, "country": strings.TrimSpace(r.Country), "label": label,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func resolveWeather(ctx context.Context, w store.CustomWidget, out *WidgetData) error {
	city := strings.TrimSpace(w.City)
	if city == "" {
		return errors.New("şehir gerekli")
	}
	client := newWidgetHTTPClient(nil)
	parts := strings.SplitN(city, ",", 2)
	geocodeName := strings.TrimSpace(parts[0])
	geocodeAdmin := ""
	if len(parts) > 1 {
		geocodeAdmin = strings.TrimSpace(parts[1])
	}
	if geocodeName == "" {
		geocodeName = city
	}
	gq := url.Values{"name": {geocodeName}, "count": {"10"}, "language": {"tr"}, "format": {"json"}}
	raw, code, err := widgetGetBytes(ctx, client, weatherGeocodeEndpoint+"?"+gq.Encode(), nil, "", "")
	if err != nil {
		return fmt.Errorf("konum servisi bağlantı hatası: %w", err)
	}
	if code < 200 || code >= 300 {
		return fmt.Errorf("konum servisi HTTP %d döndü", code)
	}
	var geo struct {
		Results []struct {
			Name      string  `json:"name"`
			Admin1    string  `json:"admin1"`
			Latitude  float64 `json:"latitude"`
			Longitude float64 `json:"longitude"`
		} `json:"results"`
	}
	if err := json.Unmarshal(raw, &geo); err != nil {
		return errors.New("konum yanıtı ayrıştırılamadı")
	}
	if len(geo.Results) == 0 {
		return fmt.Errorf("şehir bulunamadı: %s", city)
	}
	loc := geo.Results[0]
	if geocodeAdmin != "" {
		for _, r := range geo.Results {
			if strings.EqualFold(strings.TrimSpace(r.Admin1), geocodeAdmin) {
				loc = r
				break
			}
		}
	}
	fq := url.Values{
		"latitude":      {strconv.FormatFloat(loc.Latitude, 'f', 6, 64)},
		"longitude":     {strconv.FormatFloat(loc.Longitude, 'f', 6, 64)},
		"current":       {"temperature_2m,apparent_temperature,weather_code,wind_speed_10m"},
		"daily":         {"weather_code,temperature_2m_max,temperature_2m_min,precipitation_probability_max"},
		"forecast_days": {"10"},
		"timezone":      {"auto"},
	}
	raw, code, err = widgetGetBytes(ctx, client, weatherForecastEndpoint+"?"+fq.Encode(), nil, "", "")
	if err != nil {
		return fmt.Errorf("hava durumu bağlantı hatası: %w", err)
	}
	if code < 200 || code >= 300 {
		return fmt.Errorf("hava durumu servisi HTTP %d döndü", code)
	}
	var forecast struct {
		Current struct {
			Temperature *float64 `json:"temperature_2m"`
			Apparent    *float64 `json:"apparent_temperature"`
			WeatherCode int      `json:"weather_code"`
			WindSpeed   *float64 `json:"wind_speed_10m"`
		} `json:"current"`
		Daily struct {
			Time        []string   `json:"time"`
			WeatherCode []int      `json:"weather_code"`
			Max         []*float64 `json:"temperature_2m_max"`
			Min         []*float64 `json:"temperature_2m_min"`
			Precip      []*float64 `json:"precipitation_probability_max"`
		} `json:"daily"`
	}
	if err := json.Unmarshal(raw, &forecast); err != nil {
		return errors.New("hava durumu yanıtı ayrıştırılamadı")
	}
	if forecast.Current.Temperature == nil {
		return errors.New("hava durumu sıcaklığı yanıtta yok")
	}
	temp := *forecast.Current.Temperature
	desc := weatherCodeText(forecast.Current.WeatherCode)
	place := strings.TrimSpace(loc.Name)
	if a := strings.TrimSpace(loc.Admin1); a != "" && !strings.EqualFold(a, place) {
		place = place + ", " + a
	}
	if place == "" {
		place = city
	}
	out.StatusText = fmt.Sprintf("%s · %.0f°C", desc, temp)
	out.Condition = desc
	out.Tone = "ok"
	if forecast.Current.WeatherCode >= 51 {
		out.Tone = "warn"
	}
	metrics := []WidgetMetric{
		{Label: "Sıcaklık", Value: fmt.Sprintf("%.0f°C", temp)},
	}
	if forecast.Current.Apparent != nil {
		metrics = append(metrics, WidgetMetric{Label: "Hissedilen", Value: fmt.Sprintf("%.0f°C", *forecast.Current.Apparent)})
	}
	if forecast.Current.WindSpeed != nil {
		metrics = append(metrics, WidgetMetric{Label: "Rüzgar", Value: fmt.Sprintf("%.0f km/sa", *forecast.Current.WindSpeed)})
	}
	metrics = append(metrics, WidgetMetric{Label: "Konum", Value: place})
	out.Metrics = metrics
	for i, date := range forecast.Daily.Time {
		if i >= 10 || strings.TrimSpace(date) == "" {
			break
		}
		day := WidgetForecastDay{Date: date}
		if i < len(forecast.Daily.WeatherCode) {
			day.Code = forecast.Daily.WeatherCode[i]
			day.Desc = weatherCodeText(day.Code)
		}
		if i < len(forecast.Daily.Max) {
			day.Max = forecast.Daily.Max[i]
		}
		if i < len(forecast.Daily.Min) {
			day.Min = forecast.Daily.Min[i]
		}
		if i < len(forecast.Daily.Precip) {
			day.Precip = forecast.Daily.Precip[i]
		}
		out.Forecast = append(out.Forecast, day)
	}
	return nil
}
