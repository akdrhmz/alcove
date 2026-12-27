package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/akdrhmz/alcove/internal/store"
)

func TestResolveBeszelSummaryAndAlert(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("Authorization = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/collections/systems/records":
			_, _ = w.Write([]byte(`{"items":[
				{"id":"sys1","name":"ev-sunucu","host":"172.30.0.1","status":"up","info":{"cpu":20,"mp":40,"dp":60,"u":90000,"v":"0.21.2","la":[0.5,0.7,0.9]}},
				{"id":"sys2","name":"yedek","status":"down","info":{}}
			]}`))
		case "/api/collections/system_stats/records":
			if q := r.URL.Query().Get("filter"); q != "(system='sys1')" {
				t.Errorf("system_stats filter = %q", q)
			}
			_, _ = w.Write([]byte(`{"items":[
				{"stats":{"cpu":30,"mp":50,"dp":61,"mu":5.1,"du":99.5}},
				{"stats":{"cpu":20,"mp":40,"dp":60,"mu":5.0,"du":99.4}}
			]}`))
		case "/api/collections/containers/records":
			_, _ = w.Write([]byte(`{"items":[
				{"name":"kucuk","status":"Up 2 hours","cpu":0.04,"memory":32,"ports":""},
				{"name":"buyuk","status":"Up 3 days","cpu":1.2,"memory":512,"ports":"127.0.0.1:8080","image":"x/y:latest"}
			]}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	var out WidgetData
	if err := resolveBeszel(context.Background(), store.CustomWidget{URL: srv.URL, Secret: "test-key"}, &out); err != nil {
		t.Fatal(err)
	}
	if out.StatusText != "1/2 çevrimiçi" || out.Tone != "warn" {
		t.Fatalf("status = %q tone=%q", out.StatusText, out.Tone)
	}
	if len(out.Alerts) != 1 || out.Alerts[0] != "yedek" {
		t.Fatalf("alerts = %v", out.Alerts)
	}
	if len(out.Metrics) != 4 || out.Metrics[1].Value != "20%" {
		t.Fatalf("metrics = %+v", out.Metrics)
	}
	if len(out.StatCards) != 4 || out.StatCards[2].Sub != "5.1 GB kullanılıyor" {
		t.Fatalf("stat cards = %+v", out.StatCards)
	}
	if len(out.Nodes) != 2 || len(out.Nodes[0].Facts) != 3 || out.Nodes[0].Facts[0].Label != "Yük (1/5/15 dk)" {
		t.Fatalf("nodes = %+v", out.Nodes)
	}
	if len(out.Charts) != 1 || len(out.Charts[0].Series) != 3 || out.Charts[0].Series[0].Values[0] != 20 {
		t.Fatalf("charts = %+v", out.Charts)
	}
	if len(out.Containers) != 2 || out.Containers[0].Name != "buyuk" || out.Containers[0].Memory != "512 MB" || out.Containers[1].CPU != "<0.1%" {
		t.Fatalf("containers = %+v", out.Containers)
	}
}

func TestResolveBeszelRequiresAPIKey(t *testing.T) {
	var out WidgetData
	if err := resolveBeszel(context.Background(), store.CustomWidget{URL: "http://127.0.0.1:1"}, &out); err == nil {
		t.Fatal("missing API key should fail")
	}
}

func TestResolveWeatherWithMockOpenMeteo(t *testing.T) {
	geoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("name") != "Denizli" {
			t.Errorf("unexpected city query %q", r.URL.Query().Get("name"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": []map[string]any{{"name": "Denizli", "admin1": "İzmir", "latitude": 38.2, "longitude": 27.6}},
		})
	}))
	defer geoSrv.Close()
	fcSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("latitude") == "" {
			t.Errorf("missing latitude")
		}
		_, _ = w.Write([]byte(`{"current":{"temperature_2m":18.4,"apparent_temperature":17.1,"weather_code":0,"wind_speed_10m":12.2}}`))
	}))
	defer fcSrv.Close()
	oldGeo, oldFc := weatherGeocodeEndpoint, weatherForecastEndpoint
	weatherGeocodeEndpoint, weatherForecastEndpoint = geoSrv.URL, fcSrv.URL
	defer func() { weatherGeocodeEndpoint, weatherForecastEndpoint = oldGeo, oldFc }()

	var out WidgetData
	if err := resolveWeather(context.Background(), store.CustomWidget{City: "Denizli"}, &out); err != nil {
		t.Fatal(err)
	}
	if out.StatusText != "Açık · 18°C" || out.Tone != "ok" || out.Condition != "Açık" {
		t.Fatalf("status = %q tone=%q condition=%q", out.StatusText, out.Tone, out.Condition)
	}
	if len(out.Metrics) != 4 || out.Metrics[0].Value != "18°C" || out.Metrics[3].Value != "Denizli, İzmir" {
		t.Fatalf("metrics = %+v", out.Metrics)
	}
}
