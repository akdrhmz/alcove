package cloud

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestBuildUpdateArgsPreservesSecretsAndValidates(t *testing.T) {
	vals := map[string]string{"type": "webdav", "url": "http://127.0.0.1:5244/dav", "vendor": "other", "user": "kullanici", "pass": "old-secret"}
	pairs, err := buildUpdateArgs("webdav", AddRemoteRequest{URL: "http://127.0.0.1:5244", User: "kullanici"}, vals)
	if err != nil {
		t.Fatalf("buildUpdateArgs: %v", err)
	}
	if slices.Contains(pairs, "pass") {
		t.Fatalf("blank password must preserve existing secret, pairs=%v", pairs)
	}
	if !slices.Contains(pairs, "url") || !slices.Contains(pairs, "user") || !slices.Contains(pairs, "vendor") {
		t.Fatalf("expected url/user/vendor pairs, got %v", pairs)
	}
	if _, err := buildUpdateArgs("webdav", AddRemoteRequest{URL: "javascript:alert(1)"}, vals); err == nil {
		t.Fatal("invalid webdav URL should fail")
	}
	if _, err := buildUpdateArgs("drive", AddRemoteRequest{User: "x"}, vals); err == nil {
		t.Fatal("OAuth remote update should be rejected")
	}
}

