package store

import "testing"

func TestNormalizeWidgetWeatherAndContainer(t *testing.T) {
	w, err := normalizeWidget(CustomWidget{Kind: "weather", Title: "Hava", City: "Denizli", URL: "https://ignored.example"})
	if err != nil {
		t.Fatal(err)
	}
	if w.URL != "" || w.Container != "" || w.City != "Denizli" {
		t.Fatalf("weather normalization = %+v", w)
	}
	if _, err := normalizeWidget(CustomWidget{Kind: "weather", Title: "Hava"}); err == nil {
		t.Fatal("weather without city should fail")
	}

	w, err = normalizeWidget(CustomWidget{Kind: "uptime_kuma", Title: "Kuma", Container: "uptime-kuma", URL: ""})
	if err != nil {
		t.Fatal(err)
	}
	if w.Container != "uptime-kuma" || w.Slug != "default" {
		t.Fatalf("container widget = %+v", w)
	}
	if _, err := normalizeWidget(CustomWidget{Kind: "uptime_kuma", Title: "Kuma", Container: "../etc"}); err == nil {
		t.Fatal("invalid container name should fail")
	}
	if _, err := normalizeWidget(CustomWidget{Kind: "custom_json", Title: "API", Container: "app"}); err == nil {
		t.Fatal("custom_json container should fail")
	}

	w, err = normalizeWidget(CustomWidget{Kind: "adguard", Title: "AdGuard", URL: "http://127.0.0.1:3000/", OpenURL: "https://adguard.example.com/"})
	if err != nil {
		t.Fatal(err)
	}
	if w.URL != "http://127.0.0.1:3000" || w.OpenURL != "https://adguard.example.com" {
		t.Fatalf("open url normalization = %+v", w)
	}
	if _, err := normalizeWidget(CustomWidget{Kind: "adguard", Title: "AdGuard", URL: "http://127.0.0.1:3000", OpenURL: "javascript:alert(1)"}); err == nil {
		t.Fatal("non-http open_url should fail")
	}
	w, err = normalizeWidget(CustomWidget{Kind: "notes", Title: "Not", OpenURL: "https://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if w.OpenURL != "" {
		t.Fatalf("notes open_url should be cleared: %+v", w)
	}
}

func TestWidgetOwnershipNormalizationAndVisibility(t *testing.T) {
	// Personal kinds never carry a sharing list, even if one is submitted.
	w, err := normalizeWidget(CustomWidget{Kind: "weather", Title: "Hava", City: "Manisa", Owner: " Pelin ", SharedWith: []string{"admin"}})
	if err != nil {
		t.Fatal(err)
	}
	if w.Owner != "Pelin" || len(w.SharedWith) != 0 {
		t.Fatalf("weather ownership = %+v", w)
	}
	// System kinds dedupe/sort shared usernames.
	w, err = normalizeWidget(CustomWidget{Kind: "uptime_kuma", Title: "Kuma", Container: "uptime-kuma", SharedWith: []string{"Pelin", "pelis", "pelin", " "}})
	if err != nil {
		t.Fatal(err)
	}
	if len(w.SharedWith) != 2 || w.SharedWith[0] != "pelin" || w.SharedWith[1] != "pelis" {
		t.Fatalf("shared_with normalization = %v", w.SharedWith)
	}
	if !IsPersonalWidgetKind("Weather") || !IsPersonalWidgetKind("notes") || IsPersonalWidgetKind("uptime_kuma") {
		t.Fatal("IsPersonalWidgetKind mismatch")
	}

	adminWidget := CustomWidget{ID: "a1", Kind: "adguard", SharedWith: []string{"pelin"}}
	if !WidgetVisible(adminWidget, "admin", true) || !WidgetVisible(adminWidget, "pelin", false) {
		t.Fatal("shared admin widget should be visible to admin and pelin")
	}
	if WidgetVisible(adminWidget, "omer", false) {
		t.Fatal("unshared member must not see admin widget")
	}
	personal := CustomWidget{ID: "p1", Kind: "weather", Owner: "pelin"}
	if !WidgetVisible(personal, "pelin", false) || WidgetVisible(personal, "omer", false) || WidgetVisible(personal, "admin", true) {
		t.Fatal("personal widget visibility mismatch")
	}
	adminPersonal := CustomWidget{ID: "p3", Kind: "weather"}
	if !WidgetVisible(adminPersonal, "admin", true) || WidgetVisible(adminPersonal, "pelin", false) {
		t.Fatal("admin personal widget should stay admin-only")
	}
	mixed := CustomWidget{ID: "p2", Kind: "weather", Owner: "Pelin"}
	if !WidgetVisible(mixed, "pelin", false) || !WidgetVisible(mixed, "PELIN", false) {
		t.Fatal("case-insensitive owner visibility mismatch")
	}
}
