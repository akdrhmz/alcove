package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/akdrhmz/alcove/internal/catalog"
	"github.com/akdrhmz/alcove/internal/docker"
	"github.com/akdrhmz/alcove/internal/store"
)

func (s *Server) handleContainers(w http.ResponseWriter, r *http.Request, sess store.Session) {
	list, err := s.docker.Containers(r.Context())
	if err == nil {
		s.ensureProxySync(r.Context())
		proxy := s.npmProxyMap()
		for i := range list {
			if u, ok := proxy[list[i].ID]; ok {
				list[i].ProxyURL = u
			}
		}
	}
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"items": []docker.Container{},
			"error": err.Error(),
		})
		return
	}
	if !s.isAdminSession(sess) {
		access, ok := s.accessFor(sess)
		if !ok {
			writeErr(w, http.StatusForbidden, "hesap izinleri okunamadı")
			return
		}
		filtered := make([]docker.Container, 0, len(list))
		for _, c := range list {
			if memberSeesApp(access.Apps, c.Name, c.ComposeProject) {
				filtered = append(filtered, c)
			}
		}
		list = filtered
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": list,
	})
}

// memberCanAccessContainer reports whether a family member is assigned the
// container or its compose project. Administrators always pass.
func (s *Server) memberCanAccessContainer(r *http.Request, sess store.Session, id string) bool {
	if s.isAdminSession(sess) {
		return true
	}
	access, ok := s.accessFor(sess)
	if !ok {
		return false
	}
	list, err := s.docker.Containers(r.Context())
	if err != nil {
		return false
	}
	for _, c := range list {
		if c.ID == id || c.Name == id {
			return memberSeesApp(access.Apps, c.Name, c.ComposeProject)
		}
	}
	return false
}

func (s *Server) handleContainerAction(w http.ResponseWriter, r *http.Request, _ store.Session) {
	id := r.PathValue("id")
	action := r.PathValue("action")
	// İstemci bağlantısı kopsa da (telefon ekranı vb.) işlem yarıda kalmasın.
	actCtx, actCancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*time.Minute)
	defer actCancel()
	if err := s.docker.Action(actCtx, id, action); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id, "action": action})
}

func (s *Server) handleContainerInspect(w http.ResponseWriter, r *http.Request, sess store.Session) {
	if !s.memberCanAccessContainer(r, sess, r.PathValue("id")) {
		writeErr(w, http.StatusForbidden, "bu uygulamaya erişim izniniz yok")
		return
	}
	detail, err := s.docker.Inspect(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.isAdminSession(sess) {
		detail = redactContainerDetailForMember(detail)
	}
	writeJSON(w, http.StatusOK, detail)
}

// redactContainerDetailForMember strips secrets from the inspect response for
// non-admin sessions: environment values, the command line and any label that
// looks like it carries a credential are masked.
func redactContainerDetailForMember(d docker.ContainerDetail) docker.ContainerDetail {
	if len(d.Env) > 0 {
		masked := make([]string, 0, len(d.Env))
		for _, kv := range d.Env {
			name, _, _ := strings.Cut(kv, "=")
			masked = append(masked, name+"=***")
		}
		d.Env = masked
	}
	d.Cmd = nil
	if len(d.Labels) > 0 {
		labels := make(map[string]string, len(d.Labels))
		for k, v := range d.Labels {
			if looksSensitiveKey(k) {
				v = "***"
			}
			labels[k] = v
		}
		d.Labels = labels
	}
	return d
}

func looksSensitiveKey(key string) bool {
	lk := strings.ToLower(key)
	for _, s := range []string{"pass", "secret", "token", "key", "credential", "auth"} {
		if strings.Contains(lk, s) {
			return true
		}
	}
	return false
}

func (s *Server) handleContainerLogs(w http.ResponseWriter, r *http.Request, sess store.Session) {
	if !s.memberCanAccessContainer(r, sess, r.PathValue("id")) {
		writeErr(w, http.StatusForbidden, "bu uygulamaya erişim izniniz yok")
		return
	}
	tail := 250
	if raw := r.URL.Query().Get("tail"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 5000 {
			tail = n
		}
	}
	ts := r.URL.Query().Get("timestamps") == "1" || r.URL.Query().Get("timestamps") == "true"
	text, err := s.docker.Logs(r.Context(), r.PathValue("id"), tail, ts)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"logs": text})
}

