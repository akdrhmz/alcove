package server

import (
	"net/http"

	"github.com/akdrhmz/alcove/internal/catalog"
	"github.com/akdrhmz/alcove/internal/docker"
	"github.com/akdrhmz/alcove/internal/store"
)

func (s *Server) handleProjectLink(w http.ResponseWriter, r *http.Request, _ store.Session) {
	var body struct {
		Project   string `json:"project"`
		Source    string `json:"source"`
		AppID     string `json:"app_id"`
		Selection string `json:"selection"`
		ID        string `json:"id"`
	}
	if err := decodeJSON(w, r, &body, 4096); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	var err error
	if r.Method == http.MethodDelete {
		err = s.compose.Unlink(body.Project, body.ID)
	} else {
		_, known := catalog.Find(body.AppID)
		if body.Source != "curated" {
			known = s.community.HasPackage(body.Source, body.AppID)
		}
		if !known {
			writeErr(w, 400, "paket doğrulanamadı; kataloğu yenile")
			return
		}
		err = s.compose.Link(r.Context(), body.Project, body.Selection, docker.Origin{Source: body.Source, AppID: body.AppID})
	}
	if err != nil {
		writeErr(w, 409, err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
