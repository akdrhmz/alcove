package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

func TestJobManagerLifecycleAndLimits(t *testing.T) {
	m := NewJobManager()

	id1 := m.Start("install", "Jellyfin kuruluyor", "jellyfin")
	if id1 == "" {
		t.Fatal("expected non-empty job id")
	}
	list := m.List()
	if len(list) != 1 || list[0].Status != "running" || list[0].Progress != -1 {
		t.Fatalf("unexpected initial job: %+v", list)
	}

	m.SetProgress(id1, 140)
	if got := m.List()[0].Progress; got != 100 {
		t.Fatalf("expected progress clamped to 100, got %d", got)
	}
	m.SetProgress(id1, -5)
	if got := m.List()[0].Progress; got != -1 {
		t.Fatalf("expected negative progress normalized to -1, got %d", got)
	}

	// Test 32 KiB tail truncation with multibyte UTF-8 characters.
	head := strings.Repeat("A", maxJobOutBytes)
	tail := "şğüıöç-SON"
	m.AppendOutput(id1, head)
	m.AppendOutput(id1, tail)
	out := m.List()[0].Output
	if len(out) > maxJobOutBytes {
		t.Fatalf("output exceeded %d bytes: got %d", maxJobOutBytes, len(out))
	}
	if !strings.HasSuffix(out, tail) {
		t.Fatalf("expected output tail %q, got suffix %q", tail, out[len(out)-len(tail):])
	}
	if !utf8.ValidString(out) {
		t.Fatal("truncated output is not valid UTF-8")
	}

	// Mutating returned slice must not affect manager state.
	cp := m.List()
	cp[0].Title = "mutated"
	if m.List()[0].Title != "Jellyfin kuruluyor" {
		t.Fatal("List() did not return a copy")
	}

	// Finish keeps previously appended output when output argument is empty.
	m.Finish(id1, "", nil)
	j1 := m.List()[0]
	if j1.Status != "done" || j1.Progress != 100 || j1.FinishedAt.IsZero() || j1.Error != "" {
		t.Fatalf("unexpected finished job: %+v", j1)
	}
	if !strings.HasSuffix(j1.Output, tail) {
		t.Fatal("Finish cleared existing output when passed empty string")
	}

	// Second job still running, third fails.
	idRun := m.Start("stack-update", "adguard: update", "adguard")
	idErr := m.Start("prune", "İmaj temizliği", "images")
	m.Finish(idErr, strings.Repeat("x", maxJobOutBytes+50), errors.New("disk hatası"))

	// Order is newest first.
	list = m.List()
	if len(list) != 3 || list[0].ID != idErr || list[1].ID != idRun || list[2].ID != id1 {
		t.Fatalf("unexpected list order: %+v", list)
	}
	if list[0].Status != "error" || list[0].Error != "disk hatası" || len(list[0].Output) != maxJobOutBytes {
		t.Fatalf("unexpected error job: %+v", list[0])
	}

	// ClearFinished removes done/error but keeps running.
	m.ClearFinished()
	list = m.List()
	if len(list) != 1 || list[0].ID != idRun || list[0].Status != "running" {
		t.Fatalf("ClearFinished did not preserve running job: %+v", list)
	}

	// Max 40 jobs cap prefers evicting finished jobs over running ones.
	for i := 0; i < 45; i++ {
		id := m.Start("other", fmt.Sprintf("iş-%d", i), "t")
		m.Finish(id, "ok", nil)
	}
	list = m.List()
	if len(list) != maxJobs {
		t.Fatalf("expected max %d jobs, got %d", maxJobs, len(list))
	}
	foundRun := false
	for _, j := range list {
		if j.ID == idRun {
			foundRun = true
			break
		}
	}
	if !foundRun {
		t.Fatal("expected running job to be preserved when evicting finished jobs")
	}

	// Concurrent safety smoke test (checked under -race).
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			id := m.Start("other", fmt.Sprintf("race-%d", n), "r")
			m.AppendOutput(id, "line\n")
			m.SetProgress(id, n*10)
			_ = m.List()
			m.Finish(id, "", nil)
		}(i)
	}
	wg.Wait()
}

func TestJobsHTTPAPIAndIntegration(t *testing.T) {
	_, h := newTestServer(t)

	// 1. Unauthenticated GET /api/jobs -> 401
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/jobs", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	// 2. Setup admin session
	req := httptest.NewRequest("POST", "http://localhost:8080/api/auth/setup", bytes.NewBufferString(setupJSON("admin", "password123")))
	req.Header.Set("Origin", "http://localhost:8080")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup failed: %d %s", rec.Code, rec.Body.String())
	}
	var setupResp struct {
		CSRF string `json:"csrf"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &setupResp)
	cookie := rec.Result().Cookies()[0]

	// 3. DELETE /api/jobs enforces CSRF & Origin
	req = httptest.NewRequest("DELETE", "http://localhost:8080/api/jobs", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("DELETE without CSRF expected 403, got %d", rec.Code)
	}

	req = httptest.NewRequest("DELETE", "http://localhost:8080/api/jobs", nil)
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", setupResp.CSRF)
	req.Header.Set("Origin", "http://evil.example")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("DELETE wrong origin expected 403, got %d", rec.Code)
	}

	// 4. Trigger catalog install, stack action, and image prune in demo mode.
	req = httptest.NewRequest("POST", "http://localhost:8080/api/catalog/it-tools/install", bytes.NewBufferString(`{"stack_name":"job-tools","port":3025}`))
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", setupResp.CSRF)
	req.Header.Set("Origin", "http://localhost:8080")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("install failed: %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest("POST", "http://localhost:8080/api/stacks/job-tools/update", nil)
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", setupResp.CSRF)
	req.Header.Set("Origin", "http://localhost:8080")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("stack update failed: %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest("POST", "http://localhost:8080/api/images/prune", nil)
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", setupResp.CSRF)
	req.Header.Set("Origin", "http://localhost:8080")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("prune failed: %d %s", rec.Code, rec.Body.String())
	}

	// 5. GET /api/jobs lists all 3 finished jobs newest first.
	req = httptest.NewRequest("GET", "http://localhost:8080/api/jobs", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/jobs expected 200, got %d", rec.Code)
	}
	var jobsResp struct {
		Items []Job `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &jobsResp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if len(jobsResp.Items) != 3 {
		t.Fatalf("expected 3 jobs, got %d: %+v", len(jobsResp.Items), jobsResp.Items)
	}
	if jobsResp.Items[0].Kind != "prune" || jobsResp.Items[1].Kind != "stack-update" || jobsResp.Items[2].Kind != "install" {
		t.Fatalf("unexpected job kinds/order: %+v", jobsResp.Items)
	}

	// 6. DELETE /api/jobs clears finished jobs.
	req = httptest.NewRequest("DELETE", "http://localhost:8080/api/jobs", nil)
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", setupResp.CSRF)
	req.Header.Set("Origin", "http://localhost:8080")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"ok":true`)) {
		t.Fatalf("DELETE /api/jobs failed: %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest("GET", "http://localhost:8080/api/jobs", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	_ = json.Unmarshal(rec.Body.Bytes(), &jobsResp)
	if len(jobsResp.Items) != 0 {
		t.Fatalf("expected 0 jobs after clear, got %d", len(jobsResp.Items))
	}
}
