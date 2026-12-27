package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/akdrhmz/alcove/internal/config"
)

func TestUpdateScanLastErrorPersists(t *testing.T) {
	dir := t.TempDir()
	s := &Server{cfg: config.Config{DataDir: dir}}
	s.loadUpdateScanConfig()
	if snap := s.updateScanSnapshot(); snap.IntervalMin != defaultUpdateScanInterval || snap.LastError != "" {
		t.Fatalf("varsayılan ayar beklenmedik: %+v", snap)
	}

	s.scanMu.Lock()
	s.scanCfg.LastScanAt = "2026-12-28T00:00:00Z"
	s.scanCfg.LastError = "Sistem: paket listesi okunamadı"
	err := s.saveUpdateScanConfig(s.scanCfg)
	s.scanMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	raw, rerr := os.ReadFile(filepath.Join(dir, "update-scan.json"))
	if rerr != nil || !strings.Contains(string(raw), "last_error") {
		t.Fatalf("last_error diskte yok: %q err=%v", raw, rerr)
	}

	s2 := &Server{cfg: config.Config{DataDir: dir}}
	s2.loadUpdateScanConfig()
	snap := s2.updateScanSnapshot()
	if snap.LastError != "Sistem: paket listesi okunamadı" || snap.LastScanAt != "2026-12-28T00:00:00Z" {
		t.Fatalf("yeniden yüklenen son tarama hatası uyuşmuyor: %+v", snap)
	}

	// Başarılı tarama hatayı temizlemeli.
	s2.scanMu.Lock()
	s2.scanCfg.LastError = ""
	err = s2.saveUpdateScanConfig(s2.scanCfg)
	s2.scanMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	s3 := &Server{cfg: config.Config{DataDir: dir}}
	s3.loadUpdateScanConfig()
	if snap := s3.updateScanSnapshot(); snap.LastError != "" {
		t.Fatalf("temizlenen hata geri geldi: %+v", snap)
	}
}
