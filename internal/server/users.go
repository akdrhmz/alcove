package server

import (
	"context"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/akdrhmz/alcove/internal/files"
	"github.com/akdrhmz/alcove/internal/store"
)

// ---- User management endpoints (administrator only) ----

func (s *Server) handleListUsers(w http.ResponseWriter, _ *http.Request, _ store.Session) {
	users := s.store.ListUsers()
	folders := s.userFolderOptions()
	seen := make(map[string]bool, len(folders))
	for _, opt := range folders {
		seen[opt["path"]] = true
	}
	for _, u := range users {
		for _, f := range u.Folders {
			if f == "" || strings.HasPrefix(strings.TrimSpace(f), "!") || seen[f] {
				continue
			}
			seen[f] = true
			folders = append(folders, map[string]string{"path": f, "label": f})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":   users,
		"folders": folders,
		"apps":    s.userAppOptions(),
	})
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request, _ store.Session) {
	var body struct {
		Username string   `json:"username"`
		Password string   `json:"password"`
		Folders  []string `json:"folders"`
		Apps     []string `json:"apps"`
	}
	if err := decodeJSON(w, r, &body, 32<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	info, err := s.store.CreateFamilyUser(body.Username, body.Password, body.Folders, body.Apps)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"user": info})
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request, _ store.Session) {
	username := strings.TrimSpace(r.PathValue("username"))
	var body struct {
		Folders []string `json:"folders"`
		Apps    []string `json:"apps"`
	}
	if err := decodeJSON(w, r, &body, 32<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	info, err := s.store.UpdateFamilyUserAccess(username, body.Folders, body.Apps)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": info})
}

func (s *Server) handleSuspendUser(w http.ResponseWriter, r *http.Request, _ store.Session) {
	username := strings.TrimSpace(r.PathValue("username"))
	var body struct {
		Disabled bool `json:"disabled"`
	}
	if err := decodeJSON(w, r, &body, 4<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	info, err := s.store.SetFamilyUserDisabled(username, body.Disabled)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": info})
}

func (s *Server) handleResetUserPassword(w http.ResponseWriter, r *http.Request, _ store.Session) {
	username := strings.TrimSpace(r.PathValue("username"))
	var body struct {
		NewPassword string `json:"new_password"`
	}
	if err := decodeJSON(w, r, &body, 8<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.ResetFamilyUserPassword(username, body.NewPassword); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleRevokeUserSessions(w http.ResponseWriter, r *http.Request, _ store.Session) {
	username := strings.TrimSpace(r.PathValue("username"))
	if err := s.store.RevokeSessionsFor(username); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request, _ store.Session) {
	username := strings.TrimSpace(r.PathValue("username"))
	if err := s.store.DeleteFamilyUser(username); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// userFolderOptions lists directories inside ALCOVE_FILES_ROOT for assigning
// to family members. "." represents the whole files root and is shown first.
func (s *Server) userFolderOptions() []map[string]string {
	out := []map[string]string{{"path": ".", "label": "Tüm dosyalar (kök)"}}
	if s.files == nil {
		return out
	}
	root := s.files.Root()
	if root == "" || root == "/" {
		return out
	}
	const maxDepth, maxItems = 5, 240
	var walk func(dir, rel string, depth int)
	walk = func(dir, rel string, depth int) {
		if depth > maxDepth || len(out) >= maxItems {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			childRel := e.Name()
			if rel != "" {
				childRel = rel + "/" + e.Name()
			}
			// Skip symlinked directories while building options; the files
			// manager rejects symlink escapes at access time regardless.
			if info, err := e.Info(); err != nil || info.Mode()&os.ModeSymlink != 0 {
				continue
			}
			out = append(out, map[string]string{"path": childRel, "label": childRel})
			if len(out) >= maxItems {
				return
			}
			walk(filepath.Join(dir, e.Name()), childRel, depth+1)
		}
	}
	walk(root, "", 1)
	return out
}

// userAppOptions collects container and project names that can be assigned to
// a member. It never exposes secrets; only visible names are listed.
func (s *Server) userAppOptions() []string {
	seen := map[string]bool{}
	var out []string
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || len([]rune(name)) > 80 {
			return
		}
		key := strings.ToLower(name)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, name)
	}
	if s.compose != nil {
		if stacks, err := s.compose.ListStacks(context.Background()); err == nil {
			for _, st := range stacks {
				add(st.Name)
			}
		}
	}
	if s.docker != nil {
		if list, err := s.docker.Containers(context.Background()); err == nil {
			for _, c := range list {
				add(c.Name)
				add(c.ComposeProject)
			}
		}
	}
	// Keep any already-assigned names visible even if their container is down.
	for _, u := range s.store.ListUsers() {
		for _, a := range u.Apps {
			add(a)
		}
	}
	sort.Strings(out)
	return out
}

// ---- File / app authorization helpers ----

func (s *Server) isAdminSession(sess store.Session) bool {
	return s.store.IsAdminUsername(sess.Username)
}

func (s *Server) accessFor(sess store.Session) (store.UserAccess, bool) {
	return s.store.UserAccessFor(sess.Username)
}

// memberMountAllowed limits family members to the default files root. System
// disks are only reachable by the administrator.
func (s *Server) memberMountAllowed(mount string) bool {
	mount = strings.TrimSpace(mount)
	if mount == "" {
		return true
	}
	return s.cfg.FilesRoot != "" && filepath.Clean(mount) == filepath.Clean(s.cfg.FilesRoot)
}

// requireFilePath verifies that a family member may touch rel (read or write)
// on mount. Administrators always pass. It writes the 403 response and returns
// false when access is denied.
func (s *Server) requireFilePath(w http.ResponseWriter, sess store.Session, mount, rel string) bool {
	if s.isAdminSession(sess) {
		return true
	}
	if !s.memberMountAllowed(mount) {
		writeErr(w, http.StatusForbidden, "bu disk yalnız yöneticiye açık")
		return false
	}
	access, ok := s.accessFor(sess)
	if !ok {
		writeErr(w, http.StatusForbidden, "hesap izinleri okunamadı")
		return false
	}
	if len(access.Folders) == 0 {
		writeErr(w, http.StatusForbidden, "hesabınıza atanmış klasör yok — yöneticiden izin isteyin")
		return false
	}
	if !s.memberPathPolicyAllows(access.Folders, rel) {
		writeErr(w, http.StatusForbidden, "bu klasöre erişim izniniz yok")
		return false
	}
	if !s.memberRealPathAllowed(access.Folders, rel) {
		writeErr(w, http.StatusForbidden, "bu klasöre erişim izniniz yok")
		return false
	}
	return true
}

// resolveMemberRealRel resolves symlinks (walking up to the deepest existing
// ancestor for non-existent targets) and canonicalizes on-disk casing under
// the files root. It returns ("", false) when the path cannot be resolved or
// escapes the files root.
func (s *Server) resolveMemberRealRel(rel string) (string, bool) {
	if s.files == nil {
		return rel, true
	}
	full, _, err := s.files.Resolve(rel)
	if err != nil {
		return "", false
	}
	root := filepath.Clean(s.files.Root())
	probe := full
	var suffix []string
	real := ""
	for {
		if _, lerr := os.Lstat(probe); lerr == nil {
			resolved, rerr := filepath.EvalSymlinks(probe)
			if rerr != nil {
				return "", false
			}
			real = resolved
			break
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			return "", false
		}
		suffix = append([]string{filepath.Base(probe)}, suffix...)
		probe = parent
	}
	real = filepath.Join(append([]string{real}, suffix...)...)
	relReal, err := filepath.Rel(root, real)
	if err != nil || relReal == ".." || strings.HasPrefix(relReal, ".."+string(os.PathSeparator)) {
		return "", false
	}
	if canon, ok := canonicalOnDiskRel(root, real); ok {
		return canon, true
	}
	if relReal == "." {
		relReal = ""
	}
	return filepath.ToSlash(relReal), true
}

// memberRealPathAllowed checks the symlink-resolved target too, so a symlink
// inside an assigned folder cannot point at an administrator-only folder in
// the same files root.
func (s *Server) memberRealPathAllowed(folders []string, rel string) bool {
	if s.files == nil {
		return true
	}
	realRel, ok := s.resolveMemberRealRel(rel)
	if !ok {
		return false
	}
	return store.MemberPathAllowed(folders, realRel)
}

// canonicalOnDiskRel replaces each existing component of full (which must sit
// under root) with the actual on-disk directory entry name, matching
// case-insensitively when the filesystem does. For a non-existent leaf/suffix
// being created or uploaded, the canonicalized prefix found so far is kept and
// the remaining segments are appended verbatim.
func canonicalOnDiskRel(root, full string) (string, bool) {
	rel, err := filepath.Rel(root, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", false
	}
	cur := root
	segs := strings.Split(filepath.ToSlash(rel), "/")
	for i, seg := range segs {
		if seg == "" || seg == "." {
			continue
		}
		entries, rerr := os.ReadDir(cur)
		if rerr != nil {
			return "", false
		}
		found := ""
		for _, e := range entries {
			if e.Name() == seg {
				found = e.Name()
				break
			}
			if found == "" && segmentFoldEqual(e.Name(), seg) {
				found = e.Name()
			}
		}
		if found == "" {
			for _, rest := range segs[i:] {
				if rest == "" || rest == "." {
					continue
				}
				cur = filepath.Join(cur, rest)
			}
			break
		}
		cur = filepath.Join(cur, found)
	}
	out, err := filepath.Rel(root, cur)
	if err != nil {
		return "", false
	}
	if out == "." {
		return "", true
	}
	return filepath.ToSlash(out), true
}

func segmentFoldEqual(a, b string) bool {
	if strings.EqualFold(a, b) {
		return true
	}
	return strings.ToLowerSpecial(unicode.TurkishCase, a) == strings.ToLowerSpecial(unicode.TurkishCase, b)
}

// memberPathPolicyAllows applies the member's include/exclude rules to both
// the requested spelling and the actual on-disk spelling of rel.
func (s *Server) memberPathPolicyAllows(folders []string, rel string) bool {
	if !store.MemberPathAllowed(folders, rel) {
		return false
	}
	if s.files == nil {
		return true
	}
	full, norm, err := s.files.Resolve(rel)
	if err != nil {
		return false
	}
	if norm == "" {
		return true
	}
	if canon, ok := canonicalOnDiskRel(filepath.Clean(s.files.Root()), full); ok && canon != norm {
		return store.MemberPathAllowed(folders, canon)
	}
	return true
}

// requireFileTree denies recursive operations (move, rename, copy, zip,
// share, extract, delete) on a path whose subtree contains an administrator
// exclusion for this member: the operation would touch excluded data.
func (s *Server) requireFileTree(w http.ResponseWriter, sess store.Session, rel string) bool {
	if s.isAdminSession(sess) {
		return true
	}
	access, ok := s.accessFor(sess)
	if !ok {
		writeErr(w, http.StatusForbidden, "hesap izinleri okunamadı")
		return false
	}
	if store.MemberSubtreeExcluded(access.Folders, rel) {
		writeErr(w, http.StatusForbidden, "bu klasörün altında hariç tutulan klasör var; işlem yapılamaz")
		return false
	}
	if s.files != nil {
		realRel, ok := s.resolveMemberRealRel(rel)
		if !ok {
			writeErr(w, http.StatusForbidden, "bu klasöre erişim izniniz yok")
			return false
		}
		if store.MemberSubtreeExcluded(access.Folders, realRel) {
			writeErr(w, http.StatusForbidden, "bu klasörün altında hariç tutulan klasör var; işlem yapılamaz")
			return false
		}
	}
	return true
}

func (s *Server) requireFilePaths(w http.ResponseWriter, sess store.Session, mount string, paths ...string) bool {
	for _, p := range paths {
		if !s.requireFilePath(w, sess, mount, p) {
			return false
		}
	}
	return true
}

// memberParent returns the breadcrumb parent without revealing folders outside
// the member's assigned roots. An assigned folder's parent is the synthetic
// root (""); a disallowed parent also becomes "".
func memberParent(folders []string, rel string) string {
	rel = strings.ReplaceAll(rel, "\\", "/")
	clean := strings.Trim(path.Clean("/"+rel), "/")
	if clean == "" || clean == "." {
		return ""
	}
	if store.IsMemberRoot(folders, clean) {
		return ""
	}
	parent := path.Dir(clean)
	if parent == "." {
		return ""
	}
	if !store.MemberPathAllowed(folders, parent) {
		return ""
	}
	return parent
}

func (s *Server) memberRootListing(fm *files.Manager, folders []string) files.Listing {
	rootList, _ := fm.List("")
	listing := files.Listing{
		Root:      "",
		Path:      "",
		Parent:    "",
		Entries:   []files.Entry{},
		DiskTotal: rootList.DiskTotal,
		DiskFree:  rootList.DiskFree,
	}
	seen := map[string]bool{}
	for _, folder := range folders {
		folder = strings.TrimSpace(strings.ReplaceAll(folder, "\\", "/"))
		if strings.HasPrefix(folder, "!") || folder == "" || folder == "." {
			continue
		}
		folder = strings.TrimPrefix(path.Clean("/"+folder), "/")
		if folder == "" || seen[folder] {
			continue
		}
		seen[folder] = true
		full, norm, err := fm.Resolve(folder)
		if err != nil {
			continue
		}
		info, err := os.Stat(full)
		if err != nil || !info.IsDir() {
			continue
		}
		listing.Entries = append(listing.Entries, files.Entry{
			Name:    norm,
			Path:    norm,
			IsDir:   true,
			ModTime: info.ModTime().Unix(),
			Kind:    "dir",
		})
	}
	sort.Slice(listing.Entries, func(i, j int) bool {
		return listing.Entries[i].Name < listing.Entries[j].Name
	})
	return listing
}

// memberPlaces lists the member's assigned folders in the Files quick access.
func (s *Server) memberPlaces(folders []string) []files.Place {
	out := make([]files.Place, 0, len(folders))
	for _, folder := range folders {
		folder = strings.TrimSpace(strings.ReplaceAll(folder, "\\", "/"))
		if strings.HasPrefix(folder, "!") {
			continue
		}
		if folder == "." {
			out = append(out, files.Place{Name: "Dosyalar", Path: "", Icon: "folder"})
			continue
		}
		folder = strings.TrimPrefix(path.Clean("/"+folder), "/")
		if folder == "" {
			continue
		}
		out = append(out, files.Place{Name: folder, Path: folder, Icon: "folder"})
	}
	return out
}

// memberIncludedFolders returns only include roots (drops "!" exclusions).
func memberIncludedFolders(folders []string) []string {
	out := make([]string, 0, len(folders))
	for _, f := range folders {
		f = strings.TrimSpace(strings.ReplaceAll(f, "\\", "/"))
		if f != "" && !strings.HasPrefix(f, "!") {
			out = append(out, f)
		}
	}
	return out
}

// memberSeesApp reports whether a container/stack name is assigned to a member.
func memberSeesApp(apps []string, names ...string) bool {
	for _, app := range apps {
		for _, name := range names {
			if strings.EqualFold(strings.TrimSpace(app), strings.TrimSpace(name)) {
				return true
			}
		}
	}
	return false
}
