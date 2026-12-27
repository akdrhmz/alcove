package cloud

import (
	"archive/zip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildFakeRcloneZip(t *testing.T, entryName string, content []byte) []byte {
	t.Helper()
	var buf strings.Builder
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(entryName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return []byte(buf.String())
}

func TestRcloneDownloadURL(t *testing.T) {
	cases := []struct {
		goos, goarch string
		want         string
		wantErr      bool
	}{
		{"linux", "amd64", "https://downloads.rclone.org/v1.76.1/rclone-v1.76.1-linux-amd64.zip", false},
		{"linux", "arm64", "https://downloads.rclone.org/v1.76.1/rclone-v1.76.1-linux-arm64.zip", false},
		{"linux", "arm", "https://downloads.rclone.org/v1.76.1/rclone-v1.76.1-linux-arm-v7.zip", false},
		{"linux", "386", "", true},
		{"darwin", "arm64", "", true},
		{"windows", "amd64", "", true},
	}
	for _, tc := range cases {
		got, err := rcloneDownloadURL(tc.goos, tc.goarch)
		if tc.wantErr {
			if err == nil {
				t.Errorf("%s/%s: expected error, got %q", tc.goos, tc.goarch, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("%s/%s: got (%q, %v), want (%q, nil)", tc.goos, tc.goarch, got, err, tc.want)
		}
	}
}

func TestInstallRcloneFromURL(t *testing.T) {
	fakeBin := []byte("#!/bin/sh\necho 'rclone v1.68.0-managed'\n")
	zipBytes := buildFakeRcloneZip(t, "rclone-v1.68.0/rclone", fakeBin)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok.zip":
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(zipBytes)
		case "/missing-bin.zip":
			bad := buildFakeRcloneZip(t, "rclone-v1.68.0/README.txt", []byte("no binary"))
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(bad)
		default:
			http.Error(w, "boom", http.StatusInternalServerError)
		}
	}))
	defer ts.Close()

	dir := t.TempDir()
	t.Setenv("PATH", "")
	m := NewManager(dir)

	st, err := m.installRcloneFromURL(context.Background(), ts.URL+"/ok.zip", "")
	if err != nil {
		t.Fatalf("installRcloneFromURL failed: %v", err)
	}
	wantBin := filepath.Join(dir, "bin", "rclone")
	if !st.Available || !st.Managed || st.Binary != wantBin || st.Version != "rclone v1.68.0-managed" {
		t.Fatalf("unexpected status after install: %+v", st)
	}
	fi, err := os.Stat(wantBin)
	if err != nil {
		t.Fatalf("installed binary missing: %v", err)
	}
	if fi.Mode().Perm()&0o111 == 0 {
		t.Fatalf("installed binary not executable: %v", fi.Mode())
	}
	if _, err := os.Stat(filepath.Join(dir, "bin", ".rclone.tmp")); !os.IsNotExist(err) {
		t.Fatalf("expected .rclone.tmp to be cleaned up")
	}

	// Missing binary inside zip should fail and clean up .rclone.tmp
	dir2 := t.TempDir()
	m2 := NewManager(dir2)
	if _, err := m2.installRcloneFromURL(context.Background(), ts.URL+"/missing-bin.zip", ""); err == nil {
		t.Fatalf("expected error for zip without rclone binary")
	}
	if _, err := os.Stat(filepath.Join(dir2, "bin", ".rclone.tmp")); !os.IsNotExist(err) {
		t.Fatalf("expected .rclone.tmp to be removed on error")
	}

	// HTTP 500 error
	if _, err := m2.installRcloneFromURL(context.Background(), ts.URL+"/fail", ""); err == nil {
		t.Fatalf("expected error for HTTP 500")
	}

	// Checksum mismatch must abort before installing anything.
	dir3 := t.TempDir()
	m3 := NewManager(dir3)
	if _, err := m3.installRcloneFromURL(context.Background(), ts.URL+"/ok.zip", strings.Repeat("0", 64)); err == nil {
		t.Fatalf("expected checksum mismatch error")
	}
	if _, err := os.Stat(filepath.Join(dir3, "bin", "rclone")); !os.IsNotExist(err) {
		t.Fatalf("binary must not be installed on checksum mismatch")
	}
}
