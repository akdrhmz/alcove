package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func setupTestAdminCookieAndCSRF(t *testing.T, h http.Handler) (*http.Cookie, string) {
	t.Helper()
	req := httptest.NewRequest("POST", "http://localhost:8080/api/auth/setup", bytes.NewBufferString(setupJSON("admin", "password123")))
	req.Header.Set("Origin", "http://localhost:8080")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup failed: %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		CSRF string `json:"csrf"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 || resp.CSRF == "" {
		t.Fatalf("missing cookie or csrf")
	}
	return cookies[0], resp.CSRF
}

func doWidgetJSON(t *testing.T, h http.Handler, method, path string, cookie *http.Cookie, csrf string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, "http://localhost:8080"+path, &buf)
	req.AddCookie(cookie)
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
		req.Header.Set("Origin", "http://localhost:8080")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestWidgetsEndToEnd(t *testing.T) {
	// 1. Mock Uptime Kuma server (1 UP, 1 DOWN, 1 PENDING)
	kumaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/status-page/heartbeat/home":
			_, _ = w.Write([]byte(`{
				"heartbeatList": {
					"1": [{"status": 1, "ping": 12}],
					"2": [{"status": 1, "ping": 20}, {"status": 0, "ping": null}],
					"3": [{"status": 2, "ping": 30}]
				}
			}`))
		case "/api/status-page/home":
			_, _ = w.Write([]byte(`{
				"publicGroupList": [{
					"monitorList": [
						{"id": 1, "name": "Router"},
						{"id": 2, "name": "Jellyfin"},
						{"id": 3, "name": "Backup"}
					]
				}]
			}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer kumaSrv.Close()

	// 2. Mock AdGuard Home server (verifies Basic Auth)
	adguardSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "aguser" || p != "ag-super-secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/control/stats" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"num_dns_queries": 12500, "num_blocked_filtering": 2500, "avg_processing_time": 0.0045}`))
	}))
	defer adguardSrv.Close()

	// 3. Mock Jellyfin server (verifies X-Emby-Token)
	jellyfinSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Emby-Token") != "jf-secret-token" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case "/Sessions":
			_, _ = w.Write([]byte(`[
				{"Id": "s1", "NowPlayingItem": {"Name": "Interstellar"}},
				{"Id": "s2"}
			]`))
		case "/Items/Counts":
			_, _ = w.Write([]byte(`{"MovieCount": 142, "SeriesCount": 18}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer jellyfinSrv.Close()

	// 4. Mock Custom JSON API server (verifies custom header + nested path + array index)
	customSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer custom-api-secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{
			"cluster": {"temp": 41.5, "healthy": true},
			"nodes": [{"load": 0.72}, {"load": 1.15}]
		}`))
	}))
	defer customSrv.Close()

	// 5. Mock qBittorrent server (verifies cookie jar login)
	qbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			if err := r.ParseForm(); err != nil || r.FormValue("username") != "qbu" || r.FormValue("password") != "qb-secret" {
				_, _ = w.Write([]byte("Fails."))
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "mock-sid", Path: "/"})
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/transfer/info":
			c, err := r.Cookie("SID")
			if err != nil || c.Value != "mock-sid" {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			_, _ = w.Write([]byte(`{"dl_info_speed": 2097152, "up_info_speed": 524288, "connection_status": "connected"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer qbSrv.Close()

	_, h := newTestServer(t)
	cookie, csrf := setupTestAdminCookieAndCSRF(t, h)

	// Unknown widget ID -> 404
	rec := doWidgetJSON(t, h, "GET", "/api/widgets/nonexistent/data", cookie, "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown widget, got %d: %s", rec.Code, rec.Body.String())
	}

	// Create Uptime Kuma widget
	rec = doWidgetJSON(t, h, "POST", "/api/widgets", cookie, csrf, map[string]any{
		"kind":  "uptime_kuma",
		"title": "Ev Kuma",
		"url":   kumaSrv.URL,
		"slug":  "home",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("create kuma failed: %d %s", rec.Code, rec.Body.String())
	}
	var kumaInfo struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &kumaInfo)

	rec = doWidgetJSON(t, h, "GET", "/api/widgets/"+kumaInfo.ID+"/data", cookie, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("kuma data status %d: %s", rec.Code, rec.Body.String())
	}
	var kumaData WidgetData
	_ = json.Unmarshal(rec.Body.Bytes(), &kumaData)
	if !kumaData.OK || kumaData.Tone != "err" || !slices.Equal(kumaData.Alerts, []string{"Jellyfin"}) {
		t.Fatalf("unexpected kuma data: %+v", kumaData)
	}
	if len(kumaData.Metrics) < 2 || kumaData.Metrics[0].Value != "1/3" || kumaData.Metrics[1].Value != "21 ms" {
		t.Fatalf("unexpected kuma metrics: %+v", kumaData.Metrics)
	}

	// Create AdGuard widget & ensure secret is never leaked
	rec = doWidgetJSON(t, h, "POST", "/api/widgets", cookie, csrf, map[string]any{
		"kind":     "adguard",
		"title":    "AdGuard",
		"url":      adguardSrv.URL,
		"username": "aguser",
		"secret":   "ag-super-secret",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("create adguard failed: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "ag-super-secret") {
		t.Fatalf("POST /api/widgets leaked secret: %s", rec.Body.String())
	}
	var agInfo struct {
		ID        string `json:"id"`
		HasSecret bool   `json:"has_secret"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &agInfo)
	if !agInfo.HasSecret {
		t.Fatalf("expected has_secret=true for adguard")
	}

	// Edit AdGuard title leaving secret empty -> existing secret must be preserved!
	rec = doWidgetJSON(t, h, "POST", "/api/widgets", cookie, csrf, map[string]any{
		"id":       agInfo.ID,
		"kind":     "adguard",
		"title":    "AdGuard Ana",
		"url":      adguardSrv.URL,
		"username": "aguser",
		"secret":   "",
	})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"has_secret":true`) {
		t.Fatalf("expected secret preserved on edit: %d %s", rec.Code, rec.Body.String())
	}
	rec = doWidgetJSON(t, h, "GET", "/api/widgets/"+agInfo.ID+"/data?refresh=1", cookie, "", nil)
	var agData WidgetData
	_ = json.Unmarshal(rec.Body.Bytes(), &agData)
	if !agData.OK || len(agData.Metrics) != 3 || agData.Metrics[0].Value != "12.500" || !strings.Contains(agData.Metrics[1].Value, "20.0%") || agData.Metrics[2].Value != "4.5 ms" {
		t.Fatalf("unexpected adguard data: %+v", agData)
	}

	// Create Jellyfin widget
	rec = doWidgetJSON(t, h, "POST", "/api/widgets", cookie, csrf, map[string]any{
		"kind":   "jellyfin",
		"title":  "Jellyfin",
		"url":    jellyfinSrv.URL,
		"secret": "jf-secret-token",
	})
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "jf-secret-token") {
		t.Fatalf("create jellyfin failed or leaked secret: %d %s", rec.Code, rec.Body.String())
	}
	var jfInfo struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &jfInfo)
	rec = doWidgetJSON(t, h, "GET", "/api/widgets/"+jfInfo.ID+"/data", cookie, "", nil)
	var jfData WidgetData
	_ = json.Unmarshal(rec.Body.Bytes(), &jfData)
	if !jfData.OK || jfData.Metrics[0].Value != "1" || jfData.Metrics[1].Value != "142" || jfData.Metrics[2].Value != "18" {
		t.Fatalf("unexpected jellyfin data: %+v", jfData)
	}

	// Create qBittorrent widget
	rec = doWidgetJSON(t, h, "POST", "/api/widgets", cookie, csrf, map[string]any{
		"kind":     "qbittorrent",
		"title":    "qBittorrent",
		"url":      qbSrv.URL,
		"username": "qbu",
		"secret":   "qb-secret",
	})
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "qb-secret") {
		t.Fatalf("create qbittorrent failed or leaked secret: %d %s", rec.Code, rec.Body.String())
	}
	var qbInfo struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &qbInfo)
	rec = doWidgetJSON(t, h, "GET", "/api/widgets/"+qbInfo.ID+"/data", cookie, "", nil)
	var qbData WidgetData
	_ = json.Unmarshal(rec.Body.Bytes(), &qbData)
	if !qbData.OK || qbData.Metrics[0].Value != "2.0 MB/s" || qbData.Metrics[1].Value != "512.0 KB/s" || qbData.Metrics[2].Value != "connected" {
		t.Fatalf("unexpected qbittorrent data: %+v", qbData)
	}

	// Create Custom JSON widget (nested path + array index + custom header)
	rec = doWidgetJSON(t, h, "POST", "/api/widgets", cookie, csrf, map[string]any{
		"kind":        "custom_json",
		"title":       "Cluster",
		"url":         customSrv.URL,
		"header_name": "Authorization",
		"secret":      "Bearer custom-api-secret",
		"fields":      "Sıcaklık=cluster.temp, Sağlıklı=cluster.healthy, Yük=nodes.1.load",
	})
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "custom-api-secret") {
		t.Fatalf("create custom_json failed or leaked secret: %d %s", rec.Code, rec.Body.String())
	}
	var cjInfo struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &cjInfo)
	rec = doWidgetJSON(t, h, "GET", "/api/widgets/"+cjInfo.ID+"/data", cookie, "", nil)
	var cjData WidgetData
	_ = json.Unmarshal(rec.Body.Bytes(), &cjData)
	if !cjData.OK || len(cjData.Metrics) != 3 ||
		cjData.Metrics[0].Label != "Sıcaklık" || cjData.Metrics[0].Value != "41.5" ||
		cjData.Metrics[1].Value != "true" ||
		cjData.Metrics[2].Value != "1.15" {
		t.Fatalf("unexpected custom_json data: %+v", cjData)
	}

	// Create Notes widget (no network)
	rec = doWidgetJSON(t, h, "POST", "/api/widgets", cookie, csrf, map[string]any{
		"kind":  "notes",
		"title": "Sunucu Notu",
		"notes": "Yedekler Pazar 03:00",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("create notes failed: %d %s", rec.Code, rec.Body.String())
	}
	var noteInfo struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &noteInfo)
	rec = doWidgetJSON(t, h, "GET", "/api/widgets/"+noteInfo.ID+"/data", cookie, "", nil)
	var noteData WidgetData
	_ = json.Unmarshal(rec.Body.Bytes(), &noteData)
	if !noteData.OK || noteData.Notes != "Yedekler Pazar 03:00" {
		t.Fatalf("unexpected notes data: %+v", noteData)
	}

	// GET /api/widgets must never leak any secret
	rec = doWidgetJSON(t, h, "GET", "/api/widgets", cookie, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list widgets failed: %d", rec.Code)
	}
	rawList := rec.Body.String()
	for _, secret := range []string{"ag-super-secret", "jf-secret-token", "qb-secret", "custom-api-secret"} {
		if strings.Contains(rawList, secret) {
			t.Fatalf("GET /api/widgets leaked secret %q", secret)
		}
	}

	// Backup export must never leak any secret
	rec = doWidgetJSON(t, h, "GET", "/api/backup/export", cookie, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("backup export failed: %d", rec.Code)
	}
	rawBackup := rec.Body.String()
	for _, secret := range []string{"ag-super-secret", "jf-secret-token", "qb-secret", "custom-api-secret"} {
		if strings.Contains(rawBackup, secret) {
			t.Fatalf("backup export leaked secret %q", secret)
		}
	}

	// Custom widget IDs persist in widget_order and hidden_widgets
	customOrderID := "cw:" + kumaInfo.ID
	rec = doWidgetJSON(t, h, "PUT", "/api/prefs", cookie, csrf, map[string]any{
		"theme":          "dark",
		"widget_order":   []string{customOrderID, "cpu", "cw:invalid!"},
		"hidden_widgets": []string{customOrderID},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("save prefs failed: %d %s", rec.Code, rec.Body.String())
	}
	var savedPrefs struct {
		WidgetOrder   []string `json:"widget_order"`
		HiddenWidgets []string `json:"hidden_widgets"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &savedPrefs)
	if !slices.Equal(savedPrefs.WidgetOrder, []string{customOrderID, "cpu"}) || !slices.Equal(savedPrefs.HiddenWidgets, []string{customOrderID}) {
		t.Fatalf("unexpected widget order/hidden prefs: %+v", savedPrefs)
	}

	// Delete widget removes it and /data returns 404
	rec = doWidgetJSON(t, h, "DELETE", "/api/widgets/"+kumaInfo.ID, cookie, csrf, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete widget failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = doWidgetJSON(t, h, "GET", "/api/widgets/"+kumaInfo.ID+"/data", cookie, "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 after delete, got %d", rec.Code)
	}
}

func TestWidgetRedirectAndLinkLocalProtection(t *testing.T) {
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Custom-Secret") != "" || r.Header.Get("Authorization") != "" {
			t.Error("secret leaked across redirect")
		}
		w.Write([]byte("{}"))
	}))
	defer receiver.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/metadata" {
			http.Redirect(w, r, "http://169.254.169.254/", http.StatusFound)
			return
		}
		http.Redirect(w, r, receiver.URL, http.StatusFound)
	}))
	defer origin.Close()
	client := newWidgetHTTPClient(nil)
	headers := map[string]string{"X-Custom-Secret": "private"}
	_, status, err := widgetGetBytes(context.Background(), client, origin.URL, headers, "user", "secret")
	if err != nil || status != http.StatusOK {
		t.Fatalf("LAN redirect: %d %v", status, err)
	}
	for _, target := range []string{origin.URL + "/metadata", "http://169.254.169.254/", "http://[fe80::1]/"} {
		_, _, err := widgetGetBytes(context.Background(), client, target, nil, "", "")
		if err == nil || !strings.Contains(err.Error(), "link-local") {
			t.Errorf("target %s: expected link-local rejection, got %v", target, err)
		}
	}
}
