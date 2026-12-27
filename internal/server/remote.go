package server

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"

	"github.com/akdrhmz/alcove/internal/store"
	"github.com/akdrhmz/alcove/internal/terminal"
	"github.com/akdrhmz/alcove/internal/vnc"
)

func (s *Server) handleListDesktops(w http.ResponseWriter, _ *http.Request, _ store.Session) {
	writeJSON(w, http.StatusOK, map[string]any{
		"items":     s.store.ListDesktops(),
		"local_vnc": vnc.DetectLocalVNC(),
	})
}

func (s *Server) handleVNCWS(w http.ResponseWriter, r *http.Request, sess store.Session) {
	if s.cfg.DemoMode {
		writeErr(w, http.StatusForbidden, "demo modunda VNC kapalı")
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	var tcpAddr string
	switch id {
	case "local-5900":
		tcpAddr = "127.0.0.1:5900"
	case "local-5901":
		tcpAddr = "127.0.0.1:5901"
	default:
		if id == "" {
			writeErr(w, http.StatusBadRequest, "VNC bağlantı kimliği gerekli")
			return
		}
		var matched *store.RemoteDesktop
		desktops := s.store.ListDesktops()
		for i := range desktops {
			if desktops[i].ID == id {
				matched = &desktops[i]
				break
			}
		}
		if matched == nil {
			writeErr(w, http.StatusNotFound, "kayıtlı VNC bağlantısı bulunamadı")
			return
		}
		addr, err := vnc.ParseVNCAddr(matched.URL)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "bu bağlantı ham VNC (vnc://) değil")
			return
		}
		tcpAddr = addr
	}
	token := sess.Token
	vnc.ServeProxy(w, r, tcpAddr, func() bool {
		cur, ok := s.store.ValidateSession(token)
		if !ok || cur.Locked {
			return false
		}
		return !s.store.MustChangePasswordFor(cur.Username)
	})
}

func (s *Server) handleListSSHHosts(w http.ResponseWriter, _ *http.Request, _ store.Session) {
	writeJSON(w, http.StatusOK, map[string]any{"items": s.store.ListSSHHosts()})
}

func (s *Server) handleUpsertSSHHost(w http.ResponseWriter, r *http.Request, _ store.Session) {
	var h store.SSHHost
	if err := decodeJSON(w, r, &h, 16<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := s.store.UpsertSSHHost(h)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteSSHHost(w http.ResponseWriter, r *http.Request, _ store.Session) {
	if err := s.store.DeleteSSHHost(r.PathValue("id")); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleUpsertDesktop(w http.ResponseWriter, r *http.Request, _ store.Session) {
	var d store.RemoteDesktop
	if err := decodeJSON(w, r, &d, 16<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := s.store.UpsertDesktop(d)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteDesktop(w http.ResponseWriter, r *http.Request, _ store.Session) {
	if err := s.store.DeleteDesktop(r.PathValue("id")); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleTerminalStatus(w http.ResponseWriter, _ *http.Request, _ store.Session) {
	enabled := s.term != nil && s.term.Enabled()
	cwd := "/"
	if s.term != nil {
		cwd = s.term.DefaultCwd()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":     enabled,
		"default_cwd": cwd,
	})
}

func (s *Server) handleTerminalExec(w http.ResponseWriter, r *http.Request, _ store.Session) {
	if s.term == nil || !s.term.Enabled() {
		writeErr(w, http.StatusForbidden, "terminal devre dışı")
		return
	}
	var req terminal.ExecRequest
	if err := decodeJSON(w, r, &req, 16<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := s.term.Run(r.Context(), req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleTerminalWS(w http.ResponseWriter, r *http.Request, sess store.Session) {
	if s.term == nil || !s.term.Enabled() {
		writeErr(w, http.StatusForbidden, "terminal devre dışı")
		return
	}
	token := sess.Token
	// tokenHash sahiplik anahtarıdır: ?session=<id> ile devam eden bir kabuğa
	// yalnız aynı tarayıcı oturumu yeniden bağlanabilir (kimlik sızsa bile).
	tokenHash := sha256.Sum256([]byte(token))
	s.term.ServeWSWithAuth(w, r, terminal.WSAuth{
		Owner: hex.EncodeToString(tokenHash[:]),
		Valid: func() bool {
			cur, ok := s.store.ValidateSession(token)
			if !ok || cur.Locked {
				return false
			}
			return !s.store.MustChangePasswordFor(cur.Username)
		},
	})
}