func TestValidationAndBuildCreateArgs(t *testing.T) {
	// validRemoteName
	for _, ok := range []string{"gdrive", "my-s3_01", "A1", "nextcloud-home"} {
		if !validRemoteName(ok) {
			t.Errorf("expected valid remote name %q", ok)
		}
	}
	for _, bad := range []string{"", "a", "-flag", "_bad", "bad name", "bad:colon", "a/b", strings.Repeat("x", 33)} {
		if validRemoteName(bad) {
			t.Errorf("expected invalid remote name %q", bad)
		}
	}

	// cleanCloudPath
	if p, err := cleanCloudPath(" /Belgeler/2026//rapor.pdf "); err != nil || p != "Belgeler/2026/rapor.pdf" {
		t.Fatalf("cleanCloudPath got %q err=%v", p, err)
	}
	if p, err := cleanCloudPath(""); err != nil || p != "" {
		t.Fatalf("cleanCloudPath empty got %q err=%v", p, err)
	}
	for _, bad := range []string{"../secret", "a/../../etc/passwd", "a\\..\\b", "foo\x00bar"} {
		if _, err := cleanCloudPath(bad); err == nil {
			t.Errorf("expected cleanCloudPath(%q) to fail", bad)
		}
	}

	// Provider coverage
	cases := []struct {
		name string
		req  AddRemoteRequest
		want []string
	}{
		{
			name: "webdav",
			req:  AddRemoteRequest{Name: "nc1", Type: "webdav", URL: "https://nc.example.com/dav", User: "u", Pass: "p"},
			want: []string{"config", "create", "nc1", "webdav", "url=https://nc.example.com/dav", "vendor=other", "user=u", "pass=p"},
		},
		{
			name: "s3",
			req:  AddRemoteRequest{Name: "s3b", Type: "s3", Vendor: "Minio", AccessKey: "ak", SecretKey: "sk", Endpoint: "http://10.0.0.2:9000", Region: "us-east-1"},
			want: []string{"config", "create", "s3b", "s3", "provider=Minio", "access_key_id=ak", "secret_access_key=sk", "endpoint=http://10.0.0.2:9000", "region=us-east-1"},
		},
		{
			name: "sftp default port",
			req:  AddRemoteRequest{Name: "srv", Type: "sftp", Host: "192.168.1.5", User: "root", Pass: "pw"},
			want: []string{"config", "create", "srv", "sftp", "host=192.168.1.5", "port=22", "user=root", "pass=pw"},
		},
		{
			name: "smb default port",
			req:  AddRemoteRequest{Name: "nas", Type: "smb", Host: "nas.local", User: "kullanici", Pass: "pw"},
			want: []string{"config", "create", "nas", "smb", "host=nas.local", "port=445", "user=kullanici", "pass=pw"},
		},
		{
			name: "drive oauth",
			req:  AddRemoteRequest{Name: "gdrive", Type: "drive", Token: `{"access_token":"tok"}`},
			want: []string{"config", "create", "gdrive", "drive", `token={"access_token":"tok"}`},
		},
		{
			name: "onedrive oauth",
			req:  AddRemoteRequest{Name: "od1", Type: "onedrive", Token: `{"access_token":"tok"}`},
			want: []string{"config", "create", "od1", "onedrive", `token={"access_token":"tok"}`},
		},
		{
			name: "dropbox oauth",
			req:  AddRemoteRequest{Name: "dbx", Type: "dropbox", Token: `{"access_token":"tok"}`},
			want: []string{"config", "create", "dbx", "dropbox", `token={"access_token":"tok"}`},
		},
		{
			name: "pcloud oauth",
			req:  AddRemoteRequest{Name: "pcl", Type: "pcloud", Token: `{"access_token":"tok"}`},
			want: []string{"config", "create", "pcl", "pcloud", `token={"access_token":"tok"}`},
		},
		{
			name: "yandex oauth",
			req:  AddRemoteRequest{Name: "ydx", Type: "yandex", Token: `{"access_token":"tok"}`},
			want: []string{"config", "create", "ydx", "yandex", `token={"access_token":"tok"}`},
		},
		{
			name: "mega",
			req:  AddRemoteRequest{Name: "mg1", Type: "mega", User: "u@example.com", Pass: "secret"},
			want: []string{"config", "create", "mg1", "mega", "user=u@example.com", "pass=secret"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := buildCreateArgs(tc.req)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}

	// Injection & validation rejections
	badReqs := []AddRemoteRequest{
		{Name: "-evil", Type: "webdav", URL: "https://example.com"},
		{Name: "ok1", Type: "local"},
		{Name: "ok1", Type: "webdav", URL: "file:///etc/passwd"},
		{Name: "ok1", Type: "sftp", Host: "host;rm -rf /"},
		{Name: "ok1", Type: "sftp", Host: "-oProxyCommand=id"},
		{Name: "ok1", Type: "smb", Host: "nas.local", Port: "99999"},
		{Name: "ok1", Type: "drive", Token: "not-json"},
		{Name: "ok1", Type: "webdav", URL: "https://example.com", User: "admin\n[injected]"},
		{Name: "ok1", Type: "mega", User: "u@example.com"},
	}
	for _, req := range badReqs {
		if _, err := buildCreateArgs(req); err == nil {
			t.Errorf("expected error for malicious/invalid req: %+v", req)
		}
	}
}

func TestFakeRcloneWrapperOperations(t *testing.T) {
	dir := t.TempDir()
	hcConf := filepath.Join(dir, "rclone.conf")
	sysConf := filepath.Join(dir, "sys-rclone.conf")
	if err := os.WriteFile(hcConf, []byte("[shared]\ntype = webdav\n[hcbox]\ntype = s3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sysConf, []byte("[shared]\ntype = drive\n[sysbox]\ntype = sftp\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	logFile := filepath.Join(dir, "calls.log")
	wrapper := filepath.Join(dir, "fake-rclone")
	script := `#!/bin/sh
echo "$@" >> "` + logFile + `"
cfg=""
while [ $# -gt 0 ]; do
  case "$1" in
    --config) cfg="$2"; shift 2 ;;
    *) break ;;
  esac
done
cmd="$1"
case "$cmd" in
  version)
    echo "rclone v1.68.2"
    ;;
  listremotes)
    if [ "$cfg" = "` + hcConf + `" ]; then
      echo "shared: webdav"
      echo "hcbox: s3"
    else
      echo "shared: drive"
      echo "sysbox: sftp"
    fi
    ;;
  lsjson)
    case "$*" in
      *--stat*)
        case "$*" in
          *eksik*)
            echo "object not found" >&2
            exit 4
            ;;
        esac
        echo '{"Name":"notlar.txt","Path":"notlar.txt","Size":12,"IsDir":false,"ModTime":"2026-01-01T10:00:00Z"}'
        ;;
      *)
        echo '[{"Name":"notlar.txt","Path":"notlar.txt","Size":12,"IsDir":false,"ModTime":"2026-01-01T10:00:00Z"},{"Name":"klasor","Path":"klasor","Size":-1,"IsDir":true,"ModTime":"2026-01-02T10:00:00Z"}]'
        ;;
    esac
    ;;
  cat)
    printf "merhaba bulut"
    ;;
  mkdir|deletefile|purge)
    exit 0
    ;;
  *)
    echo "unexpected cmd: $cmd" >&2
    exit 1
    ;;
esac
`
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	m := &Manager{
		dataDir:      dir,
		configPath:   hcConf,
		bin:          wrapper,
		systemConfig: sysConf,
	}

	st := m.Status()
	if !st.Available || st.Version != "rclone v1.68.2" {
		t.Fatalf("unexpected status: %+v", st)
	}

	ctx := context.Background()
	remotes, err := m.ListRemotes(ctx)
	if err != nil {
		t.Fatalf("ListRemotes: %v", err)
	}
	if len(remotes) != 3 {
		t.Fatalf("expected 3 merged remotes, got %+v", remotes)
	}
	// Alcove wins for "shared"
	if remotes[0].Name != "hcbox" || remotes[1].Name != "shared" || remotes[1].Source != "alcove" || remotes[2].Name != "sysbox" || remotes[2].Source != "system" {
		t.Fatalf("unexpected merged order/source: %+v", remotes)
	}

	// Rename a system remote section in place (no rclone rename command).
	if _, err := m.RenameRemote(ctx, "sysbox", "hcbox"); err == nil {
		t.Fatal("rename to existing remote should fail")
	}
	if _, err := m.RenameRemote(ctx, "sysbox", "sysbox-yeni"); err != nil {
		t.Fatalf("RenameRemote: %v", err)
	}
	rawSys, err := os.ReadFile(sysConf)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawSys), "[sysbox-yeni]") || strings.Contains(string(rawSys), "[sysbox]") {
		t.Fatalf("system config not renamed: %s", rawSys)
	}
	if st, _ := os.Stat(sysConf); st.Mode().Perm() != 0o600 {
		t.Fatalf("renamed system config permissions = %o", st.Mode().Perm())
	}

	// List sorts dirs first and classifies kinds
	entries, err := m.List(ctx, "sysbox", "docs")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(entries) != 2 || !entries[0].IsDir || entries[0].Path != "docs/klasor" || entries[1].Kind != "text" || entries[1].Path != "docs/notlar.txt" {
		t.Fatalf("unexpected entries: %+v", entries)
	}
	stat, err := m.Stat(ctx, "sysbox", "docs/notlar.txt")
	if err != nil || stat.IsDir || stat.Name != "notlar.txt" || stat.Kind != "text" || stat.Size != 12 {
		t.Fatalf("Stat: %+v err=%v", stat, err)
	}

	// StreamFile
	var buf bytes.Buffer
	if err := m.StreamFile(ctx, &buf, "hcbox", "docs/notlar.txt"); err != nil {
		t.Fatalf("StreamFile: %v", err)
	}
	if buf.String() != "merhaba bulut" {
		t.Fatalf("unexpected streamed content: %q", buf.String())
	}

	// Exists
	exists, err := m.Exists(ctx, "hcbox", "docs/notlar.txt")
	if err != nil || !exists {
		t.Fatalf("Exists(mevcut): exists=%v err=%v", exists, err)
	}
	exists, err = m.Exists(ctx, "hcbox", "docs/eksik.txt")
	if err != nil || exists {
		t.Fatalf("Exists(eksik): exists=%v err=%v", exists, err)
	}

	// Mkdir
	if err := m.Mkdir(ctx, "hcbox", "yeni/alt"); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}
	calls, _ := os.ReadFile(logFile)
	if !strings.Contains(string(calls), "mkdir hcbox:yeni/alt") {
		t.Fatalf("expected mkdir call in log, got:\n%s", calls)
	}

	// Missing rclone binary -> empty slice, no error
	missing := &Manager{dataDir: dir, configPath: hcConf, bin: ""}
	t.Setenv("PATH", "")
	emptyRemotes, err := missing.ListRemotes(ctx)
	if err != nil || len(emptyRemotes) != 0 {
		t.Fatalf("expected empty remotes when rclone missing, got %+v err=%v", emptyRemotes, err)
	}
}

func TestFetchOneDriveDriveInfo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("auth header = %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"drive-123","driveType":"personal"}`))
	}))
	defer srv.Close()
	id, typ, err := fetchOneDriveDriveInfo(context.Background(), `{"access_token":"tok"}`, srv.URL)
	if err != nil || id != "drive-123" || typ != "personal" {
		t.Fatalf("got %q %q err=%v", id, typ, err)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "no", http.StatusUnauthorized)
	}))
	defer bad.Close()
	if _, _, err := fetchOneDriveDriveInfo(context.Background(), `{"access_token":"tok"}`, bad.URL); err == nil {
		t.Fatal("expected error for HTTP 401")
	}
}
