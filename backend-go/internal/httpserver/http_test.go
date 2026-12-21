package httpserver

// Port de backend/tests/test_http.py (servidor real en un puerto efímero de
// 127.0.0.1 con una API falsa) más pruebas de SSE, sudo, archivos y temas.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"apppanda/internal/askpass"
	"apppanda/internal/config"
	"apppanda/internal/core"
	"apppanda/internal/pyjson"
	"apppanda/internal/sudobroker"
)

const token = "token-de-prueba"
const internalToken = "interno-de-prueba"

var png = []byte("\x89PNG\r\n\x1a\nfalso")

type fake struct {
	mu        sync.Mutex
	caffeine  *pyjson.Obj
	llamadas  []string
	moves     [][2]int
	cover     string
	server    *Server
	base      string
	broker    *EventBroker
	sudo      *sudobroker.Broker
	sharedDir string
	themesDir string
}

func (f *fake) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.llamadas...)
}

func (f *fake) reset() {
	f.mu.Lock()
	f.llamadas = nil
	f.moves = nil
	f.mu.Unlock()
}

func newFake(t *testing.T) *fake {
	t.Helper()
	f := &fake{caffeine: pyjson.New("active", false, "backend", "systemd", "until", nil, "remaining_s", nil)}
	f.sharedDir = t.TempDir()
	f.themesDir = t.TempDir()
	cfg, err := config.Parse(fmt.Sprintf(`
[apps.steam]
label = "Steam"
cmd = ["uwsm", "app", "--", "steam.desktop"]
[apps.sinicono]
label = "Sin ícono"
cmd = ["true"]
[files]
shared_dirs = [%q]
max_upload_mb = 1
[themes]
dir = %q
[sudo_app]
internal_token = %q
approval_timeout_s = 2
`, f.sharedDir, f.themesDir, internalToken))
	if err != nil {
		t.Fatal(err)
	}
	config.ApplyDefaults(cfg)
	f.broker = NewEventBroker()
	f.sudo = sudobroker.New()
	audit := core.NewAudit(filepath.Join(t.TempDir(), "audit.log"))
	api := &API{
		Ctx: &Context{Cfg: cfg, Broker: f.broker, Sudo: f.sudo, Audit: audit},
		CaffeineState: func() *pyjson.Obj {
			f.mu.Lock()
			defer f.mu.Unlock()
			return f.caffeine.Copy()
		},
		CaffeineSet: func(on bool, minutes *int) string {
			f.mu.Lock()
			defer f.mu.Unlock()
			m := "None"
			if minutes != nil {
				m = fmt.Sprint(*minutes)
			}
			f.llamadas = append(f.llamadas, fmt.Sprintf("caffeine(%v,%s)", on, m))
			f.caffeine.Set("active", on)
			return "ok"
		},
		AppIconPNG: func(name string, _ *config.Map) []byte {
			if name == "steam" {
				return png
			}
			return nil
		},
		SteamCoverPath: func(appid string) string {
			if appid == "620" {
				return f.cover
			}
			return ""
		},
		InputMouseMove: func(dx, dy int) string {
			f.mu.Lock()
			f.moves = append(f.moves, [2]int{dx, dy})
			f.mu.Unlock()
			return "ok"
		},
		DockerAction: func(_ *config.Map, name, action string) string {
			f.mu.Lock()
			f.llamadas = append(f.llamadas, "docker:"+name+":"+action)
			f.mu.Unlock()
			return "acción inválida: " + action
		},
	}
	s, err := Start(api, f.broker, Options{Host: "127.0.0.1", Port: 0, Tokens: []string{token}, Audit: audit})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.server = s
	f.base = fmt.Sprintf("http://127.0.0.1:%d", s.Port())
	return f
}

type resp struct {
	status int
	ctype  string
	body   []byte
	header http.Header
}

func (f *fake) do(t *testing.T, method, path string, body []byte, headers map[string]string, tok string) resp {
	t.Helper()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, _ := http.NewRequest(method, f.base+path, rd)
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	data, _ := io.ReadAll(r.Body)
	return resp{r.StatusCode, r.Header.Get("Content-Type"), data, r.Header}
}

