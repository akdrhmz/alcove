package cloud

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	oauthSessionTimeout  = 3 * time.Minute
	oauthStartWait       = 20 * time.Second
	oauthCompleteWait    = 15 * time.Second
	oauthCallbackTimeout = 5 * time.Second
	oauthMaxOutputBytes  = 64 << 10
	oauthPasteStart      = "Paste the following into your remote machine --->"
	oauthPasteEnd        = "<---End paste"
)

var (
	oauthLocalURLRe  = regexp.MustCompile(`http://(?:127\.0\.0\.1|localhost):53682/[^\s"'<>]+`)
	oauthRemoteURLRe = regexp.MustCompile(`https://[^\s"'<>]+`)
)

// OAuthStartResult contains the active session ID and the external browser sign-in URL.
type OAuthStartResult struct {
	SessionID string `json:"session_id"`
	AuthURL   string `json:"auth_url"`
	Provider  string `json:"provider"`
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.buf.Len() >= oauthMaxOutputBytes {
		return len(p), nil
	}
	rem := oauthMaxOutputBytes - b.buf.Len()
	if len(p) > rem {
		p = p[:rem]
	}
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type oauthSession struct {
	id           string
	provider     string
	clientID     string
	clientSecret string
	cmd          *exec.Cmd
	cancel       context.CancelFunc
	output       *lockedBuffer
	done         chan struct{}
	waitErr      error

	mu     sync.Mutex
	closed bool
}

func (s *oauthSession) stop() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	cancel := s.cancel
	proc := s.cmd
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if proc != nil && proc.Process != nil {
		_ = proc.Process.Kill()
	}
}

func isOAuthProvider(provider string) bool {
	switch provider {
	case "drive", "onedrive", "dropbox", "pcloud", "yandex":
		return true
	default:
		return false
	}
}

func newOAuthSessionID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "oa-" + hex.EncodeToString(b[:])
}

func validateOAuthRedirectURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("yönlendirme bağlantısı (redirect URL) zorunlu")
	}
	if hasControlChars(trimmed) {
		return "", errors.New("yönlendirme bağlantısında geçersiz karakter var")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", errors.New("geçersiz yönlendirme bağlantısı")
	}
	if u.Scheme != "http" {
		return "", errors.New("yönlendirme bağlantısı http://127.0.0.1:53682/... biçiminde olmalı")
	}
	if u.User != nil {
		return "", errors.New("yönlendirme bağlantısında kullanıcı bilgisi yasak")
	}
	host := strings.ToLower(u.Host)
	if host != "127.0.0.1:53682" && host != "localhost:53682" {
		return "", errors.New("güvenlik nedeniyle yalnızca 127.0.0.1:53682 veya localhost:53682 adresleri kabul edilir")
	}
	p := u.EscapedPath()
	if p == "" {
		p = "/"
	}
	target := "http://127.0.0.1:53682" + p
	if u.RawQuery != "" {
		target += "?" + u.RawQuery
	}
	return target, nil
}

