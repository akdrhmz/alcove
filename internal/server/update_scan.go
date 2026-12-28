package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/akdrhmz/alcove/internal/store"
	"github.com/akdrhmz/alcove/internal/system"
)

// updateScanConfig is the persisted automatic update-scan schedule.
// IntervalMin 0 disables automatic scans; allowed values are listed in
// updateScanIntervals.
type updateScanConfig struct {
	IntervalMin int    `json:"interval_min"`
	LastScanAt  string `json:"last_scan_at,omitempty"`
	LastError   string `json:"last_error,omitempty"`
}

type updateScanResponse struct {
	Enabled     bool   `json:"enabled"`
	IntervalMin int    `json:"interval_min"`
	LastScanAt  string `json:"last_scan_at,omitempty"`
	NextScanAt  string `json:"next_scan_at,omitempty"`
	LastError   string `json:"last_error,omitempty"`
}

var updateScanIntervals = []int{30, 60, 180, 360, 720, 1440}

const defaultUpdateScanInterval = 360

func validUpdateScanInterval(n int) bool {
	if n == 0 {
		return true
	}
	for _, v := range updateScanIntervals {
		if v == n {
			return true
		}
	}
	return false
}

func updateScanPath(dataDir string) string {
	return filepath.Join(dataDir, "update-scan.json")
}

func parseScanTime(v string) time.Time {
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return time.Time{}
	}
	return t
}

func (s *Server) loadUpdateScanConfig() {
	cfg := updateScanConfig{IntervalMin: defaultUpdateScanInterval}
	if raw, err := os.ReadFile(updateScanPath(s.cfg.DataDir)); err == nil {
		var f updateScanConfig
		if json.Unmarshal(raw, &f) == nil && validUpdateScanInterval(f.IntervalMin) {
			cfg = f
		}
	}
	s.scanMu.Lock()
	s.scanCfg = cfg
	s.scanLastAt = parseScanTime(cfg.LastScanAt)
	s.scanNextAt = time.Time{}
	if cfg.IntervalMin > 0 {
		// Keep the regular cadence across restarts: only scan immediately when
		// there is no previous scan or its interval has already elapsed.
		s.scanNextAt = time.Now()
		if !s.scanLastAt.IsZero() {
			if next := s.scanLastAt.Add(time.Duration(cfg.IntervalMin) * time.Minute); next.After(time.Now()) {
				s.scanNextAt = next
			}
		}
	}
	s.scanMu.Unlock()
}

func (s *Server) saveUpdateScanConfig(cfg updateScanConfig) error {
	if err := os.MkdirAll(s.cfg.DataDir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	path := updateScanPath(s.cfg.DataDir)
	tmp := path + ".tmp-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (s *Server) updateScanSnapshot() updateScanResponse {
	s.scanMu.Lock()
	defer s.scanMu.Unlock()
	out := updateScanResponse{Enabled: s.scanCfg.IntervalMin > 0, IntervalMin: s.scanCfg.IntervalMin, LastError: s.scanCfg.LastError}
	if !s.scanLastAt.IsZero() {
		out.LastScanAt = s.scanLastAt.UTC().Format(time.RFC3339)
	}
	if out.Enabled && !s.scanNextAt.IsZero() {
		out.NextScanAt = s.scanNextAt.UTC().Format(time.RFC3339)
	}
	return out
}

func (s *Server) wakeUpdateScan() {
	select {
	case s.scanWake <- struct{}{}:
	default:
	}
}

func (s *Server) handleUpdateScanSettings(w http.ResponseWriter, _ *http.Request, _ store.Session) {
	writeJSON(w, http.StatusOK, s.updateScanSnapshot())
}

func (s *Server) handleSaveUpdateScanSettings(w http.ResponseWriter, r *http.Request, _ store.Session) {
	var body struct {
		IntervalMin *int `json:"interval_min"`
	}
	if err := decodeJSON(w, r, &body, 4<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.IntervalMin == nil {
		writeErr(w, http.StatusBadRequest, "interval_min gerekli")
		return
	}
	iv := *body.IntervalMin
	if !validUpdateScanInterval(iv) {
		writeErr(w, http.StatusBadRequest, "geçersiz tarama aralığı")
		return
	}
	s.scanMu.Lock()
	prevCfg := s.scanCfg
	prevNext := s.scanNextAt
	prev := s.scanCfg.IntervalMin
	s.scanCfg.IntervalMin = iv
	now := time.Now()
	switch {
	case iv == 0:
		s.scanNextAt = time.Time{}
	case prev == 0 || s.scanNextAt.IsZero():
		s.scanNextAt = now
	default:
		s.scanNextAt = now.Add(time.Duration(iv) * time.Minute)
	}
	err := s.saveUpdateScanConfig(s.scanCfg)
	if err != nil {
		s.scanCfg = prevCfg
		s.scanNextAt = prevNext
	}
	s.scanMu.Unlock()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "tarama ayarı kaydedilemedi")
		return
	}
	s.wakeUpdateScan()
	writeJSON(w, http.StatusOK, s.updateScanSnapshot())
}

