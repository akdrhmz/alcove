package cloud

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestValidateOAuthRedirectURL(t *testing.T) {
	good := []struct {
		in, want string
	}{
		{"http://127.0.0.1:53682/?code=abc&state=123", "http://127.0.0.1:53682/?code=abc&state=123"},
		{"http://localhost:53682/auth?state=xyz", "http://127.0.0.1:53682/auth?state=xyz"},
		{"http://127.0.0.1:53682?code=no-slash", "http://127.0.0.1:53682/?code=no-slash"},
		{"  http://LOCALHOST:53682/?code=1#frag  ", "http://127.0.0.1:53682/?code=1"},
	}
	for _, tc := range good {
		got, err := validateOAuthRedirectURL(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("validateOAuthRedirectURL(%q) = (%q, %v), want (%q, nil)", tc.in, got, err, tc.want)
		}
	}

	bad := []string{
		"",
		"http://evil.com:53682/?code=1",
		"http://127.0.0.1:8080/?code=1",
		"http://127.0.0.1:53682.evil.com/?code=1",
		"http://127.0.0.1:53682@evil.com/?code=1",
		"https://127.0.0.1:53682/?code=1",
		"http://[::1]:53682/?code=1",
		"javascript:alert(1)",
		"http://127.0.0.1:53682/?code=1\r\nX-Injected: yes",
	}
	for _, in := range bad {
		if got, err := validateOAuthRedirectURL(in); err == nil {
			t.Errorf("expected SSRF/validation rejection for %q, got %q", in, got)
		}
	}
}

func TestExtractOAuthToken(t *testing.T) {
	raw := `Waiting for code...
Got code
Paste the following into your remote machine --->
{"access_token":"abc","token_type":"Bearer","refresh_token":"def"}
<---End paste
`
	tok, err := extractOAuthToken(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tok != `{"access_token":"abc","token_type":"Bearer","refresh_token":"def"}` {
		t.Fatalf("unexpected token: %q", tok)
	}
	if _, err := extractOAuthToken("no block here"); err == nil {
		t.Fatalf("expected error for missing block")
	}
	if _, err := extractOAuthToken(oauthPasteStart + "\nnot-json\n" + oauthPasteEnd); err == nil {
		t.Fatalf("expected error for invalid JSON")
	}
}

// TestFakeRcloneOAuthHelper acts as a fake `rclone` binary when invoked with GO_TEST_FAKE_RCLONE=1.
func TestFakeRcloneOAuthHelper(t *testing.T) {
	if os.Getenv("GO_TEST_FAKE_RCLONE") != "1" {
		return
	}
	args := os.Args[1:]
	// Drop Go test flags.
	var cmdArgs []string
	for _, a := range args {
		if strings.HasPrefix(a, "-test.") || a == "--" {
			continue
		}
		cmdArgs = append(cmdArgs, a)
	}
	// Strip leading "--config <path>".
	for len(cmdArgs) >= 2 && cmdArgs[0] == "--config" {
		cmdArgs = cmdArgs[2:]
	}
	if len(cmdArgs) == 0 {
		os.Exit(2)
	}
	switch cmdArgs[0] {
	case "version":
		fmt.Println("rclone v1.68.2-fake")
		os.Exit(0)
	case "config":
		if logPath := os.Getenv("GO_TEST_RCLONE_LOG"); logPath != "" {
			f, _ := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			if f != nil {
				_, _ = f.WriteString(strings.Join(cmdArgs, " ") + "\n")
				_ = f.Close()
			}
		}
		os.Exit(0)
	case "authorize":
		ln, err := net.Listen("tcp", "127.0.0.1:53682")
		if err != nil {
			fmt.Fprintf(os.Stderr, "listen failed: %v\n", err)
			os.Exit(1)
		}
		defer ln.Close()

		done := make(chan struct{})
		mux := http.NewServeMux()
		mux.HandleFunc("/auth", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://accounts.google.com/o/oauth2/auth?state="+r.URL.Query().Get("state"), http.StatusFound)
		})
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			code := r.URL.Query().Get("code")
			if code == "" {
				http.Error(w, "missing code", http.StatusBadRequest)
				return
			}
			_, _ = fmt.Fprint(w, "Success!")
			go func() {
				time.Sleep(30 * time.Millisecond)
				fmt.Println("Got code")
				fmt.Println(oauthPasteStart)
				fmt.Printf(`{"access_token":"tok-%s","token_type":"Bearer"}`+"\n", code)
				fmt.Println(oauthPasteEnd)
				close(done)
			}()
		})
		srv := &http.Server{Handler: mux}
		go func() { _ = srv.Serve(ln) }()

		fmt.Println("If your browser doesn't open automatically go to the following link: http://127.0.0.1:53682/auth?state=teststate")
		fmt.Println("Log in and authorize rclone for access")
		fmt.Println("Waiting for code...")
		select {
		case <-done:
			_ = srv.Close()
			os.Exit(0)
		case <-time.After(15 * time.Second):
			_ = srv.Close()
			os.Exit(1)
		}
	default:
		fmt.Fprintf(os.Stderr, "unexpected command: %v\n", cmdArgs)
		os.Exit(1)
	}
}