func (s *Server) handleContainerStats(w http.ResponseWriter, r *http.Request, sess store.Session) {
	if !s.memberCanAccessContainer(r, sess, r.PathValue("id")) {
		writeErr(w, http.StatusForbidden, "bu uygulamaya erişim izniniz yok")
		return
	}
	st, err := s.docker.Stats(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleListStacks(w http.ResponseWriter, r *http.Request, sess store.Session) {
	if r.URL.Query().Get("refresh") == "1" {
		s.refreshCatalogLists(r.Context())
	}
	stacks, err := s.compose.ListStacks(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	stacksDir := s.cfg.StacksDir
	if !s.isAdminSession(sess) {
		access, ok := s.accessFor(sess)
		if !ok {
			writeErr(w, http.StatusForbidden, "hesap izinleri okunamadı")
			return
		}
		filtered := make([]docker.Stack, 0, len(stacks))
		for _, st := range stacks {
			if memberSeesApp(access.Apps, st.Name) {
				filtered = append(filtered, st)
			}
		}
		stacks = filtered
		stacksDir = ""
	} else {
		s.annotateCatalogUpdates(r.Context(), stacks)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":      stacks,
		"stacks_dir": stacksDir,
	})
}

func (s *Server) handleReadStack(w http.ResponseWriter, r *http.Request, sess store.Session) {
	name := r.PathValue("name")
	if !s.isAdminSession(sess) {
		access, ok := s.accessFor(sess)
		if !ok || !memberSeesApp(access.Apps, name) {
			writeErr(w, http.StatusForbidden, "bu uygulamaya erişim izniniz yok")
			return
		}
	}
	content, draft, external, err := s.compose.ReadComposeForManage(r.Context(), name)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "compose": content, "draft": draft, "external": external})
}

