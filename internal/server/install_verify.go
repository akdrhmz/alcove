package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/akdrhmz/alcove/internal/docker"
)

// installVerification reports what was actually observed after an install.
// Unknown or unobservable apps stay "unverified"; running containers alone are
// not treated as proof that the application is ready.
type installVerification struct {
	State     string `json:"state"`
	Label     string `json:"label"`
	Detail    string `json:"detail,omitempty"`
	CheckedAt string `json:"checked_at"`
}

type installProbe struct {
	path       string
	marker     string
	needsSetup bool
}

var installProbes = map[string]installProbe{
	"it-tools":    {path: "/", marker: "it-tools"},
	"adguardhome": {path: "/install.html", marker: "adguard", needsSetup: true},
	"npm":         {path: "/", marker: "nginx proxy manager", needsSetup: true},
	"jellyfin":    {path: "/System/Info/Public", marker: "jellyfin", needsSetup: true},
	"immich":      {path: "/api/server/ping", marker: "pong", needsSetup: true},
}

func verification(state, detail string) installVerification {
	label := map[string]string{
		"ready":       "Hazır",
		"needs_setup": "İlk ayar gerekli",
		"problem":     "Sorun var",
		"unverified":  "Hazır olduğu doğrulanamadı",
	}[state]
	return installVerification{
		State:     state,
		Label:     label,
		Detail:    detail,
		CheckedAt: time.Now().UTC().Format(time.RFC3339),
	}
}

// verifyInstall checks the installed stack (containers + a fixed local HTTP
// probe for known apps). It runs a single short attempt so a slow first start
// is reported as unverified instead of blocking the install response.
func (s *Server) verifyInstall(ctx context.Context, name, appID string, fallbackPort int) installVerification {
	if s.cfg.DemoMode {
		return verification("unverified", "Demo modunda gerçek kurulum yok.")
	}
	if s.compose == nil {
		return verification("unverified", "Compose erişimi yok; hazırlık doğrulanamadı.")
	}
	stacks, err := s.compose.ListStacks(ctx)
	if err != nil {
		return verification("problem", "Proje durumu okunamadı: "+err.Error())
	}
	var st *docker.Stack
	for i := range stacks {
		if stacks[i].Name == name {
			st = &stacks[i]
			break
		}
	}
	if st == nil {
		return verification("problem", "Proje Docker Compose tarafından görülmedi.")
	}
	if st.Running == 0 || st.Running < st.Total {
		return verification("problem", "Konteynerlerin tamamı çalışmıyor ("+strconv.Itoa(st.Running)+"/"+strconv.Itoa(st.Total)+").")
	}
	if appID == "" && st.Install != nil {
		appID = st.Install.AppID
	}
	port := st.WebPort
	if port <= 0 && st.Install != nil {
		port = st.Install.WebPort
	}
	if port <= 0 {
		port = fallbackPort
	}
	if p, ok := installProbes[appID]; ok {
		if port <= 0 {
			return verification("unverified", "Yerel doğrulama için yayımlı web portu bulunamadı.")
		}
		return s.probeInstall(ctx, port, p)
	}
	if st.Install != nil && st.Install.Health == "healthy" {
		return verification("ready", "Konteyner sağlık denetimi healthy.")
	}
	return verification("unverified", "Konteynerler çalışıyor; uygulama yanıtı için tanımlı kontrol yok.")
}

var installProbeTransport = &http.Transport{
	Proxy:           nil, // Never route a loopback probe through environment proxies.
	IdleConnTimeout: 30 * time.Second,
}

func (s *Server) probeInstall(ctx context.Context, port int, p installProbe) installVerification {
	if port < 1 || port > 65535 {
		return verification("unverified", "Geçersiz yerel web portu.")
	}
	reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	url := "http://127.0.0.1:" + strconv.Itoa(port) + p.path
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, url, nil)
	if err != nil {
		return verification("unverified", "Yerel doğrulama isteği hazırlanamadı.")
	}
	client := &http.Client{
		Timeout:   3 * time.Second,
		Transport: installProbeTransport,
		CheckRedirect: func(next *http.Request, via []*http.Request) error {
			if len(via) >= 3 || next.URL.Hostname() != "127.0.0.1" || next.URL.Port() != strconv.Itoa(port) {
				return errors.New("yerel olmayan yönlendirme")
			}
			return nil
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return verification("unverified", "Yerel erişim henüz yanıt vermedi; uygulama başlıyor olabilir.")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode >= 500 {
		return verification("unverified", "Yerel erişim HTTP "+strconv.Itoa(resp.StatusCode)+" döndürdü; ilk açılış sürüyor olabilir.")
	}
	if resp.StatusCode != http.StatusOK {
		return verification("problem", "Yerel erişim beklenmeyen yanıt verdi (HTTP "+strconv.Itoa(resp.StatusCode)+").")
	}
	if !strings.Contains(strings.ToLower(string(body)), p.marker) {
		return verification("problem", "Beklenen uygulama yanıtı alınamadı.")
	}
	if p.needsSetup {
		return verification("needs_setup", "Yerel erişim yanıt verdi; ilk yönetici/hesap ayarı gerekli.")
	}
	return verification("ready", "Yerel erişim yanıtı doğrulandı.")
}