func writeFakeOAuthRclone(t *testing.T, dir, logPath string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(dir, "bin", "rclone")
	if err := os.MkdirAll(filepath.Dir(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf("#!/bin/sh\nGO_TEST_FAKE_RCLONE=1 GO_TEST_RCLONE_LOG=%q exec %q -test.run=^TestFakeRcloneOAuthHelper$ -- \"$@\"\n", logPath, exe)
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return wrapper
}

func TestStartAndCompleteOAuth(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "rclone.log")
	writeFakeOAuthRclone(t, dir, logPath)
	m := NewManager(dir)

	// Unsupported provider rejected
	if _, err := m.StartOAuth(context.Background(), "mega"); err == nil {
		t.Fatalf("expected error for unsupported OAuth provider")
	}

	// Start OAuth and verify Location redirect captured
	startRes, err := m.StartOAuth(context.Background(), "drive")
	if err != nil {
		t.Fatalf("StartOAuth failed: %v", err)
	}
	if startRes.SessionID == "" || startRes.Provider != "drive" {
		t.Fatalf("unexpected start result: %+v", startRes)
	}
	if !strings.HasPrefix(startRes.AuthURL, "https://accounts.google.com/o/oauth2/auth?state=teststate") {
		t.Fatalf("expected captured Google OAuth URL, got %q", startRes.AuthURL)
	}

	// Invalid remote name or SSRF attempt must be rejected WITHOUT killing the live OAuth session.
	if _, err := m.CompleteOAuth(context.Background(), startRes.SessionID, "http://localhost:53682/?code=ok123", "-bad-name"); err == nil {
		t.Fatalf("expected invalid remote name rejection")
	}
	if m.getOAuthSession(startRes.SessionID) == nil {
		t.Fatalf("expected session to remain alive after remote name typo")
	}
	if _, err := m.CompleteOAuth(context.Background(), startRes.SessionID, "http://evil.com:53682/?code=hack", "gdrive"); err == nil {
		t.Fatalf("expected SSRF rejection for http://evil.com:53682")
	}
	if m.getOAuthSession(startRes.SessionID) == nil {
		t.Fatalf("expected session to remain alive after invalid redirect URL")
	}

	// Completing the same live session with valid inputs succeeds.
	remote, err := m.CompleteOAuth(context.Background(), startRes.SessionID, "http://localhost:53682/?code=ok123&state=teststate", "gdrive")
	if err != nil {
		t.Fatalf("CompleteOAuth failed: %v", err)
	}
	if remote.Name != "gdrive" || remote.Type != "drive" || remote.Source != "alcove" {
		t.Fatalf("unexpected remote: %+v", remote)
	}
	if m.getOAuthSession(startRes.SessionID) != nil {
		t.Fatalf("expected completed session to be cleaned up")
	}
	// The remote is written straight into the rclone config file, so the token
	// never reaches a command line (no `config create` invocation).
	cfg, err := os.ReadFile(m.configPath)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if !strings.Contains(string(cfg), "[gdrive]") || !strings.Contains(string(cfg), "type = drive") ||
		!strings.Contains(string(cfg), `token = {"access_token":"tok-ok123","token_type":"Bearer"}`) {
		t.Fatalf("expected gdrive section with token in config, got:\n%s", cfg)
	}

	// CancelOAuth smoke check
	time.Sleep(100 * time.Millisecond)
	startRes3, err := m.StartOAuth(context.Background(), "yandex")
	if err != nil {
		t.Fatalf("third StartOAuth failed: %v", err)
	}
	m.CancelOAuth(startRes3.SessionID)
	if m.getOAuthSession(startRes3.SessionID) != nil {
		t.Fatalf("expected cancelled session to be cleared")
	}
}
