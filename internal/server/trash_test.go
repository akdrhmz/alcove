package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestFilesDeleteMovesToTrashAndRestore(t *testing.T) {
	srv, h := newTestServer(t)
	cookie, csrf := setupTestAdminCookieAndCSRF(t, h)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, uploadRequest(t, "/api/files/upload?path=", "notlar.txt", "ilk", cookie, csrf))
	if rec.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body.String())
	}

	del := httptest.NewRequest(http.MethodDelete, "http://localhost:8080/api/files?path=notlar.txt", nil)
	del.AddCookie(cookie)
	del.Header.Set("X-CSRF-Token", csrf)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, del)
	if rec.Code != http.StatusOK {
		t.Fatalf("trash delete: %d %s", rec.Code, rec.Body.String())
	}
	var deleted struct {
		Trashed bool   `json:"trashed"`
		ID      string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &deleted); err != nil || !deleted.Trashed || deleted.ID == "" {
		t.Fatalf("trash delete response: %s (%v)", rec.Body.String(), err)
	}
	if _, err := os.Stat(filepath.Join(srv.cfg.FilesRoot, "notlar.txt")); !os.IsNotExist(err) {
		t.Fatalf("file should be moved out of files root: %v", err)
	}

	listed := httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/files/trash", nil)
	listed.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, listed)
	if rec.Code != http.StatusOK {
		t.Fatalf("trash list: %d %s", rec.Code, rec.Body.String())
	}
	var list struct {
		Items []trashMeta `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Items) != 1 || list.Items[0].Name != "notlar.txt" || list.Items[0].OriginalPath != "notlar.txt" {
		t.Fatalf("trash list mismatch: %s (%v)", rec.Body.String(), err)
	}

	body, _ := json.Marshal(map[string]string{"id": deleted.ID})
	restore := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/files/trash/restore", bytes.NewReader(body))
	restore.Header.Set("Content-Type", "application/json")
	restore.AddCookie(cookie)
	restore.Header.Set("X-CSRF-Token", csrf)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, restore)
	if rec.Code != http.StatusOK {
		t.Fatalf("trash restore: %d %s", rec.Code, rec.Body.String())
	}
	got, err := os.ReadFile(filepath.Join(srv.cfg.FilesRoot, "notlar.txt"))
	if err != nil || string(got) != "ilk" {
		t.Fatalf("restored file = %q err=%v", got, err)
	}

	del = httptest.NewRequest(http.MethodDelete, "http://localhost:8080/api/files?path=notlar.txt", nil)
	del.AddCookie(cookie)
	del.Header.Set("X-CSRF-Token", csrf)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, del)
	if rec.Code != http.StatusOK {
		t.Fatalf("second trash delete: %d %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &deleted); err != nil || deleted.ID == "" {
		t.Fatalf("second trash response: %s (%v)", rec.Body.String(), err)
	}
	hard := httptest.NewRequest(http.MethodDelete, "http://localhost:8080/api/files/trash?id="+deleted.ID, nil)
	hard.AddCookie(cookie)
	hard.Header.Set("X-CSRF-Token", csrf)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, hard)
	if rec.Code != http.StatusOK {
		t.Fatalf("trash permanent delete: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/files/trash", nil))
	if rec.Code != http.StatusUnauthorized {
		// unauthenticated list must not leak metadata
		t.Fatalf("unauthenticated trash list expected 401, got %d", rec.Code)
	}
}