func (s *Server) nextUpdateScanDelay() (time.Duration, bool) {
	s.scanMu.Lock()
	defer s.scanMu.Unlock()
	if s.scanCfg.IntervalMin <= 0 {
		return 0, false
	}
	if s.scanNextAt.IsZero() {
		return 0, true
	}
	if d := time.Until(s.scanNextAt); d > 0 {
		return d, true
	}
	return 0, true
}

func (s *Server) runAutoUpdateScan(ctx context.Context) {
	s.scanMu.Lock()
	iv := s.scanCfg.IntervalMin
	if iv <= 0 {
		s.scanNextAt = time.Time{}
		s.scanMu.Unlock()
		return
	}
	s.scanNextAt = time.Now().Add(time.Duration(iv) * time.Minute)
	s.scanMu.Unlock()

	scanCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	var errs []string
	if up := s.refreshUpdateCheck(scanCtx, true); up.Error != "" {
		errs = append(errs, "Alcove: "+up.Error)
	}
	pkg := system.CheckUpdates(scanCtx)
	s.pkgUpdateMu.Lock()
	s.pkgUpdateCache = &pkg
	s.pkgUpdateAt = time.Now()
	s.pkgUpdateMu.Unlock()
	if pkg.Error != "" {
		errs = append(errs, "Sistem: "+pkg.Error)
	}
	img := s.refreshImageUpdates(scanCtx, true)
	if img.Error != "" {
		errs = append(errs, "İmajlar: "+img.Error)
	} else if img.Errors > 0 {
		errs = append(errs, fmt.Sprintf("İmajlar: %d imaj okunamadı", img.Errors))
	}
	errs = append(errs, s.refreshCatalogForScan(scanCtx)...)

	if ctx.Err() != nil {
		return
	}
	now := time.Now()
	s.scanMu.Lock()
	s.scanLastAt = now
	s.scanCfg.LastScanAt = now.UTC().Format(time.RFC3339)
	s.scanCfg.LastError = strings.Join(errs, "; ")
	err := s.saveUpdateScanConfig(s.scanCfg)
	s.scanMu.Unlock()
	if err != nil {
		log.Printf("alcove: tarama zamanı kaydedilemedi: %v", err)
	}
}

// RunUpdateScanLoop scans Alcove version, system packages and container
// images at the configured interval. It wakes immediately when the schedule
// changes through the settings API.
func (s *Server) RunUpdateScanLoop(ctx context.Context) {
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for {
		delay, ok := s.nextUpdateScanDelay()
		if !ok {
			select {
			case <-ctx.Done():
				return
			case <-s.scanWake:
			}
			continue
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(delay)
		select {
		case <-ctx.Done():
			return
		case <-s.scanWake:
		case <-timer.C:
			s.runAutoUpdateScan(ctx)
		}
	}
}
