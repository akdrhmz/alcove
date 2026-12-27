package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/akdrhmz/alcove/internal/store"
	"github.com/akdrhmz/alcove/internal/system"
)

func (s *Server) systemAdminPassword(w http.ResponseWriter, r *http.Request) (string, bool) {
	var body struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(w, r, &body, 4<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return "", false
	}
	pw := body.Password
	if strings.TrimSpace(pw) == "" {
		writeErr(w, http.StatusBadRequest, "yönetici parolası gerekli")
		return "", false
	}
	return pw, true
}

func (s *Server) handleSystemUpgrade(w http.ResponseWriter, r *http.Request, _ store.Session) {
	if s.cfg.DemoMode {
		writeErr(w, http.StatusForbidden, "demo modunda sistem güncellemesi kapalı")
		return
	}
	pw, ok := s.systemAdminPassword(w, r)
	if !ok {
		return
	}
	ip := s.clientIP(r)
	if !s.confirmLimit.allow(ip) {
		writeErr(w, http.StatusTooManyRequests, "çok fazla başarısız parola denemesi — birkaç dakika bekleyin")
		return
	}
	s.sysUpgradeMu.Lock()
	if s.sysUpgrading {
		s.sysUpgradeMu.Unlock()
		writeErr(w, http.StatusConflict, "sistem güncellemesi zaten çalışıyor")
		return
	}
	s.sysUpgrading = true
	s.sysUpgradeMu.Unlock()
	defer func() {
		s.sysUpgradeMu.Lock()
		s.sysUpgrading = false
		s.sysUpgradeMu.Unlock()
	}()

	jobID := s.jobs.Start("system-upgrade", "Sunucu paketleri güncelleniyor", "system")
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 6*time.Minute)
	defer cancel()
	out, err := system.UpgradePackages(ctx, pw)
	s.jobs.Finish(jobID, out, err)
	if err != nil {
		if errors.Is(err, system.ErrSudoPasswordWrong) {
			s.confirmLimit.recordFail(ip)
		}
		writeErr(w, http.StatusBadRequest, "güncelleme başarısız: "+err.Error())
		return
	}
	s.confirmLimit.reset(ip)
	s.pkgUpdateMu.Lock()
	s.pkgUpdateCache = nil
	s.pkgUpdateMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "output": out})
}

func (s *Server) handleSystemReboot(w http.ResponseWriter, r *http.Request, _ store.Session) {
	if s.cfg.DemoMode {
		writeErr(w, http.StatusForbidden, "demo modunda yeniden başlatma kapalı")
		return
	}
	pw, ok := s.systemAdminPassword(w, r)
	if !ok {
		return
	}
	ip := s.clientIP(r)
	if !s.confirmLimit.allow(ip) {
		writeErr(w, http.StatusTooManyRequests, "çok fazla başarısız parola denemesi — birkaç dakika bekleyin")
		return
	}
	jobID := s.jobs.Start("system-reboot", "Sunucu yeniden başlatılıyor", "system")
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 20*time.Second)
	defer cancel()
	err := system.RebootHost(ctx, pw)
	s.jobs.Finish(jobID, "", err)
	if err != nil {
		if errors.Is(err, system.ErrSudoPasswordWrong) {
			s.confirmLimit.recordFail(ip)
		}
		writeErr(w, http.StatusBadRequest, "yeniden başlatma başarısız: "+err.Error())
		return
	}
	s.confirmLimit.reset(ip)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
