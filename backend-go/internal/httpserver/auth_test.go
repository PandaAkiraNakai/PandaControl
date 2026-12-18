package httpserver

import (
	"net/http"
	"testing"
)

// La torre se habla a sí misma por 127.0.0.1 en los tests: es una IP local,
// así que la identidad de Tailscale nunca basta y solo vale el token.
func TestAuthIPLocalSoloToken(t *testing.T) {
	f := newFake(t)
	f.server.ts = NewTailscaleAuth([]string{"dueño@github"}, 60)
	f.server.ts.Whois = func(string) (string, bool) { return "dueño@github", true }
	if !IsTailscaleIP("100.71.0.1") {
		t.Fatal("rango de Tailscale")
	}
	if r := f.get(t, "/api/v1/caffeine", ""); r.status != 401 {
		t.Fatalf("IP local sin token = %d, quiero 401", r.status)
	}
	if r := f.get(t, "/api/v1/caffeine", token); r.status != 200 {
		t.Fatalf("IP local con token = %d", r.status)
	}
}

func TestAuthRequireTokenYLimitados(t *testing.T) {
	f := newFake(t)
	f.server.requireToken = true
	f.server.limitados = []TokenLimitado{{
		Nombre: "triptico", Token: "tok-limitado",
		Rutas: []string{"GET /api/v1/caffeine", "POST /api/v1/enlace/sonar"},
	}}
	if r := f.get(t, "/api/v1/caffeine", ""); r.status != 401 {
		t.Fatalf("sin token = %d", r.status)
	}
	if r := f.get(t, "/api/v1/caffeine", token); r.status != 200 {
		t.Fatalf("token completo = %d", r.status)
	}
	if r := f.get(t, "/api/v1/caffeine", "tok-limitado"); r.status != 200 {
		t.Fatalf("limitado en ruta permitida = %d", r.status)
	}
	if r := f.get(t, "/api/v1/clipboard", "tok-limitado"); r.status != 401 {
		t.Fatalf("limitado fuera de su alcance = %d", r.status)
	}
	if r := f.post(t, "/api/v1/caffeine/on", map[string]any{}, "tok-limitado"); r.status != 401 {
		t.Fatalf("limitado con método no permitido = %d", r.status)
	}
	if r := f.get(t, "/api/v1/events", "tok-limitado"); r.status != 401 {
		t.Fatalf("limitado no debe abrir el SSE = %d", r.status)
	}
}

func TestOrigenRechazado(t *testing.T) {
	f := newFake(t)
	r := f.do(t, "POST", "/api/v1/clipboard", []byte(`{"text":"x"}`),
		map[string]string{"Origin": "http://malo.example"}, token)
	if r.status != http.StatusForbidden {
		t.Fatalf("con Origin = %d, quiero 403", r.status)
	}
	if r := f.get(t, "/api/v1/caffeine", token); r.status != 200 {
		t.Fatalf("sin Origin = %d", r.status)
	}
}

// El askpass habla desde la IP propia sin Bearer: su token interno basta para
// pedir sudo, pero no abre nada más.
func TestSudoRequestConTokenInterno(t *testing.T) {
	f := newFake(t)
	f.server.requireToken = true
	r := f.do(t, "POST", "/api/v1/sudo/request", []byte(`{"prompt":"p","command":"true"}`),
		map[string]string{"X-Internal-Token": internalToken, "Content-Type": "application/json"}, "")
	if r.status != 200 {
		t.Fatalf("sudo/request con token interno = %d %s", r.status, r.body)
	}
	r = f.do(t, "POST", "/api/v1/clipboard", []byte(`{"text":"x"}`),
		map[string]string{"X-Internal-Token": internalToken}, "")
	if r.status != 401 {
		t.Fatalf("el token interno no debe abrir otras rutas = %d", r.status)
	}
}
