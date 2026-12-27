package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// uploadViaAPI, tek dosyayı yeni parçalı uç noktalarla (init → chunk → complete)
// yükler. conflict: "", "skip", "rename" veya eski "overwrite=1" parametresi.
func uploadViaAPI(t *testing.T, h http.Handler, cookie *http.Cookie, csrf, dir, filename, content, conflict string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	q := url.Values{}
	q.Set("path", dir)
	q.Set("name", filename)
	q.Set("size", strconv.Itoa(len(content)))
	rec, init := doUploadAPI(t, h, cookie, csrf, http.MethodPost, "/api/files/upload/init?"+q.Encode(), nil)
	if rec.Code != http.StatusOK {
		return rec, init
	}
	id, _ := init["id"].(string)
	if len(content) > 0 {
		rec, _ = doUploadAPI(t, h, cookie, csrf, http.MethodPut, "/api/files/upload/chunk?id="+url.QueryEscape(id)+"&offset=0", []byte(content))
		if rec.Code != http.StatusOK {
			return rec, nil
		}
	}
	complete := "/api/files/upload/complete?id=" + url.QueryEscape(id)
	switch conflict {
	case "":
	case "overwrite=1":
		complete += "&overwrite=1"
	default:
		complete += "&conflict=" + url.QueryEscape(conflict)
	}
	return doUploadAPI(t, h, cookie, csrf, http.MethodPost, complete, nil)
}

func TestUploadConflictRequiresOverwrite(t *testing.T) {
	_, h := newTestServer(t)
	cookie, csrf := setupTestAdminCookieAndCSRF(t, h)

	rec, _ := uploadViaAPI(t, h, cookie, csrf, "", "notlar.txt", "ilk", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("first upload: %d %s", rec.Code, rec.Body.String())
	}

	rec, _ = uploadViaAPI(t, h, cookie, csrf, "", "notlar.txt", "yeni", "")
	if rec.Code != http.StatusConflict {
		t.Fatalf("conflicting upload expected 409, got %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Conflicts []string `json:"conflicts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body.Conflicts) != 1 || body.Conflicts[0] != "notlar.txt" {
		t.Fatalf("conflict list mismatch: %s (%v)", rec.Body.String(), err)
	}

	rec, _ = uploadViaAPI(t, h, cookie, csrf, "", "notlar.txt", "yeni", "overwrite=1")
	if rec.Code != http.StatusOK {
		t.Fatalf("overwrite upload: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/files/preview?path=notlar.txt", nil)
	req.AddCookie(cookie)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("yeni")) {
		t.Fatalf("preview after overwrite: %d %s", rec.Code, rec.Body.String())
	}
}

func TestUploadConflictSkipAndRename(t *testing.T) {
	srv, h := newTestServer(t)
	cookie, csrf := setupTestAdminCookieAndCSRF(t, h)

	rec, _ := uploadViaAPI(t, h, cookie, csrf, "", "notlar.txt", "ilk", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("first upload: %d %s", rec.Code, rec.Body.String())
	}

	rec, _ = uploadViaAPI(t, h, cookie, csrf, "", "notlar.txt", "yeni", "skip")
	if rec.Code != http.StatusOK {
		t.Fatalf("skip upload: %d %s", rec.Code, rec.Body.String())
	}
	var skipBody struct {
		Items   []any    `json:"items"`
		Skipped []string `json:"skipped"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &skipBody); err != nil || len(skipBody.Items) != 0 || len(skipBody.Skipped) != 1 || skipBody.Skipped[0] != "notlar.txt" {
		t.Fatalf("skip response mismatch: %s (%v)", rec.Body.String(), err)
	}
	got, err := os.ReadFile(filepath.Join(srv.cfg.FilesRoot, "notlar.txt"))
	if err != nil || string(got) != "ilk" {
		t.Fatalf("skip changed original file: %q err=%v", got, err)
	}

	rec, _ = uploadViaAPI(t, h, cookie, csrf, "", "notlar.txt", "yeni", "rename")
	if rec.Code != http.StatusOK {
		t.Fatalf("rename upload: %d %s", rec.Code, rec.Body.String())
	}
	got, err = os.ReadFile(filepath.Join(srv.cfg.FilesRoot, "notlar (1).txt"))
	if err != nil || string(got) != "yeni" {
		t.Fatalf("renamed upload content = %q err=%v", got, err)
	}
	got, err = os.ReadFile(filepath.Join(srv.cfg.FilesRoot, "notlar.txt"))
	if err != nil || string(got) != "ilk" {
		t.Fatalf("rename changed original file: %q err=%v", got, err)
	}
}
