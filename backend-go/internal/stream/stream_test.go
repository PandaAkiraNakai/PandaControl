package stream

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"apppanda/internal/config"
	"apppanda/internal/pyjson"
)

func cfgCon(t *testing.T) (*config.Map, string) {
	t.Helper()
	dir := t.TempDir()
	cfg := config.NewMap()
	s := config.NewMap()
	s.Set("config_dir", dir)
	cfg.Set("stream", s)
	return cfg, dir
}

func escribir(t *testing.T, dir, nombre, txt string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, nombre), []byte(txt), 0o600); err != nil {
		t.Fatal(err)
	}
}

func fijarHooks(t *testing.T, sesionIni string, escucha *bool) (unlocks, starts *int) {
	t.Helper()
	u, s := 0, 0
	estado := sesionIni
	SessionState = func() *pyjson.Obj { return pyjson.New("state", estado) }
	ExecuteUnlock = func() string { u++; estado = "unlocked"; return "ok" }
	Escuchando = func(int) bool { return *escucha }
	IniciarUnidad = func(string) string { s++; *escucha = true; return "ok" }
	espera, intentos = time.Millisecond, 3
	t.Cleanup(func() {
		SessionState, ExecuteUnlock = nil, nil
		Escuchando, IniciarUnidad = escuchando, iniciarUnidad
		espera, intentos = 500*time.Millisecond, 40
	})
	return &u, &s
}

func TestEstadoLeeIdentidadYApps(t *testing.T) {
	cfg, dir := cfgCon(t)
	escribir(t, dir, "sunshine_state.json", `{"root":{"uniqueid":"0A1B2C3D-0000-4000-8000-00000000CAFE"}}`)
	escribir(t, dir, "apps.json", `{"apps":[{"name":"Escritorio"},{"name":""},{"name":"Steam Big Picture"}]}`)
	on := true
	fijarHooks(t, "unlocked", &on)

	j := string(pyjson.Marshal(Estado(cfg)))
	for _, want := range []string{`"activo": true`, `"uniqueid": "0A1B2C3D-0000-4000-8000-00000000CAFE"`,
		`{"nombre": "Escritorio", "id": "152031753"}`, `{"nombre": "Steam Big Picture", "id": "`, `"sesion": "unlocked"`, `"instalado": true`} {
		if !strings.Contains(j, want) {
			t.Errorf("falta %s en %s", want, j)
		}
	}
}

func TestEstadoSinArchivos(t *testing.T) {
	cfg, _ := cfgCon(t)
	off := false
	fijarHooks(t, "login", &off)
	j := string(pyjson.Marshal(Estado(cfg)))
	if !strings.Contains(j, `"apps": []`) || !strings.Contains(j, `"uniqueid": ""`) {
		t.Errorf("estado vacío inesperado: %s", j)
	}
}

func TestPrepararDesbloqueaYArranca(t *testing.T) {
	cfg, _ := cfgCon(t)
	off := false
	unlocks, starts := fijarHooks(t, "locked", &off)

	r := Preparar(cfg)
	if r.GetOr("result", "") != "ok" {
		t.Fatalf("result = %v", r.GetOr("result", ""))
	}
	if *unlocks != 1 || *starts != 1 {
		t.Errorf("unlocks=%d starts=%d, quería 1 y 1", *unlocks, *starts)
	}
}

func TestPrepararYaListoNoTocaNada(t *testing.T) {
	cfg, _ := cfgCon(t)
	on := true
	unlocks, starts := fijarHooks(t, "unlocked", &on)
	if r := Preparar(cfg); r.GetOr("result", "") != "ok" {
		t.Fatalf("result = %v", r.GetOr("result", ""))
	}
	if *unlocks != 0 || *starts != 0 {
		t.Errorf("no debía hacer nada: unlocks=%d starts=%d", *unlocks, *starts)
	}
}

func TestPrepararFallaSiNoDesbloquea(t *testing.T) {
	cfg, _ := cfgCon(t)
	off := false
	_, starts := fijarHooks(t, "login", &off)
	ExecuteUnlock = func() string { return "plasmalogin no respondió" }
	r := Preparar(cfg)
	if got := r.GetOr("result", "").(string); !strings.HasPrefix(got, "desbloquear: ") {
		t.Errorf("result = %q", got)
	}
	if *starts != 0 {
		t.Error("no debía arrancar Sunshine sin sesión")
	}
}

func TestPrepararPuertoNuncaAbre(t *testing.T) {
	cfg, _ := cfgCon(t)
	off := false
	fijarHooks(t, "unlocked", &off)
	IniciarUnidad = func(string) string { return "ok" } // arranca, pero no escucha
	r := Preparar(cfg)
	if got := r.GetOr("result", "").(string); !strings.Contains(got, "no abrió el puerto") {
		t.Errorf("result = %q", got)
	}
}

// IDs reales que Sunshine 2026.1214 dio en la torre (moonlight list --csv).
func TestIdsComoSunshine(t *testing.T) {
	assets := "/usr/share/sunshine"
	if _, err := os.Stat(filepath.Join(assets, "desktop.png")); err != nil {
		t.Skip("sin los assets de Sunshine")
	}
	casos := []struct{ nombre, img, want string }{
		{"Escritorio", "desktop.png", "1292427744"},
		{"Escritorio (modo cama)", "desktop.png", "1241361026"},
		{"Steam Big Picture (modo cama)", "steam.png", "379515977"},
	}
	for i, c := range casos {
		if got, _ := idsApp(c.nombre, c.img, i, assets); got != c.want {
			t.Errorf("%s: id %s, quería %s", c.nombre, got, c.want)
		}
	}
}

func TestIdsColisionUsaIndice(t *testing.T) {
	cfg, dir := cfgCon(t)
	escribir(t, dir, "apps.json", `{"apps":[{"name":"A"},{"name":"A"}]}`)
	on := true
	fijarHooks(t, "unlocked", &on)
	_, conIndice := idsApp("A", "", 1, "/nada")
	j := string(pyjson.Marshal(Estado(cfg)))
	if !strings.Contains(j, `"id": "`+conIndice+`"`) {
		t.Errorf("la segunda A debía usar el id con índice %s: %s", conIndice, j)
	}
}
