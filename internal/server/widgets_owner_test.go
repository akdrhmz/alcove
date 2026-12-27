package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWidgetOwnershipAndSharing(t *testing.T) {
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"temp": 21.5}`))
	}))
	defer stub.Close()

	_, h := newTestServer(t)
	admin := &familyTestClient{h: h}
	code, raw := admin.do(t, http.MethodPost, "/api/auth/setup", setupBody("admin", "admin-pass-123"))
	if code != http.StatusOK {
		t.Fatalf("setup: %d %s", code, raw)
	}
	var setupResp map[string]any
	if err := json.Unmarshal(raw, &setupResp); err != nil {
		t.Fatal(err)
	}
	admin.csrf, _ = setupResp["csrf"].(string)

	code, raw = admin.do(t, http.MethodPost, "/api/users", map[string]any{
		"username": "pelin", "password": "pelin-pass-1",
		"folders": []string{}, "apps": []string{},
	})
	if code != http.StatusCreated {
		t.Fatalf("create member: %d %s", code, raw)
	}
	pelin := &familyTestClient{h: h}
	pelin.login(t, "pelin", "pelin-pass-1")
	code, raw = pelin.do(t, http.MethodPost, "/api/auth/first-password", map[string]string{
		"current_password": "pelin-pass-1", "new_password": "pelin-pass-2",
	})
	if code != http.StatusOK {
		t.Fatalf("first password: %d %s", code, raw)
	}

	type widgetResp struct {
		ID         string   `json:"id"`
		Owner      string   `json:"owner"`
		SharedWith []string `json:"shared_with"`
		City       string   `json:"city"`
	}
	createWidget := func(c *familyTestClient, body map[string]any, want int) widgetResp {
		t.Helper()
		code, raw := c.do(t, http.MethodPost, "/api/widgets", body)
		if code != want {
			t.Fatalf("POST /api/widgets %v: got %d want %d (%s)", body["title"], code, want, raw)
		}
		var out widgetResp
		if want == http.StatusOK {
			if err := json.Unmarshal(raw, &out); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	listRaw := func(c *familyTestClient) string {
		t.Helper()
		code, raw := c.do(t, http.MethodGet, "/api/widgets", nil)
		if code != http.StatusOK {
			t.Fatalf("list widgets: %d %s", code, raw)
		}
		return string(raw)
	}

	// Admin-owned widgets start private (owner empty, no sharing).
	adminWeather := createWidget(admin, map[string]any{"kind": "weather", "title": "Bayındır Hava", "city": "Bayındır"}, http.StatusOK)
	if adminWeather.Owner != "" || len(adminWeather.SharedWith) != 0 {
		t.Fatalf("admin weather ownership: %+v", adminWeather)
	}
	adminPrivate := createWidget(admin, map[string]any{"kind": "custom_json", "title": "Özel JSON", "url": stub.URL, "fields": "Sıcaklık=temp"}, http.StatusOK)
	adminShared := createWidget(admin, map[string]any{
		"kind": "custom_json", "title": "Paylaşılan", "url": stub.URL, "fields": "Sıcaklık=temp",
		"shared_with": []string{"pelin"},
	}, http.StatusOK)
	if len(adminShared.SharedWith) != 1 || adminShared.SharedWith[0] != "pelin" {
		t.Fatalf("shared_with = %v", adminShared.SharedWith)
	}
	createWidget(admin, map[string]any{
		"kind": "custom_json", "title": "Hayalet", "url": stub.URL, "shared_with": []string{"hayalet"},
	}, http.StatusBadRequest)

	// Member sees only what is explicitly shared.
	memberRaw := listRaw(pelin)
	if !strings.Contains(memberRaw, adminShared.ID) || strings.Contains(memberRaw, adminPrivate.ID) || strings.Contains(memberRaw, adminWeather.ID) {
		t.Fatalf("member widget list leaked/unshared: %s", memberRaw)
	}
	if code, raw := pelin.do(t, http.MethodGet, "/api/widgets/"+adminPrivate.ID+"/data", nil); code != http.StatusNotFound {
		t.Fatalf("unshared widget data expected 404, got %d %s", code, raw)
	}
	if code, raw := pelin.do(t, http.MethodGet, "/api/widgets/"+adminWeather.ID+"/data", nil); code != http.StatusNotFound {
		t.Fatalf("unshared weather data expected 404, got %d %s", code, raw)
	}
	if code, raw := pelin.do(t, http.MethodGet, "/api/widgets/"+adminShared.ID+"/data", nil); code != http.StatusOK {
		t.Fatalf("shared widget data expected 200, got %d %s", code, raw)
	}

	// Member creates their own personal widget; owner and non-sharing enforced server-side.
	ownWeather := createWidget(pelin, map[string]any{
		"kind": "weather", "title": "Manisa Hava", "city": "Manisa", "owner": "admin", "shared_with": []string{"admin"},
	}, http.StatusOK)
	if ownWeather.Owner != "pelin" || len(ownWeather.SharedWith) != 0 {
		t.Fatalf("member widget ownership = %+v", ownWeather)
	}
	adminOwn := createWidget(pelin, map[string]any{"kind": "notes", "title": "Notlarım", "notes": "süt al"}, http.StatusOK)
	if adminOwn.Owner != "pelin" {
		t.Fatalf("member notes owner = %q", adminOwn.Owner)
	}
	// Kişisel widget'lar yalnız sahibine görünür; yönetici de üyenin
	// kişisel widget'ını listeleyemez veya verisini okuyamaz.
	adminList := listRaw(admin)
	if strings.Contains(adminList, ownWeather.ID) || strings.Contains(adminList, adminOwn.ID) {
		t.Fatalf("admin list leaked member personal widgets: %s", adminList)
	}
	if code, raw := admin.do(t, http.MethodGet, "/api/widgets/"+ownWeather.ID+"/data", nil); code != http.StatusNotFound {
		t.Fatalf("admin member widget data expected 404, got %d %s", code, raw)
	}
	// Member cannot create infrastructure widgets.
	createWidget(pelin, map[string]any{"kind": "uptime_kuma", "title": "Kuma", "container": "uptime-kuma"}, http.StatusForbidden)
	createWidget(pelin, map[string]any{"kind": "custom_json", "title": "API", "url": stub.URL}, http.StatusForbidden)
	// Member cannot edit admin-owned (private or shared) widgets.
	createWidget(pelin, map[string]any{"id": adminWeather.ID, "kind": "weather", "title": "Hack", "city": "X"}, http.StatusForbidden)
	createWidget(pelin, map[string]any{"id": adminShared.ID, "kind": "custom_json", "title": "Hack", "url": stub.URL}, http.StatusForbidden)
	// Member edits own widget: owner stays, city updates, sharing attempts ignored.
	edited := createWidget(pelin, map[string]any{"id": ownWeather.ID, "kind": "weather", "title": "Manisa Hava", "city": "Akhisar", "shared_with": []string{"admin"}}, http.StatusOK)
	if edited.City != "Akhisar" || edited.Owner != "pelin" || len(edited.SharedWith) != 0 {
		t.Fatalf("member edit result = %+v", edited)
	}
	// Member cannot delete admin widgets; can delete own.
	if code, raw := pelin.do(t, http.MethodDelete, "/api/widgets/"+adminWeather.ID, nil); code != http.StatusForbidden {
		t.Fatalf("member delete admin widget expected 403, got %d %s", code, raw)
	}
	if code, raw := pelin.do(t, http.MethodDelete, "/api/widgets/"+adminShared.ID, nil); code != http.StatusForbidden {
		t.Fatalf("member delete shared widget expected 403, got %d %s", code, raw)
	}
	if code, raw := pelin.do(t, http.MethodDelete, "/api/widgets/"+adminOwn.ID, nil); code != http.StatusOK {
		t.Fatalf("member delete own widget expected 200, got %d %s", code, raw)
	}

	// Admin edit without shared_with preserves existing sharing; empty list clears it.
	kept := createWidget(admin, map[string]any{
		"id": adminShared.ID, "kind": "custom_json", "title": "Paylaşılan 2", "url": stub.URL, "fields": "Sıcaklık=temp",
	}, http.StatusOK)
	if len(kept.SharedWith) != 1 || kept.SharedWith[0] != "pelin" {
		t.Fatalf("admin edit dropped sharing: %+v", kept)
	}
	cleared := createWidget(admin, map[string]any{
		"id": adminShared.ID, "kind": "custom_json", "title": "Paylaşılan 3", "url": stub.URL, "fields": "Sıcaklık=temp",
		"shared_with": []string{},
	}, http.StatusOK)
	if len(cleared.SharedWith) != 0 {
		t.Fatalf("admin clear sharing failed: %+v", cleared)
	}
	if code, raw := pelin.do(t, http.MethodGet, "/api/widgets/"+adminShared.ID+"/data", nil); code != http.StatusNotFound {
		t.Fatalf("revoked shared data expected 404, got %d %s", code, raw)
	}

	// Deleting the member removes their personal widget from admin list.
	if code, raw := admin.do(t, http.MethodDelete, "/api/users/pelin", nil); code != http.StatusOK {
		t.Fatalf("delete member: %d %s", code, raw)
	}
	if strings.Contains(listRaw(admin), ownWeather.ID) {
		t.Fatalf("deleted member's widget survived")
	}
}
