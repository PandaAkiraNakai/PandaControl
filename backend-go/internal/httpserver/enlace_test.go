package httpserver

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"apppanda/internal/enlace"
)

func conEnlace(t *testing.T) (*fake, *enlace.Enlace, string) {
	t.Helper()
	f := newFake(t)
	cfg := f.server.api.Ctx.Cfg
	desc := t.TempDir()
	cfg.Section("enlace").Set("descargas", desc)
	cfg.Section("enlace").Set("cache_dir", t.TempDir())
	e := enlace.New(cfg, f.broker, nil)
	f.server.api.Ctx.Enlace = e
	return f, e, desc
}

func TestEnlaceRutas(t *testing.T) {
	f, e, desc := conEnlace(t)

	// Sin token: 401 como el resto de la API.
	if r := f.post(t, "/api/v1/enlace/estado", map[string]any{}, ""); r.status != 401 {
		t.Fatalf("sin token = %d", r.status)
	}

	// Estado del celu.
	r := f.post(t, "/api/v1/enlace/estado", map[string]any{
		"name": "Honor", "battery": 55, "charging": true, "ips": []string{"192.168.1.5"},
	}, token)
	j := jsonOf(t, r.body)
	if r.status != 200 || j["nombre"] != "Honor" || j["bateria"] != float64(55) || j["cargando"] != true {
		t.Fatalf("estado: %d %s", r.status, r.body)
	}
	if r := f.get(t, "/api/v1/enlace/celu", token); r.status != 200 || !strings.Contains(string(r.body), `"Honor"`) {
		t.Fatalf("celu: %d %s", r.status, r.body)
	}

	// Ack de aviso.
	a, _ := e.Avisar("t", "m")
	r = f.post(t, "/api/v1/enlace/aviso/"+a.ID+"/ack", nil, token)
	if j := jsonOf(t, r.body); r.status != 200 || j["removed"] != true {
		t.Fatalf("ack: %d %s", r.status, r.body)
	}

	// Abrir: solo http(s).
	if r := f.post(t, "/api/v1/enlace/abrir", map[string]any{"url": "file:///etc/passwd"}, token); r.status != 422 {
		t.Fatalf("abrir file:// = %d %s", r.status, r.body)
	}
	// Llamada con estado inválido.
	if r := f.post(t, "/api/v1/enlace/llamada", map[string]any{"state": "x"}, token); r.status != 422 {
		t.Fatalf("llamada inválida = %d", r.status)
	}

	// Subida del celu.
	r = f.do(t, "POST", "/api/v1/enlace/subir", []byte("hola mundo"),
		map[string]string{"X-Filename": "nota%20%C3%BAtil.txt", "X-Notify": "0"}, token)
	if r.status != 200 {
		t.Fatalf("subir: %d %s", r.status, r.body)
	}
	if b, err := os.ReadFile(filepath.Join(desc, "nota útil.txt")); err != nil || string(b) != "hola mundo" {
		t.Fatalf("archivo subido: %v %q", err, b)
	}
	r = f.do(t, "POST", "/api/v1/enlace/subir", []byte("x"),
		map[string]string{"X-Filename": "../../malo.txt", "X-Notify": "0"}, token)
	if r.status != 200 || !strings.Contains(string(r.body), filepath.Join(desc, "malo.txt")) {
		t.Fatalf("la ruta debería quedar dentro de Descargas: %d %s", r.status, r.body)
	}

	// Archivo ofrecido al celu.
	p := filepath.Join(t.TempDir(), "foto.jpg")
	if err := os.WriteFile(p, []byte("JPEGDATA"), 0o600); err != nil {
		t.Fatal(err)
	}
	fh, _ := os.Open(p)
	s, err := e.Ofrecer(fh, "foto.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if rp := e.Replay(); len(rp) != 1 || rp[0].Tipo != "archivo" {
		t.Fatalf("replay antes de bajar: %+v", rp)
	}
	req, _ := http.NewRequest("GET", f.base+"/api/v1/enlace/archivo/"+s.ID, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || string(body) != "JPEGDATA" || res.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("descarga: %d %q %s", res.StatusCode, body, res.Header.Get("Content-Type"))
	}
	if rp := e.Replay(); len(rp) != 0 {
		t.Fatalf("tras bajarlo no debería reenviarse: %+v", rp)
	}
	if r := f.get(t, "/api/v1/enlace/archivo/noexiste", token); r.status != 404 {
		t.Fatalf("archivo inexistente = %d", r.status)
	}
}

func TestModoEnlaceBloqueaElResto(t *testing.T) {
	f, _, _ := conEnlace(t)
	f.server.api.Ctx.Cfg.Section("modo").Set("enlace", true)
	if r := f.get(t, "/api/v1/caffeine", token); r.status != 404 {
		t.Fatalf("caffeine en modo enlace = %d", r.status)
	}
	if r := f.post(t, "/api/v1/power/reboot", nil, token); r.status != 404 {
		t.Fatalf("power en modo enlace = %d", r.status)
	}
	if r := f.get(t, "/api/v1/enlace/celu", token); r.status != 200 {
		t.Fatalf("enlace en modo enlace = %d", r.status)
	}
	// Las lecturas de la pantalla Inicio sí responden.
	if r := f.get(t, "/api/v1/status/temps", token); r.status == 404 {
		t.Fatalf("status/temps en modo enlace = %d", r.status)
	}
	if r := f.get(t, "/api/v1/metrics", token); r.status != 404 {
		t.Fatalf("metrics en modo enlace = %d", r.status)
	}
	if r := f.get(t, "/api/v1/health", ""); r.status != 200 {
		t.Fatalf("health = %d", r.status)
	}
}
