package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func doUploadAPI(t *testing.T, h http.Handler, cookie *http.Cookie, csrf, method, target string, body []byte) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req := httptest.NewRequest(method, "http://localhost:8080"+target, rdr)
	req.AddCookie(cookie)
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	if method != http.MethodGet {
		req.Header.Set("Origin", "http://localhost:8080")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func TestResumableUploadChunksResumeAndComplete(t *testing.T) {
	srv, h := newTestServer(t)
	cookie, csrf := setupTestAdminCookieAndCSRF(t, h)
	content := []byte("0123456789abcdefghij") // 20 bytes, 3 parça
	q := url.Values{}
	q.Set("path", "")
	q.Set("name", "buyuk.txt")
	q.Set("size", "20")
	rec, init := doUploadAPI(t, h, cookie, csrf, http.MethodPost, "/api/files/upload/init?"+q.Encode(), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("init: %d %s", rec.Code, rec.Body.String())
	}
	id, _ := init["id"].(string)
	if !validUploadID(id) || init["offset"].(float64) != 0 {
		t.Fatalf("bad init response: %v", init)
	}

	// ilk parça
	rec, body := doUploadAPI(t, h, cookie, csrf, http.MethodPut, "/api/files/upload/chunk?id="+id+"&offset=0", content[:8])
	if rec.Code != http.StatusOK || body["offset"].(float64) != 8 {
		t.Fatalf("chunk1: %d %v", rec.Code, body)
	}
	// yanlış offset → 409 + doğru offset
	rec, body = doUploadAPI(t, h, cookie, csrf, http.MethodPut, "/api/files/upload/chunk?id="+id+"&offset=0", content[8:14])
	if rec.Code != http.StatusConflict || body["offset"].(float64) != 8 {
		t.Fatalf("wrong offset expected 409/8: %d %v", rec.Code, body)
	}
	// durum sorgusu (yeniden bağlanan istemci gibi) kaldığı yeri söyler
	rec, body = doUploadAPI(t, h, cookie, csrf, http.MethodGet, "/api/files/upload/status?id="+id, nil)
	if rec.Code != http.StatusOK || body["offset"].(float64) != 8 {
		t.Fatalf("status: %d %v", rec.Code, body)
	}
	// aynı id ile init tekrar → offset 8
	q.Set("id", id)
	rec, body = doUploadAPI(t, h, cookie, csrf, http.MethodPost, "/api/files/upload/init?"+q.Encode(), nil)
	if rec.Code != http.StatusOK || body["offset"].(float64) != 8 {
		t.Fatalf("resume init: %d %v", rec.Code, body)
	}
	// kalan parçalar
	rec, body = doUploadAPI(t, h, cookie, csrf, http.MethodPut, "/api/files/upload/chunk?id="+id+"&offset=8", content[8:14])
	if rec.Code != http.StatusOK || body["offset"].(float64) != 14 {
		t.Fatalf("chunk2: %d %v", rec.Code, body)
	}
	rec, body = doUploadAPI(t, h, cookie, csrf, http.MethodPut, "/api/files/upload/chunk?id="+id+"&offset=14", content[14:])
	if rec.Code != http.StatusOK || body["offset"].(float64) != 20 {
		t.Fatalf("chunk3: %d %v", rec.Code, body)
	}
	// tamamla
	rec, body = doUploadAPI(t, h, cookie, csrf, http.MethodPost, "/api/files/upload/complete?id="+id, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("complete: %d %s", rec.Code, rec.Body.String())
	}
	got, err := os.ReadFile(filepath.Join(srv.cfg.FilesRoot, "buyuk.txt"))
	if err != nil || !bytes.Equal(got, content) {
		t.Fatalf("file content = %q err=%v", got, err)
	}
	if _, err := os.Stat(srv.uploadEntryDir(id)); !os.IsNotExist(err) {
		t.Fatalf("staging dir kept after complete: %v", err)
	}
}

func TestResumableUploadConflictFlowAndSkip(t *testing.T) {
	srv, h := newTestServer(t)
	cookie, csrf := setupTestAdminCookieAndCSRF(t, h)
	if err := os.WriteFile(filepath.Join(srv.cfg.FilesRoot, "notlar.txt"), []byte("eski"), 0o644); err != nil {
		t.Fatal(err)
	}
	start := func() string {
		q := url.Values{}
		q.Set("path", "")
		q.Set("name", "notlar.txt")
		q.Set("size", "4")
		rec, body := doUploadAPI(t, h, cookie, csrf, http.MethodPost, "/api/files/upload/init?"+q.Encode(), nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("init: %d %s", rec.Code, rec.Body.String())
		}
		id := body["id"].(string)
		rec, body = doUploadAPI(t, h, cookie, csrf, http.MethodPut, "/api/files/upload/chunk?id="+id+"&offset=0", []byte("yeni"))
		if rec.Code != http.StatusOK {
			t.Fatalf("chunk: %d %s", rec.Code, rec.Body.String())
		}
		return id
	}

	// çakışma modu yok → 409 conflicts
	id := start()
	rec, body := doUploadAPI(t, h, cookie, csrf, http.MethodPost, "/api/files/upload/complete?id="+id, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("conflict expected 409, got %d %s", rec.Code, rec.Body.String())
	}
	if cs, _ := body["conflicts"].([]any); len(cs) != 1 || cs[0] != "notlar.txt" {
		t.Fatalf("conflicts mismatch: %v", body)
	}
	// aynı oturumla rename
	rec, _ = doUploadAPI(t, h, cookie, csrf, http.MethodPost, "/api/files/upload/complete?id="+id+"&conflict=rename", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("rename complete: %d %s", rec.Code, rec.Body.String())
	}
	got, err := os.ReadFile(filepath.Join(srv.cfg.FilesRoot, "notlar (1).txt"))
	if err != nil || string(got) != "yeni" {
		t.Fatalf("renamed content = %q err=%v", got, err)
	}
	orig, _ := os.ReadFile(filepath.Join(srv.cfg.FilesRoot, "notlar.txt"))
	if string(orig) != "eski" {
		t.Fatalf("rename changed original: %q", orig)
	}

	// skip → mevcut dosya korunur, staging silinir
	id = start()
	rec, body = doUploadAPI(t, h, cookie, csrf, http.MethodPost, "/api/files/upload/complete?id="+id+"&conflict=skip", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("skip complete: %d %s", rec.Code, rec.Body.String())
	}
	if sk, _ := body["skipped"].([]any); len(sk) != 1 || sk[0] != "notlar.txt" {
		t.Fatalf("skip response mismatch: %v", body)
	}
	orig, _ = os.ReadFile(filepath.Join(srv.cfg.FilesRoot, "notlar.txt"))
	if string(orig) != "eski" {
		t.Fatalf("skip changed original: %q", orig)
	}
	if _, err := os.Stat(srv.uploadEntryDir(id)); !os.IsNotExist(err) {
		t.Fatalf("staging kept after skip: %v", err)
	}
}

func TestResumableUploadValidationAndZeroByte(t *testing.T) {
	srv, h := newTestServer(t)
	cookie, csrf := setupTestAdminCookieAndCSRF(t, h)

	// geçersiz ad reddedilir
	q := url.Values{}
	q.Set("path", "")
	q.Set("name", "..")
	q.Set("size", "1")
	if rec, _ := doUploadAPI(t, h, cookie, csrf, http.MethodPost, "/api/files/upload/init?"+q.Encode(), nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad name expected 400: %d", rec.Code)
	}
	// 256 MB üstü reddedilir
	q.Set("name", "dev.bin")
	q.Set("size", "268435457")
	if rec, _ := doUploadAPI(t, h, cookie, csrf, http.MethodPost, "/api/files/upload/init?"+q.Encode(), nil); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize expected 413: %d", rec.Code)
	}
	// bildirilen boyuttan fazla veri yazılamaz
	q.Set("name", "kucuk.txt")
	q.Set("size", "2")
	rec, init := doUploadAPI(t, h, cookie, csrf, http.MethodPost, "/api/files/upload/init?"+q.Encode(), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("init: %d %s", rec.Code, rec.Body.String())
	}
	id := init["id"].(string)
	rec, _ = doUploadAPI(t, h, cookie, csrf, http.MethodPut, "/api/files/upload/chunk?id="+id+"&offset=0", []byte("fazla"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("overrun expected 400: %d %s", rec.Code, rec.Body.String())
	}
	if got := srv.uploadOffset(id); got != 0 {
		t.Fatalf("partial bytes kept after overrun: %d", got)
	}
	// sıfır baytlık dosya: parça yok, doğrudan tamamlanır
	q.Set("name", "bos.txt")
	q.Set("size", "0")
	rec, init = doUploadAPI(t, h, cookie, csrf, http.MethodPost, "/api/files/upload/init?"+q.Encode(), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("zero init: %d %s", rec.Code, rec.Body.String())
	}
	zeroID := init["id"].(string)
	rec, _ = doUploadAPI(t, h, cookie, csrf, http.MethodPost, "/api/files/upload/complete?id="+zeroID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("zero complete: %d %s", rec.Code, rec.Body.String())
	}
	fi, err := os.Stat(filepath.Join(srv.cfg.FilesRoot, "bos.txt"))
	if err != nil || fi.Size() != 0 {
		t.Fatalf("empty file: %v size=%v", err, fi)
	}
	// bilinmeyen kimlik
	if rec, _ := doUploadAPI(t, h, cookie, csrf, http.MethodGet, "/api/files/upload/status?id=0123456789abcdef0123456789abcdef", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown id expected 404: %d", rec.Code)
	}
	if rec, _ := doUploadAPI(t, h, cookie, csrf, http.MethodGet, "/api/files/upload/status?id=../../etc", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad id expected 400: %d", rec.Code)
	}
	// iptal staging'i siler
	rec, _ = doUploadAPI(t, h, cookie, csrf, http.MethodDelete, "/api/files/upload?id="+id, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("abort: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(srv.uploadEntryDir(id)); !os.IsNotExist(err) {
		t.Fatalf("abort kept staging: %v", err)
	}
}