func (f *fake) get(t *testing.T, path, tok string) resp { return f.do(t, "GET", path, nil, nil, tok) }

func (f *fake) post(t *testing.T, path string, body any, tok string) resp {
	var data []byte
	if b, ok := body.([]byte); ok {
		data = b
	} else {
		data, _ = json.Marshal(body)
	}
	return f.do(t, "POST", path, data, nil, tok)
}

func jsonOf(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("JSON inválido: %s", b)
	}
	return m
}

// ─── Port directo de test_http.py ────────────────────────────────────────────

func TestHTTP(t *testing.T) {
	f := newFake(t)

	t.Run("health es público", func(t *testing.T) {
		r := f.get(t, "/api/v1/health", "")
		if r.status != 200 || string(r.body) != `{"ok": true, "version": "0.4.0"}` {
			t.Fatalf("%d %s", r.status, r.body)
		}
	})
	t.Run("preparar stream exige X-Confirm", func(t *testing.T) {
		if r := f.post(t, "/api/v1/stream/preparar", map[string]any{}, token); r.status != 428 {
			t.Fatalf("%d %s", r.status, r.body)
		}
	})
	t.Run("sin token 401", func(t *testing.T) {
		if f.get(t, "/api/v1/caffeine", "").status != 401 || f.get(t, "/api/v1/caffeine", "malo").status != 401 {
			t.Fatal("debería ser 401")
		}
	})
	t.Run("ruta inexistente 404", func(t *testing.T) {
		if r := f.get(t, "/api/v1/no-existe", token); r.status != 404 || string(r.body) != `{"error": "not found"}` {
			t.Fatalf("%d %s", r.status, r.body)
		}
	})
	t.Run("resumen exige auth y cuenta los sudo pendientes", func(t *testing.T) {
		if f.get(t, "/api/v1/resumen", "").status != 401 {
			t.Fatal("sin token debería ser 401")
		}
		antes := jsonOf(t, f.get(t, "/api/v1/resumen", token).body)
		if antes["sudo_pendientes"] != float64(0) || antes["cafeina"] != false {
			t.Fatalf("estado inicial inesperado: %v", antes)
		}
		rid := f.sudo.NewRequest("[sudo] contraseña", "sudo pacman -Syu")
		defer f.sudo.Decide(rid, false)
		r := f.get(t, "/api/v1/resumen", token)
		if r.status != 200 {
			t.Fatalf("%d %s", r.status, r.body)
		}
		j := jsonOf(t, r.body)
		if j["sudo_pendientes"] != float64(1) {
			t.Fatalf("esperaba 1 sudo pendiente: %v", j)
		}
		// Nunca debe filtrar el comando ni el prompt del sudo
		if strings.Contains(string(r.body), "pacman") {
			t.Fatalf("el resumen filtra el comando: %s", r.body)
		}
	})
	t.Run("caffeine estado", func(t *testing.T) {
		r := f.get(t, "/api/v1/caffeine", token)
		if r.status != 200 || jsonOf(t, r.body)["backend"] != "systemd" {
			t.Fatalf("%d %s", r.status, r.body)
		}
	})
	t.Run("caffeine on con minutos", func(t *testing.T) {
		f.reset()
		r := f.post(t, "/api/v1/caffeine/on", map[string]any{"minutes": 30}, token)
		if r.status != 200 || jsonOf(t, r.body)["result"] != "ok" {
			t.Fatalf("%d %s", r.status, r.body)
		}
		if c := f.calls(); len(c) != 1 || c[0] != "caffeine(true,30)" {
			t.Fatal(c)
		}
		want := `{"action": "on", "result": "ok", "active": true, "backend": "systemd", "until": null, "remaining_s": null}`
		if string(r.body) != want {
			t.Fatalf("cuerpo %s", r.body)
		}
	})
	t.Run("caffeine off sin cuerpo", func(t *testing.T) {
		f.reset()
		if r := f.post(t, "/api/v1/caffeine/off", map[string]any{}, token); r.status != 200 {
			t.Fatal(r.status)
		}
		if c := f.calls(); len(c) != 1 || c[0] != "caffeine(false,None)" {
			t.Fatal(c)
		}
	})
	t.Run("caffeine valida minutos", func(t *testing.T) {
		f.reset()
		for _, malo := range []any{"30", 1.5, true} {
			if r := f.post(t, "/api/v1/caffeine/on", map[string]any{"minutes": malo}, token); r.status != 400 {
				t.Fatalf("minutes=%v → %d", malo, r.status)
			}
		}
		if r := f.post(t, "/api/v1/caffeine/encender", map[string]any{}, token); r.status != 400 {
			t.Fatal(r.status)
		}
		if len(f.calls()) != 0 {
			t.Fatal(f.calls())
		}
	})
	t.Run("apps indica ícono", func(t *testing.T) {
		r := f.get(t, "/api/v1/apps", token)
		var body struct {
			Apps []struct {
				Name string
				Icon bool
			}
		}
		_ = json.Unmarshal(r.body, &body)
		if r.status != 200 || len(body.Apps) != 2 || !body.Apps[0].Icon || body.Apps[1].Icon ||
			body.Apps[0].Name != "steam" {
			t.Fatalf("%s", r.body)
		}
	})
	t.Run("carátula de un juego", func(t *testing.T) {
		f.cover = filepath.Join(t.TempDir(), "library_600x900.jpg")
		if err := os.WriteFile(f.cover, []byte("jpg falso"), 0o644); err != nil {
			t.Fatal(err)
		}
		r := f.get(t, "/api/v1/games/620/cover", token)
		if r.status != 200 || r.ctype != "image/jpeg" || string(r.body) != "jpg falso" {
			t.Fatalf("%d %s %s", r.status, r.ctype, r.body)
		}
		if f.get(t, "/api/v1/games/999/cover", token).status != 404 ||
			f.get(t, "/api/v1/games/620/cover", "").status != 401 {
			t.Fatal("404/401 esperados")
		}
	})
	t.Run("ícono png", func(t *testing.T) {
		r := f.get(t, "/api/v1/apps/steam/icon", token)
		if r.status != 200 || r.ctype != "image/png" || !bytes.Equal(r.body, png) {
			t.Fatalf("%d %s", r.status, r.ctype)
		}
		if f.get(t, "/api/v1/apps/sinicono/icon", token).status != 404 ||
			f.get(t, "/api/v1/apps/steam/icon", "").status != 401 {
			t.Fatal("404/401 esperados")
		}
	})
}