func resolveOAuthStartURL(ctx context.Context, rawLocalURL string) (string, error) {
	target, err := validateOAuthRedirectURL(rawLocalURL)
	if err != nil {
		return "", err
	}
	client := &http.Client{
		Timeout: oauthCallbackTimeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	var lastErr error
	for attempt := 0; attempt < 12; attempt++ {
		req, rerr := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if rerr != nil {
			return "", rerr
		}
		resp, derr := client.Do(req)
		if derr == nil {
			loc := strings.TrimSpace(resp.Header.Get("Location"))
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			if resp.StatusCode >= 300 && resp.StatusCode < 400 && loc != "" {
				parsed, perr := url.Parse(loc)
				if perr == nil && (parsed.Scheme == "https" || parsed.Scheme == "http") && parsed.Host != "" {
					return loc, nil
				}
			}
			lastErr = fmt.Errorf("yerel OAuth yanıtı yönlendirme içermiyor (HTTP %d)", resp.StatusCode)
			break
		}
		lastErr = derr
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
	return "", fmt.Errorf("sağlayıcı giriş bağlantısı alınamadı: %w", lastErr)
}

func extractOAuthToken(output string) (string, error) {
	start := strings.Index(output, oauthPasteStart)
	if start < 0 {
		return "", errors.New("rclone yetkilendirme çıktısında token bloğu bulunamadı")
	}
	rest := output[start+len(oauthPasteStart):]
	end := strings.Index(rest, oauthPasteEnd)
	if end < 0 {
		return "", errors.New("rclone yetkilendirme token bloğu eksik")
	}
	tok := strings.TrimSpace(rest[:end])
	if tok == "" || !strings.HasPrefix(tok, "{") || !json.Valid([]byte(tok)) {
		return "", errors.New("rclone token çıktısı geçerli bir JSON nesnesi değil")
	}
	return tok, nil
}

func (m *Manager) replaceOAuthSession(next *oauthSession) {
	m.oauthMu.Lock()
	prev := m.oauthSession
	m.oauthSession = next
	m.oauthMu.Unlock()
	if prev != nil {
		prev.stop()
	}
}

func (m *Manager) takeOAuthSession(sessionID string) *oauthSession {
	m.oauthMu.Lock()
	defer m.oauthMu.Unlock()
	if m.oauthSession == nil || m.oauthSession.id != sessionID {
		return nil
	}
	sess := m.oauthSession
	m.oauthSession = nil
	return sess
}

func (m *Manager) getOAuthSession(sessionID string) *oauthSession {
	m.oauthMu.Lock()
	defer m.oauthMu.Unlock()
	if m.oauthSession == nil || m.oauthSession.id != sessionID {
		return nil
	}
	return m.oauthSession
}

// CancelOAuth stops the active OAuth session matching sessionID (if any) and cleans it up.
func (m *Manager) CancelOAuth(sessionID string) {
	if strings.TrimSpace(sessionID) == "" {
		return
	}
	if sess := m.takeOAuthSession(sessionID); sess != nil {
		sess.stop()
	}
}

// StartOAuth launches rclone authorize with rclone's built-in OAuth client.
func (m *Manager) StartOAuth(ctx context.Context, provider string) (OAuthStartResult, error) {
	return m.StartOAuthWithClient(ctx, provider, "", "")
}

// StartOAuthWithClient launches `rclone authorize <provider> [<client_id> <client_secret>] --auth-no-open-browser`
// in headless mode, captures the local callback URL, follows its single non-redirecting hop to obtain the real
// provider sign-in URL, and returns it to the browser. Supplying a custom Google OAuth client avoids
// rclone's shared-client rate_limit_exceeded errors.
func (m *Manager) StartOAuthWithClient(ctx context.Context, provider, clientID, clientSecret string) (OAuthStartResult, error) {
	bin := m.findBin()
	if bin == "" {
		return OAuthStartResult{}, errors.New("rclone kurulu değil — önce yukarıdaki düğmeyle kurun")
	}
	prov := strings.ToLower(strings.TrimSpace(provider))
	if !isOAuthProvider(prov) {
		return OAuthStartResult{}, fmt.Errorf("bu sağlayıcı OAuth sihirbazını desteklemiyor: %s", prov)
	}
	clientID = strings.TrimSpace(clientID)
	clientSecret = strings.TrimSpace(clientSecret)
	if (clientID == "") != (clientSecret == "") {
		return OAuthStartResult{}, errors.New("OAuth Client ID ve Client Secret birlikte girilmeli")
	}
	if len(clientID) > 256 || len(clientSecret) > 512 || hasControlChars(clientID) || hasControlChars(clientSecret) || strings.ContainsAny(clientID+clientSecret, " \t") {
		return OAuthStartResult{}, errors.New("geçersiz OAuth istemci bilgisi")
	}
	if m.configPath != "" {
		_ = m.ensureConfigFile()
	}

	// Kill any prior active OAuth session so only one runs at a time.
	m.replaceOAuthSession(nil)

	sessCtx, cancel := context.WithTimeout(context.Background(), oauthSessionTimeout)
	args := append(configArgs(m.configPath), "authorize", prov, "--auth-no-open-browser")
	cmd := exec.CommandContext(sessCtx, bin, args...)
	if clientID != "" {
		// rclone reads client credentials from backend-specific environment
		// variables (RCLONE_<BACKEND>_CLIENT_ID/SECRET); the child's
		// /proc/<pid>/environ is owner-readable only, unlike argv.
		prefix := "RCLONE_" + rcloneEnvName(prov) + "_"
		cmd.Env = append(os.Environ(),
			prefix+"CLIENT_ID="+clientID,
			prefix+"CLIENT_SECRET="+clientSecret,
		)
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return OAuthStartResult{}, fmt.Errorf("rclone çıktı kanalı açılamadı: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		cancel()
		return OAuthStartResult{}, fmt.Errorf("rclone hata kanalı açılamadı: %w", err)
	}

	if err := cmd.Start(); err != nil {
		cancel()
		return OAuthStartResult{}, fmt.Errorf("rclone authorize başlatılamadı: %w", err)
	}

	outBuf := &lockedBuffer{}
	sess := &oauthSession{
		id:           newOAuthSessionID(),
		provider:     prov,
		clientID:     clientID,
		clientSecret: clientSecret,
		cmd:          cmd,
		cancel:       cancel,
		output:       outBuf,
		done:         make(chan struct{}),
	}
	m.replaceOAuthSession(sess)

	urlCh := make(chan string, 4)
	var readWG sync.WaitGroup
	readPipe := func(r io.Reader) {
		defer readWG.Done()
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 4096), 64*1024)
		for sc.Scan() {
			line := sc.Text()
			_, _ = outBuf.Write([]byte(line + "\n"))
			if u := oauthLocalURLRe.FindString(line); u != "" {
				select {
				case urlCh <- u:
				default:
				}
				continue
			}
			if u := oauthRemoteURLRe.FindString(line); u != "" && !strings.Contains(u, "rclone.org") {
				select {
				case urlCh <- u:
				default:
				}
			}
		}
	}
	readWG.Add(2)
	go readPipe(stdout)
	go readPipe(stderr)

	go func() {
		readWG.Wait()
		sess.waitErr = cmd.Wait()
		close(sess.done)
		// Drop reference if still current so completed sessions don't linger.
		_ = m.takeOAuthSession(sess.id)
		cancel()
	}()

	waitCtx, waitCancel := context.WithTimeout(ctx, oauthStartWait)
	defer waitCancel()

	var captured string
	select {
	case captured = <-urlCh:
	case <-sess.done:
		m.CancelOAuth(sess.id)
		return OAuthStartResult{}, formatCmdErr("rclone authorize erken kapandı", []byte(outBuf.String()), sess.waitErr)
	case <-waitCtx.Done():
		m.CancelOAuth(sess.id)
		return OAuthStartResult{}, errors.New("rclone yetkilendirme adresi zaman aşımına uğradı")
	}

	authURL := captured
	if strings.HasPrefix(captured, "http://") {
		resolved, rerr := resolveOAuthStartURL(waitCtx, captured)
		if rerr != nil {
			m.CancelOAuth(sess.id)
			return OAuthStartResult{}, rerr
		}
		authURL = resolved
	}

	return OAuthStartResult{
		SessionID: sess.id,
		AuthURL:   authURL,
		Provider:  prov,
	}, nil
}

// CompleteOAuth forwards the user's pasted localhost callback URL (strictly locked to
// 127.0.0.1:53682 or localhost:53682) to the running `rclone authorize` listener, reads
// the resulting OAuth JSON token, and registers the remote in Alcove.
func (m *Manager) CompleteOAuth(ctx context.Context, sessionID, redirectURL, remoteName string) (Remote, error) {
	id := strings.TrimSpace(sessionID)
	name := strings.TrimSpace(remoteName)
	sess := m.getOAuthSession(id)
	if sess == nil {
		return Remote{}, errors.New("aktif OAuth oturumu bulunamadı veya süresi doldu — yeniden giriş linki oluşturun")
	}
	defer m.CancelOAuth(id)

	if !validRemoteName(name) {
		return Remote{}, errors.New("uzak adı 2–32 karakter olmalı ve harf/rakamla başlayıp yalnızca harf, rakam, - veya _ içermeli")
	}

	target, err := validateOAuthRedirectURL(redirectURL)
	if err != nil {
		return Remote{}, err
	}

	cbCtx, cbCancel := context.WithTimeout(ctx, oauthCallbackTimeout)
	defer cbCancel()
	req, err := http.NewRequestWithContext(cbCtx, http.MethodGet, target, nil)
	if err != nil {
		return Remote{}, fmt.Errorf("geri dönüş isteği oluşturulamadı: %w", err)
	}
	client := &http.Client{
		Timeout: oauthCallbackTimeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return Remote{}, fmt.Errorf("yerel OAuth geri dönüşü tamamlanamadı: %w", err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 8192))
	_ = resp.Body.Close()

	waitCtx, waitCancel := context.WithTimeout(ctx, oauthCompleteWait)
	defer waitCancel()
	select {
	case <-sess.done:
	case <-waitCtx.Done():
		return Remote{}, errors.New("rclone token yanıtı zaman aşımına uğradı")
	}

	out := sess.output.String()
	tok, err := extractOAuthToken(out)
	if err != nil {
		if sess.waitErr != nil {
			return Remote{}, formatCmdErr("OAuth yetkilendirmesi başarısız", []byte(out), sess.waitErr)
		}
		return Remote{}, err
	}

	return m.AddRemote(ctx, AddRemoteRequest{
		Name:         name,
		Type:         sess.provider,
		Token:        tok,
		ClientID:     sess.clientID,
		ClientSecret: sess.clientSecret,
	})
}
