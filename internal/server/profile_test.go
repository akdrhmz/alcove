package server

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestProfileEndpointUpdatesIdentityAndRenames(t *testing.T) {
	_, h := newTestServer(t)
	admin := &familyTestClient{h: h}
	code, raw := admin.do(t, http.MethodPost, "/api/auth/setup", setupBody("Kadir", "admin-pass-123"))
	if code != http.StatusOK {
		t.Fatalf("setup: %d %s", code, raw)
	}
	var setup map[string]any
	if err := json.Unmarshal(raw, &setup); err != nil {
		t.Fatal(err)
	}
	admin.csrf, _ = setup["csrf"].(string)
	if setup["display_name"] != "" || setup["avatar"] != "" {
		t.Fatalf("setup identity fields missing: %#v", setup)
	}

	// Display name and preset avatar do not require the current password.
	code, raw = admin.do(t, http.MethodPut, "/api/auth/profile", map[string]any{
		"username": "Kadir", "display_name": "Kadir Hamza", "avatar": "preset:aurora",
	})
	if code != http.StatusOK {
		t.Fatalf("profile update: %d %s", code, raw)
	}
	var updated map[string]any
	if err := json.Unmarshal(raw, &updated); err != nil {
		t.Fatal(err)
	}
	if updated["display_name"] != "Kadir Hamza" || updated["avatar"] != "preset:aurora" {
		t.Fatalf("unexpected update response: %#v", updated)
	}
	code, raw = admin.do(t, http.MethodGet, "/api/auth/status", nil)
	if code != http.StatusOK {
		t.Fatalf("status: %d %s", code, raw)
	}
	var status map[string]any
	if err := json.Unmarshal(raw, &status); err != nil {
		t.Fatal(err)
	}
	if status["username"] != "Kadir" || status["display_name"] != "Kadir Hamza" || status["avatar"] != "preset:aurora" {
		t.Fatalf("status identity not refreshed: %#v", status)
	}
	code, raw = admin.do(t, http.MethodGet, "/api/auth/profile", nil)
	if code != http.StatusOK || string(raw) == "" {
		t.Fatalf("get profile: %d %s", code, raw)
	}
	var profile map[string]any
	if err := json.Unmarshal(raw, &profile); err != nil {
		t.Fatal(err)
	}
	if profile["display_name"] != "Kadir Hamza" || profile["avatar"] != "preset:aurora" {
		t.Fatalf("get profile mismatch: %#v", profile)
	}

	// Invalid avatar is rejected.
	code, raw = admin.do(t, http.MethodPut, "/api/auth/profile", map[string]any{
		"username": "Kadir", "display_name": "Kadir Hamza", "avatar": "preset:yok",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("invalid avatar accepted: %d %s", code, raw)
	}

	// Create a member and sign in on a separate client.
	code, raw = admin.do(t, http.MethodPost, "/api/users", map[string]any{
		"username": "ayse", "password": "ayse-pass-123", "folders": []string{"family"}, "apps": []string{"jellyfin"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create member: %d %s", code, raw)
	}
	member := &familyTestClient{h: h}
	login := member.login(t, "ayse", "ayse-pass-123")
	if login["must_change_password"] != true {
		t.Fatalf("new member must change password; got %#v", login)
	}
	// Change the temporary password so the member can use the profile API.
	var firstPassword map[string]any
	code, raw = member.do(t, http.MethodPost, "/api/auth/first-password", map[string]string{
		"current_password": "ayse-pass-123", "new_password": "ayse-own-pass-456",
	})
	if code != http.StatusOK {
		t.Fatalf("first password: %d %s", code, raw)
	}
	if err := json.Unmarshal(raw, &firstPassword); err != nil {
		t.Fatal(err)
	}
	memberPassword := "ayse-own-pass-456"
	// Display name and preset avatar update without a current password.
	code, raw = member.do(t, http.MethodPut, "/api/auth/profile", map[string]any{
		"username": "ayse", "display_name": "Ayşe", "avatar": "preset:forest", "current_password": "",
	})
	if code != http.StatusOK {
		t.Fatalf("display name update: %d %s", code, raw)
	}
	// Rename requires the current password; wrong/missing are rejected.
	for _, pass := range []string{"", "yanlis"} {
		code, _ = member.do(t, http.MethodPut, "/api/auth/profile", map[string]any{
			"username": "ayse.yeni", "display_name": "Ayşe", "avatar": "preset:forest", "current_password": pass,
		})
		if code != http.StatusBadRequest {
			t.Fatalf("rename with password %q status=%d", pass, code)
		}
	}
	code, raw = member.do(t, http.MethodPut, "/api/auth/profile", map[string]any{
		"username": "ayse.yeni", "display_name": "Ayşe Yeni", "avatar": "preset:forest", "current_password": memberPassword,
	})
	if code != http.StatusOK {
		t.Fatalf("rename member: %d %s", code, raw)
	}
	// Session still works after rename and reports the new identity.
	code, raw = member.do(t, http.MethodGet, "/api/auth/status", nil)
	if code != http.StatusOK {
		t.Fatalf("member status after rename: %d %s", code, raw)
	}
	var memberStatus map[string]any
	if err := json.Unmarshal(raw, &memberStatus); err != nil {
		t.Fatal(err)
	}
	if memberStatus["username"] != "ayse.yeni" || memberStatus["display_name"] != "Ayşe Yeni" {
		t.Fatalf("member status identity mismatch: %#v", memberStatus)
	}
	// Old credentials no longer work; new username does.
	fresh := &familyTestClient{h: h}
	code, _ = fresh.do(t, http.MethodPost, "/api/auth/login", map[string]string{"username": "ayse", "password": memberPassword})
	if code != http.StatusUnauthorized {
		t.Fatalf("old username login status=%d", code)
	}
	fresh.login(t, "ayse.yeni", memberPassword)
	// Admin's user list includes both the updated admin identity and the renamed member.
	code, raw = admin.do(t, http.MethodGet, "/api/users", nil)
	if code != http.StatusOK {
		t.Fatalf("list users: %d %s", code, raw)
	}
	var users struct {
		Items []struct {
			Username    string `json:"username"`
			DisplayName string `json:"display_name"`
			Avatar      string `json:"avatar"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &users); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, u := range users.Items {
		if u.Username == "ayse.yeni" && u.DisplayName == "Ayşe Yeni" && u.Avatar == "preset:forest" {
			seen["member"] = true
		}
		if u.Username == "Kadir" && u.DisplayName == "Kadir Hamza" && u.Avatar == "preset:aurora" {
			seen["admin"] = true
		}
	}
	if !seen["member"] || !seen["admin"] {
		t.Fatalf("user list identity missing: %#v", users.Items)
	}
}

func TestProfileRenameWithoutSessionIsUnauthorized(t *testing.T) {
	_, h := newTestServer(t)
	anon := &familyTestClient{h: h}
	code, _ := anon.do(t, http.MethodGet, "/api/auth/profile", nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("anonymous profile GET: %d", code)
	}
	code, _ = anon.do(t, http.MethodPut, "/api/auth/profile", map[string]any{"username": "baska"})
	if code != http.StatusUnauthorized {
		t.Fatalf("anonymous profile PUT: %d", code)
	}
}