// ─── Extras ──────────────────────────────────────────────────────────────────

func TestConfirmY413Y422(t *testing.T) {
	f := newFake(t)
	if r := f.post(t, "/api/v1/docker/x/start", map[string]any{}, token); r.status != 428 {
		t.Fatalf("sin X-Confirm debería ser 428, fue %d", r.status)
	}
	r := f.do(t, "POST", "/api/v1/docker/x/bogus", []byte("{}"), map[string]string{"X-Confirm": "true"}, token)
	if r.status != 422 || string(r.body) != `{"name": "x", "action": "bogus", "result": "acción inválida: bogus"}` {
		t.Fatalf("%d %s", r.status, r.body)
	}
	big := bytes.Repeat([]byte("x"), MaxJSONBodyBytes+1)
	if r := f.post(t, "/api/v1/no-existe", big, token); r.status != 413 {
		t.Fatalf("413 esperado, fue %d", r.status)
	}
	if r := f.post(t, "/api/v1/caffeine/on", []byte(`[1, 2]`), token); r.status != 500 ||
		string(r.body) != `{"error": "'list' object has no attribute 'get'"}` {
		t.Fatalf("%d %s", r.status, r.body)
	}
	if r := f.do(t, "PUT", "/api/v1/health", nil, nil, ""); r.status != 501 {
		t.Fatal(r.status)
	}
}