func (s *Server) handleSaveStack(w http.ResponseWriter, r *http.Request, _ store.Session) {
	name := r.PathValue("name")
	var body struct {
		Compose    string         `json:"compose"`
		Deploy     bool           `json:"deploy"`
		CreateOnly bool           `json:"create_only"`
		Origin     *docker.Origin `json:"origin"`
	}
	if err := decodeJSON(w, r, &body, 512<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if o := body.Origin; o != nil {
		if !body.CreateOnly || !body.Deploy || o.WebPort != 0 || (o.Source != "casaos" && o.Source != "umbrel" && o.Source != "runtipi") || !communityID.MatchString(o.AppID) {
			writeErr(w, http.StatusBadRequest, "geçersiz topluluk paketi")
			return
		}
		// Never trust a client-supplied version or attribute edits to the publisher.
		o.TemplateVersion = s.community.PreviewVersion(o.Source, o.AppID, body.Compose)
	}
	s.saveStack(w, r, name, body.Compose, body.Deploy, body.CreateOnly, body.Origin, "", "")
}

func (s *Server) saveStack(w http.ResponseWriter, r *http.Request, name, content string, deploy, createOnly bool, origin *docker.Origin, jobKind, jobTitle string) {
	var jobID string
	if deploy && s.jobs != nil {
		if jobKind == "" {
			if origin != nil {
				jobKind = "install"
			} else {
				jobKind = "stack-up"
			}
		}
		if jobTitle == "" {
			if origin != nil {
				jobTitle = name + " kuruluyor"
			} else {
				jobTitle = name + ": up"
			}
		}
		jobID = s.jobs.Start(jobKind, jobTitle, name)
	}
	var savedPath, out string
	var err error
	opCtx, opCancel := context.WithTimeout(context.WithoutCancel(r.Context()), 20*time.Minute)
	defer opCancel()
	switch {
	case origin != nil:
		savedPath, out, err = s.compose.Install(opCtx, name, content, *origin)
	case createOnly:
		savedPath, out, err = s.compose.CreateCompose(opCtx, name, content, deploy)
	default:
		savedPath, out, err = s.compose.SaveComposeForManage(opCtx, name, content, deploy)
	}
	if jobID != "" {
		s.jobs.Finish(jobID, out, err)
	}
	if errors.Is(err, docker.ErrProjectExists) {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if deploy {
		s.invalidateImageUpdates()
	}
	payload := map[string]any{
		"ok":     true,
		"name":   name,
		"path":   savedPath,
		"output": out,
	}
	if deploy && origin != nil {
		vCtx, vCancel := context.WithTimeout(context.WithoutCancel(r.Context()), 45*time.Second)
		v := s.verifyInstall(vCtx, name, origin.AppID, origin.WebPort)
		vCancel()
		payload["verification"] = v
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleStackVerify(w http.ResponseWriter, r *http.Request, _ store.Session) {
	name := r.PathValue("name")
	if !docker.ValidStackName(name) {
		writeErr(w, http.StatusBadRequest, "geçersiz proje adı")
		return
	}
	stacks, err := s.compose.ListStacks(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	var found *docker.Stack
	for i := range stacks {
		if stacks[i].Name == name {
			found = &stacks[i]
			break
		}
	}
	if found == nil {
		writeErr(w, http.StatusNotFound, "proje bulunamadı")
		return
	}
	appID := ""
	if found.Install != nil {
		appID = found.Install.AppID
	}
	v := s.verifyInstall(r.Context(), name, appID, found.WebPort)
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleDeleteStack(w http.ResponseWriter, r *http.Request, _ store.Session) {
	name := r.PathValue("name")
	delCtx, delCancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Minute)
	defer delCancel()
	if err := s.compose.DeleteStack(delCtx, name); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func stackActionJobKind(action string) string {
	switch action {
	case "up":
		return "stack-up"
	case "update":
		return "stack-update"
	case "down":
		return "stack-down"
	case "start":
		return "stack-start"
	default:
		return "other"
	}
}

func (s *Server) handleStackAction(w http.ResponseWriter, r *http.Request, _ store.Session) {
	name := r.PathValue("name")
	action := r.PathValue("action")
	jobID := s.jobs.Start(stackActionJobKind(action), name+": "+action, name)
	opCtx, opCancel := context.WithTimeout(context.WithoutCancel(r.Context()), 20*time.Minute)
	defer opCancel()
	var out string
	var err error
	if action == "update" {
		if template, latest, ok := s.catalogUpgradeFor(opCtx, name); ok {
			out, err = s.compose.UpgradeStackImages(opCtx, name, template, latest)
		} else {
			out, err = s.compose.UpdateStack(opCtx, name, action)
		}
	} else {
		out, err = s.compose.UpdateStack(opCtx, name, action)
	}
	s.jobs.Finish(jobID, out, err)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.invalidateImageUpdates()
	payload := map[string]any{"ok": true, "output": out}
	if action == "update" {
		vCtx, vCancel := context.WithTimeout(context.WithoutCancel(r.Context()), 45*time.Second)
		payload["verification"] = s.verifyUpdatedStack(vCtx, name)
		vCancel()
	}
	writeJSON(w, http.StatusOK, payload)
}

// verifyUpdatedStack runs the same local readiness probe after an update and
// returns an explicit unverifiable state when the app has no measurable probe.
func (s *Server) verifyUpdatedStack(ctx context.Context, name string) installVerification {
	stacks, err := s.compose.ListStacks(ctx)
	if err != nil {
		return verification("unverified", "Güncelleme sonrası sağlık durumu okunamadı: "+err.Error())
	}
	for _, st := range stacks {
		if st.Name != name {
			continue
		}
		appID := ""
		if st.Install != nil {
			appID = st.Install.AppID
		}
		vctx, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		return s.verifyInstall(vctx, name, appID, st.WebPort)
	}
	return verification("unverified", "Güncelleme sonrası yığın bulunamadı; sağlık doğrulanamadı.")
}

func (s *Server) handleCatalog(w http.ResponseWriter, r *http.Request, _ store.Session) {
	items := catalog.All()
	source := "bundled"
	stale := false
	var fetchedAt time.Time
	if s.community != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		remote, _, at, err := s.community.AlcoveCatalog(ctx, r.URL.Query().Get("refresh") == "1")
		cancel()
		if len(remote) > 0 {
			items, source, fetchedAt = remote, "github", at
			stale = err != nil
		} else if err != nil {
			stale = true
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":      items,
		"stacks_dir": s.cfg.StacksDir,
		"source":     source,
		"stale":      stale,
		"fetched_at": fetchedAt,
	})
}

func (s *Server) handleCatalogInstall(w http.ResponseWriter, r *http.Request, _ store.Session) {
	id := r.PathValue("id")
	tpl, revision, remote := catalog.AppTemplate{}, "", false
	if s.community != nil {
		tpl, revision, remote = s.community.AlcoveTemplate(id)
	}
	if !remote {
		var ok bool
		tpl, ok = catalog.Find(id)
		if !ok {
			writeErr(w, http.StatusNotFound, "uygulama şablonu bulunamadı")
			return
		}
	}
	var body struct {
		StackName string `json:"stack_name"`
		Port      int    `json:"port"`
		DataDir   string `json:"data_dir"`
		Compose   string `json:"compose"`
	}
	if err := decodeJSON(w, r, &body, 512<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	name := strings.TrimSpace(body.StackName)
	if name == "" {
		name = tpl.ID
	}
	if strings.Contains(tpl.Compose, "{{DATA_DIR") || tpl.ID == "jellyfin" {
		if err := catalog.ValidateDataDir(body.DataDir); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if _, hasField := catalog.DataDirFieldFor(tpl.ID); hasField {
		if err := catalog.ValidateDataDir(body.DataDir); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	rendered := catalog.RenderCompose(tpl, body.Port, body.DataDir)
	rendered = catalog.ApplyAppDataDir(rendered, tpl.ID, body.DataDir)
	composeYAML := strings.TrimSpace(body.Compose)
	if composeYAML == "" {
		composeYAML = rendered
	}
	version := ""
	if strings.TrimSpace(composeYAML) == strings.TrimSpace(rendered) {
		version = catalog.TemplateRevision
		if remote && revision != "" {
			version = revision
		}
	}
	if body.Port < 0 || body.Port > 65535 {
		writeErr(w, http.StatusBadRequest, "geçersiz web portu")
		return
	}
	if tpl.ID == "immich" {
		prepared, err := immichSetup(composeYAML)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		composeYAML = prepared
	}
	port := body.Port
	if port == 0 {
		port = tpl.DefaultPort
	}
	s.saveStack(w, r, name, composeYAML, true, true, &docker.Origin{Source: "curated", AppID: tpl.ID, WebPort: port, TemplateVersion: version}, "install", tpl.Name+" kuruluyor")
}

func (s *Server) handleImages(w http.ResponseWriter, r *http.Request, _ store.Session) {
	items, err := s.docker.Images(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleRemoveImage(w http.ResponseWriter, r *http.Request, _ store.Session) {
	if err := s.docker.RemoveImage(r.Context(), r.PathValue("id")); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handlePruneImages(w http.ResponseWriter, r *http.Request, _ store.Session) {
	jobID := s.jobs.Start("prune", "Kullanılmayan imajlar temizleniyor", "images")
	pruneCtx, pruneCancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Minute)
	defer pruneCancel()
	reclaimed, err := s.docker.PruneImages(pruneCtx)
	if err != nil {
		s.jobs.Finish(jobID, "", err)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.jobs.Finish(jobID, fmt.Sprintf("Temizlenen alan: %d bayt", reclaimed), nil)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "reclaimed_bytes": reclaimed})
}

func (s *Server) handleVolumes(w http.ResponseWriter, r *http.Request, _ store.Session) {
	items, err := s.docker.Volumes(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleRemoveVolume(w http.ResponseWriter, r *http.Request, _ store.Session) {
	name := r.PathValue("name")
	if err := s.docker.RemoveVolume(r.Context(), name); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handlePruneVolumes(w http.ResponseWriter, r *http.Request, _ store.Session) {
	pruneCtx, pruneCancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Minute)
	defer pruneCancel()
	reclaimed, err := s.docker.PruneVolumes(pruneCtx)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "reclaimed_bytes": reclaimed})
}

func (s *Server) handleNetworks(w http.ResponseWriter, r *http.Request, _ store.Session) {
	items, err := s.docker.Networks(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// ---- Community App Store & Compose URL Import ----

func (s *Server) handleCommunityList(w http.ResponseWriter, r *http.Request, _ store.Session) {
	source := r.URL.Query().Get("source")
	if source == "" {
		source = "casaos"
	}
	items, fetchedAt, err := s.community.List(r.Context(), source, r.URL.Query().Get("refresh") == "1")
	if err != nil && len(items) == 0 {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"source": source, "items": items, "fetched_at": fetchedAt, "stale": err != nil})
}

func (s *Server) handleCommunityVersion(w http.ResponseWriter, r *http.Request, _ store.Session) {
	v, err := s.community.Version(r.Context(), r.PathValue("source"), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadGateway, "sürüm okunamadı")
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=1800")
	writeJSON(w, http.StatusOK, map[string]string{"version": v})
}

func (s *Server) handleCommunityDetail(w http.ResponseWriter, r *http.Request, _ store.Session) {
	detail, err := s.community.CachedDetail(r.Context(), r.PathValue("source"), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleCustomCatalog(w http.ResponseWriter, r *http.Request, _ store.Session) {
	rawURL := strings.TrimSpace(r.URL.Query().Get("url"))
	if rawURL == "" {
		writeErr(w, http.StatusBadRequest, "kaynak adresi gerekli")
		return
	}
	cat, err := s.community.CustomCatalog(r.Context(), rawURL, r.URL.Query().Get("refresh") == "1")
	if err != nil && len(cat.Items) == 0 {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":       cat.Name,
		"revision":   cat.Revision,
		"items":      cat.Items,
		"fetched_at": cat.FetchedAt,
		"stale":      err != nil,
	})
}

func (s *Server) handleCustomDetail(w http.ResponseWriter, r *http.Request, _ store.Session) {
	rawURL := strings.TrimSpace(r.URL.Query().Get("url"))
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if rawURL == "" || id == "" {
		writeErr(w, http.StatusBadRequest, "kaynak adresi ve uygulama kimliği gerekli")
		return
	}
	detail, err := s.community.CustomDetail(r.Context(), rawURL, id)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleImportComposeURL(w http.ResponseWriter, r *http.Request, _ store.Session) {
	var body struct {
		URL string `json:"url"`
	}
	if err := decodeJSON(w, r, &body, 8<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	name, compose, err := s.community.ImportComposeURL(r.Context(), body.URL)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"stack_name": name,
		"compose":    compose,
	})
}
