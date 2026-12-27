package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/akdrhmz/alcove/internal/config"
)

func TestPanelBinaryCheckReportsFixablePermissions(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("kullanıcı kurulumu testi root ile çalışmaz")
	}
	home := t.TempDir()
	if err := os.Chmod(home, 0o755); err != nil {
		t.Fatal(err)
	}
	binDir := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(binDir, "alcove")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Temiz düzen: düzeltilecek bir şey yok.
	p, fix, detail, ok := panelBinaryCheck(home, bin)
	if !ok || p != bin || len(fix) != 0 || detail != "" {
		t.Fatalf("temiz düzen: ok=%v p=%q fix=%v detail=%q", ok, p, fix, detail)
	}

	// Ev dizini grup-yazılabilir (0775): tek düzeltilebilir engel.
	if err := os.Chmod(home, 0o775); err != nil {
		t.Fatal(err)
	}
	_, fix, _, ok = panelBinaryCheck(home, bin)
	if !ok || len(fix) != 1 || fix[0] != home {
		t.Fatalf("0775 ev dizini düzeltilebilir olmalı: ok=%v fix=%v", ok, fix)
	}
	if err := os.Chmod(home, 0o755); err != nil {
		t.Fatal(err)
	}
	// İkili grup-yazılabilir (0775): o da düzeltilebilir.
	if err := os.Chmod(bin, 0o775); err != nil {
		t.Fatal(err)
	}
	_, fix, _, ok = panelBinaryCheck(home, bin)
	if !ok || len(fix) != 1 || fix[0] != bin {
		t.Fatalf("0775 ikili düzeltilebilir olmalı: ok=%v fix=%v", ok, fix)
	}
	if err := os.Chmod(bin, 0o755); err != nil {
		t.Fatal(err)
	}

	// Çalışan ikili standart yolda değilse düzeltilemez.
	if _, fix, detail, ok := panelBinaryCheck(home, filepath.Join(home, "baska-alcove")); ok || len(fix) != 0 || detail == "" {
		t.Fatalf("yanlış ikili yolu düzeltilemez olmalı: ok=%v fix=%v detail=%q", ok, fix, detail)
	}
	// Symlink ikili düzeltilemez olmalı.
	link := filepath.Join(binDir, "alcove-link")
	if err := os.Symlink(bin, link); err != nil {
		t.Fatal(err)
	}
	if _, fix, _, ok := panelBinaryCheck(home, link); ok || len(fix) != 0 {
		t.Fatalf("symlink ikili düzeltilemez olmalı: ok=%v fix=%v", ok, fix)
	}
}

func TestPanelUpdateStateBlocksNonPatchVersions(t *testing.T) {
	s := &Server{cfg: config.Config{}}
	if st := s.panelUpdateState("0.2.0"); st.OK || st.Fixable || st.Block != "version" {
		t.Fatalf("farklı seri sürüm version bloğu dönmeli: %+v", st)
	}
	s.cfg.DemoMode = true
	if st := s.panelUpdateState(config.Version + ".9"); st.OK || st.Block != "demo" {
		t.Fatalf("demo modu demo bloğu dönmeli: %+v", st)
	}
}
