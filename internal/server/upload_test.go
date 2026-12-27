package server

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func uploadRequest(t *testing.T, path, filename, content string, cookie *http.Cookie, csrf string) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("files", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "http://localhost:8080"+path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", csrf)
	return req
}

func TestUploadConflictRequiresOverwrite(t *testing.T) {
	_, h := newTestServer(t)
	cookie, csrf := setupTestAdminCookieAndCSRF(t, h)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, uploadRequest(t, "/api/files/upload?path=", "notlar.txt", "ilk", cookie, csrf))
	if rec.Code != http.StatusOK {
		t.Fatalf("first upload: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, uploadRequest(t, "/api/files/upload?path=", "notlar.txt", "yeni", cookie, csrf))
	if rec.Code != http.StatusConflict {
		t.Fatalf("conflicting upload expected 409, got %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Conflicts []string `json:"conflicts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body.Conflicts) != 1 || body.Conflicts[0] != "notlar.txt" {
		t.Fatalf("conflict list mismatch: %s (%v)", rec.Body.String(), err)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, uploadRequest(t, "/api/files/upload?path=&overwrite=1", "notlar.txt", "yeni", cookie, csrf))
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

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, uploadRequest(t, "/api/files/upload?path=", "notlar.txt", "ilk", cookie, csrf))
	if rec.Code != http.StatusOK {
		t.Fatalf("first upload: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, uploadRequest(t, "/api/files/upload?path=&conflict=skip", "notlar.txt", "yeni", cookie, csrf))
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

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, uploadRequest(t, "/api/files/upload?path=&conflict=rename", "notlar.txt", "yeni", cookie, csrf))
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

func TestDuplicateUploadPartRejected(t *testing.T) {
	srv, h := newTestServer(t)
	cookie, csrf := setupTestAdminCookieAndCSRF(t, h)
	duplicateRequest := func(path string) *http.Request {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		for _, content := range []string{"first", "second"} {
			fw, err := mw.CreateFormFile("files", "dup.txt")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := fw.Write([]byte(content)); err != nil {
				t.Fatal(err)
			}
		}
		if err := mw.Close(); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "http://localhost:8080"+path, &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.AddCookie(cookie)
		req.Header.Set("X-CSRF-Token", csrf)
		return req
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, duplicateRequest("/api/files/upload?path="))
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate upload expected 409, got %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(srv.cfg.FilesRoot, "dup.txt")); !os.IsNotExist(err) {
		t.Fatalf("duplicate upload wrote a file before rejecting: %v", err)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, duplicateRequest("/api/files/upload?path=&overwrite=1"))
	if rec.Code != http.StatusOK {
		t.Fatalf("overwrite duplicate upload failed: %d %s", rec.Code, rec.Body.String())
	}
	got, err := os.ReadFile(filepath.Join(srv.cfg.FilesRoot, "dup.txt"))
	if err != nil || string(got) != "second" {
		t.Fatalf("last duplicate content = %q err=%v", got, err)
	}
}