func TestSSEFormatoYReplay(t *testing.T) {
	f := newFake(t)
	rid := f.sudo.NewRequest("[sudo] contraseña:", "pacman -Syu")
	req, _ := http.NewRequest("GET", f.base+"/api/v1/events", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	if r.Header.Get("Content-Type") != "text/event-stream; charset=utf-8" ||
		len(r.TransferEncoding) == 0 || r.TransferEncoding[0] != "chunked" || r.ProtoMinor != 1 {
		t.Fatalf("cabeceras %v %v", r.Header, r.TransferEncoding)
	}
	rd := bufio.NewReader(r.Body)
	readEvent := func() (string, string) {
		var ev, data string
		for {
			line, err := rd.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			line = strings.TrimRight(line, "\n")
			switch {
			case strings.HasPrefix(line, "event: "):
				ev = line[7:]
			case strings.HasPrefix(line, "data: "):
				data = line[6:]
			case line == "":
				return ev, data
			}
		}
	}
	if ev, data := readEvent(); ev != "hello" || !strings.Contains(data, `"version": "0.4.0"`) {
		t.Fatal(ev, data)
	}
	ev, data := readEvent()
	want := `{"type": "sudo_request", "rid": "` + rid + `", "prompt": "[sudo] contraseña:", "command": "pacman -Syu", "hostname": "` + hostname() + `", "timeout_s": 2}`
	if ev != "sudo_request" || data != want {
		t.Fatalf("replay:\n%s\n%s", data, want)
	}
	for f.broker.SubscriberCount() == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	f.broker.Publish("metric_tick", pyjson.New("cpu_pct", 1.0, "live", true))
	ev, data = readEvent()
	if ev != "metric_tick" || !strings.HasPrefix(data, `{"type": "metric_tick", "ts": `) ||
		!strings.HasSuffix(data, `, "cpu_pct": 1.0, "live": true}`) {
		t.Fatal(ev, data)
	}
}

func TestSSEFrameSplitlines(t *testing.T) {
	got := string(sseFrame("x", pyjson.New("a", "u v")))
	if got != "event: x\ndata: {\"a\": \"u\ndata: v\"}\n\n" {
		t.Fatalf("%q", got)
	}
}

func TestMouseStream(t *testing.T) {
	f := newFake(t)
	pr, pw := io.Pipe()
	req, _ := http.NewRequest("POST", f.base+"/api/v1/input/mouse/stream", pr)
	req.Header.Set("Authorization", "Bearer "+token)
	done := make(chan resp, 1)
	go func() {
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			done <- resp{}
			return
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		done <- resp{status: r.StatusCode, body: b}
	}()
	_, _ = io.WriteString(pw, "3,-2\n0,0\nbasura\n")
	time.Sleep(50 * time.Millisecond)
	_, _ = io.WriteString(pw, "1,1\n")
	pw.Close()
	r := <-done
	if r.status != 200 || string(r.body) != `{"result": "ok", "moves": 2}` {
		t.Fatalf("%d %s", r.status, r.body)
	}
	if len(f.moves) != 2 || f.moves[0] != [2]int{3, -2} || f.moves[1] != [2]int{1, 1} {
		t.Fatal(f.moves)
	}
}

func TestArchivosYPathTraversal(t *testing.T) {
	f := newFake(t)
	_ = os.Mkdir(filepath.Join(f.sharedDir, "sub"), 0o755)
	_ = os.WriteFile(filepath.Join(f.sharedDir, "sub", "ñandú.txt"), []byte("hola"), 0o644)
	_ = os.WriteFile(filepath.Join(f.sharedDir, ".oculto"), []byte("x"), 0o644)
	_ = os.Symlink("/etc/passwd", filepath.Join(f.sharedDir, "sub", "fuga.txt"))

	r := f.get(t, "/api/v1/files", token)
	idx := jsonOf(t, r.body)
	if idx["max_upload_mb"] != 1.0 || len(idx["dirs"].([]any)) != 1 {
		t.Fatalf("%s", r.body)
	}
	r = f.get(t, "/api/v1/files?dir=0&rel=sub", token)
	if !strings.Contains(string(r.body), `"name": "ñandú.txt", "size": 4`) {
		t.Fatalf("%s", r.body)
	}
	if r := f.get(t, "/api/v1/files?dir=0&rel=../../etc", token); string(r.body) != `{"error": "dir inválido"}` {
		t.Fatalf("%s", r.body)
	}
	r = f.get(t, "/api/v1/files/download?dir=0&rel=sub&name="+url.QueryEscape("ñandú.txt"), token)
	if r.status != 200 || string(r.body) != "hola" ||
		r.header.Get("Content-Disposition") != "attachment; filename*=UTF-8''%C3%B1and%C3%BA.txt" ||
		r.ctype != "text/plain" {
		t.Fatalf("%d %v %s", r.status, r.header, r.body)
	}
	if r := f.get(t, "/api/v1/files/download?dir=0&rel=sub&name=fuga.txt", token); r.status != 403 {
		t.Fatalf("symlink afuera debería ser 403, fue %d", r.status)
	}
	if r := f.get(t, "/api/v1/files/download?dir=0&name=.oculto", token); r.status != 400 {
		t.Fatal(r.status)
	}

	// Subida: nombre repetido → "(1)", y X-Filename inválido.
	up := func(name string, body string) resp {
		return f.do(t, "POST", "/api/v1/files/upload", []byte(body),
			map[string]string{"X-Filename": url.PathEscape(name), "X-Rel": "sub"}, token)
	}
	if r := up("ñandú.txt", "nuevo"); r.status != 200 || !strings.Contains(string(r.body), `"saved_as": "ñandú (1).txt"`) {
		t.Fatalf("%d %s", r.status, r.body)
	}
	if r := up("../x", "a"); r.status != 422 || !strings.Contains(string(r.body), "X-Filename inválido") {
		t.Fatalf("%d %s", r.status, r.body)
	}
	r = f.post(t, "/api/v1/files/mkdir", map[string]any{"dir": 0, "rel": "sub", "name": "carpeta"}, token)
	if r.status != 200 || !core.IsDir(filepath.Join(f.sharedDir, "sub", "carpeta")) {
		t.Fatalf("%d %s", r.status, r.body)
	}
	r = f.post(t, "/api/v1/files/rename", map[string]any{"dir": "0", "rel": "sub", "name": "carpeta", "new_name": "otra"}, token)
	if r.status != 200 {
		t.Fatalf("%d %s", r.status, r.body)
	}
	r = f.do(t, "POST", "/api/v1/files/delete", []byte(`{"dir": 0, "rel": "", "name": "sub"}`),
		map[string]string{"X-Confirm": "true"}, token)
	if r.status != 422 || !strings.Contains(string(r.body), "Directory not empty") {
		t.Fatalf("%d %s", r.status, r.body)
	}
}

func TestTemas(t *testing.T) {
	f := newFake(t)
	colors := `"background": "#080d09", "surface": "#E6112017", "surfaceHigh": "#E61B3324", "onSurface": "#DFF7D6",
	  "onSurfaceMuted": "#7BA886", "yellow": "#FFD23F", "magenta": "#FF5470", "cyan": "#33B5E5",
	  "green": "#7CF03D", "red": "#EE1C25", "orange": "#FF8A2B"`
	_ = os.Mkdir(filepath.Join(f.themesDir, "Retro"), 0o755)
	_ = os.WriteFile(filepath.Join(f.themesDir, "Retro", "verde.json"), []byte(`{"name": " Verde ", "font": "mono",
	  "corner": "99", "chrome": "// ", "backgroundImage": "fondo.png", "colors": {`+colors+`}}`), 0o644)
	_ = os.WriteFile(filepath.Join(f.themesDir, "Retro", "fondo.png"), png, 0o644)
	_ = os.WriteFile(filepath.Join(f.themesDir, "roto.json"), []byte(`{"colors": {"background": "#000"}}`), 0o644)
	r := f.get(t, "/api/v1/themes", token)
	want := `{"id": "Retro/verde", "name": "Verde", "category": "Retro", "dark": true, "font": "mono", ` +
		`"iconStyle": "outlined", "corner": 48, "border": 1, "backgroundImage": "fondo.png", ` +
		`"backgroundImages": ["fondo.png"], "backgroundEffect": "", "chrome": "// ", "colors": {"background": "#080D09"`
	if !strings.Contains(string(r.body), want) || strings.Contains(string(r.body), "roto") {
		t.Fatalf("%s", r.body)
	}
	if r := f.get(t, "/api/v1/themes/image?name=fondo.png", token); r.status != 200 || r.ctype != "image/png" {
		t.Fatalf("%d %s", r.status, r.ctype)
	}
	if r := f.get(t, "/api/v1/themes/image?name=roto.json", token); r.status != 415 {
		t.Fatal(r.status)
	}
}

func TestSafeFilename(t *testing.T) {
	for name, ok := range map[string]bool{
		"foto (1).jpg": true, "¿qué?.txt": true, "a\n": true, ".x": false, "a/b": false,
		"..": false, "a*b": false, strings.Repeat("a", 256): false, "": false,
	} {
		if (safeFilename(name) != "") != ok {
			t.Errorf("safeFilename(%q)", name)
		}
	}
}

// ─── askpass ↔ broker (protocolo completo) ───────────────────────────────────

func TestProtocoloAskpassBroker(t *testing.T) {
	f := newFake(t)
	// El POST /sudo/request exige además la autenticación general (en el
	// PC la da la identidad Tailscale de la propia IP). Acá la aporta un
	// proxy que agrega el Bearer, igual que hace el entorno real.
	target, _ := url.Parse(f.base)
	proxy := httputil.NewSingleHostReverseProxy(target)
	orig := proxy.Director
	proxy.Director = func(r *http.Request) { orig(r); r.Header.Set("Authorization", "Bearer "+token) }
	ps := httptest.NewServer(proxy)
	defer ps.Close()

	for _, tc := range []struct {
		decision any
		want     string
	}{{true, "approved"}, {false, "denied"}, {nil, "expired"}} {
		sub := f.broker.Subscribe()
		rid, err := askpass.PostRequest(ps.URL, "[sudo] clave:", "ls /root", internalToken)
		if err != nil {
			t.Fatal(err)
		}
		select {
		case ev := <-sub:
			if v, _ := ev.Get("rid"); v != rid {
				t.Fatal("evento sin el rid")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("no llegó el sudo_request por SSE")
		}
		f.broker.Unsubscribe(sub)
		if tc.decision != nil {
			go func(d any) {
				time.Sleep(100 * time.Millisecond)
				f.post(t, "/api/v1/sudo/"+rid+"/decision", map[string]any{"approved": d}, token)
			}(tc.decision)
		}
		status, err := askpass.WaitDecision(ps.URL, rid, 1, internalToken)
		if err != nil || status != tc.want {
			t.Fatalf("esperaba %s, vino %s (%v)", tc.want, status, err)
		}
	}
	// Sin token interno: 401 y el askpass lo trata como error.
	if _, err := askpass.PostRequest(ps.URL, "p", "c", "malo"); err == nil {
		t.Fatal("token interno malo debería fallar")
	}
	if r := f.get(t, "/api/v1/sudo/nada/wait", ""); r.status != 401 {
		t.Fatal(r.status)
	}
}

func TestTailscaleIP(t *testing.T) {
	for ip, want := range map[string]bool{"100.64.0.1": true, "100.127.255.255": true, "100.128.0.1": false,
		"127.0.0.1": false, "fd7a:115c:a1e0::1": true, "fd7a:115c:a1e1::1": false, "nada": false} {
		if IsTailscaleIP(ip) != want {
			t.Errorf("IsTailscaleIP(%s)", ip)
		}
	}
	ts := NewTailscaleAuth([]string{"Usuario@GitHub"}, 60)
	n := 0
	ts.Whois = func(string) (string, bool) { n++; return "usuario@github", true }
	if ok, _ := ts.IsAllowed("100.64.0.9"); !ok {
		t.Fatal("debería permitir")
	}
	ts.IsAllowed("100.64.0.9")
	if n != 1 {
		t.Fatal("debería cachear el whois")
	}
	if ok, _ := ts.IsAllowed("127.0.0.1"); ok {
		t.Fatal("127.0.0.1 no es Tailscale")
	}
}

var _ = net.JoinHostPort
