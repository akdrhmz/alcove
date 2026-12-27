package config

import "testing"

func TestDemoNeverEnablesHostTerminal(t *testing.T) {
	for _, tt := range []struct {
		demo, terminal string
		want           bool
	}{
		{"1", "", false}, {"true", "true", false}, {"", "", true}, {"", "false", false},
	} {
		cfg, err := Load(func(key string) string {
			return map[string]string{"ALCOVE_DEMO": tt.demo, "ALCOVE_ENABLE_TERMINAL": tt.terminal}[key]
		})
		if err != nil || cfg.EnableTerminal != tt.want {
			t.Fatalf("demo=%q terminal=%q: enabled=%v want=%v err=%v", tt.demo, tt.terminal, cfg.EnableTerminal, tt.want, err)
		}
	}
}

func TestParseTrustedProxies(t *testing.T) {
	got, err := parseTrustedProxies("")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "127.0.0.0/8" || got[1] != "::1/128" {
		t.Fatalf("default trusted proxies = %v", got)
	}

	got, err = parseTrustedProxies("172.18.0.5, 10.20.0.0/16, ::1")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"172.18.0.5/32", "10.20.0.0/16", "::1/128"}
	if len(got) != len(want) {
		t.Fatalf("trusted proxies = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("trusted proxies[%d] = %q, want %q", i, got[i], want[i])
		}
	}

	if _, err := parseTrustedProxies("not-an-ip"); err == nil {
		t.Fatal("invalid trusted proxy must be rejected")
	}
}
