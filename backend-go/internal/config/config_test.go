package config

import (
	"testing"

	"apppanda/internal/pyjson"
)

func TestOrdenDeTablasYDefaults(t *testing.T) {
	cfg, err := Parse(`
[http]
port = 9999
[apps.zeta]
label = "Z"
cmd = ["a", "b"]
[apps.alfa]
label = "A"
[scenes.cine]
label = "Cine"
`)
	if err != nil {
		t.Fatal(err)
	}
	ApplyDefaults(cfg)
	if k := cfg.Sub("apps").Keys(); len(k) != 2 || k[0] != "zeta" || k[1] != "alfa" {
		t.Fatalf("orden de apps %v", k)
	}
	if cfg.Sub("http").Int("port", 0) != 9999 || cfg.Sub("http").String("host", "") != "127.0.0.1" {
		t.Fatal("defaults de http")
	}
	if cfg.Sub("alerts").Sub("disk_pct").Int("cooldown_s", 0) != 3600 {
		t.Fatal("defaults de alerts")
	}
	if got := pyjson.MarshalString(cfg.Sub("apps").Sub("zeta")); got != `{"label": "Z", "cmd": ["a", "b"]}` {
		t.Fatal(got)
	}
	if got := pyjson.MarshalString(cfg.Sub("sudo_app").Value("approval_timeout_s")); got != "60" {
		t.Fatal(got)
	}
}
