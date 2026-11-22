package askpass

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"apppanda/internal/config"
)

func TestCommandFromArgv(t *testing.T) {
	cases := map[string]string{
		"sudo -A pacman -Syu":                 "pacman -Syu",
		"sudo -u root -A -- ls -la /root":     "ls -la /root",
		"/usr/bin/sudo --user=x -k systemctl": "systemctl",
		"sudo -p prompt -E":                   "",
		"sudo":                                "",
	}
	for in, want := range cases {
		if got := CommandFromArgv(strings.Fields(in)); got != want {
			t.Errorf("%q → %q, quiero %q", in, got, want)
		}
	}
}

func TestBackendBase(t *testing.T) {
	cfg, _ := config.Parse("[http]\nhost = \"0.0.0.0\"\nport = 9000\n")
	if BackendBase(cfg) != "http://127.0.0.1:9000" {
		t.Fatal(BackendBase(cfg))
	}
	if BackendBase(config.NewMap()) != "http://127.0.0.1:8890" {
		t.Fatal(BackendBase(config.NewMap()))
	}
}

func TestASCIIJSONComoJSONDumps(t *testing.T) {
	// json.dumps({"prompt": "contraseña 𝄞"}) de Python.
	got := string(asciiJSON([]byte(`{"prompt": "contraseña 𝄞"}`)))
	if want := "{\"prompt\": \"contrase\\u00f1a \\ud834\\udd1e\"}"; got != want {
		t.Fatal(got)
	}
}

// broker falso que habla el mismo protocolo que el backend.
func fakeBroker(t *testing.T, status string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Internal-Token") != "tok" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == "POST" && r.URL.Path == "/api/v1/sudo/request":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["prompt"] != "clave:" || body["command"] != "ls /root" {
				t.Errorf("cuerpo %v", body)
			}
			fmt.Fprint(w, `{"rid": "abc123", "status": "pending"}`)
		case r.Method == "GET" && r.URL.Path == "/api/v1/sudo/abc123/wait":
			if r.URL.Query().Get("timeout") != "7" {
				t.Errorf("timeout %q", r.URL.RawQuery)
			}
			fmt.Fprintf(w, `{"rid": "abc123", "status": %q, "decided_at": 1.5}`, status)
		default:
			w.WriteHeader(404)
		}
	}))
}

func runWith(t *testing.T, status string) (int, string, string) {
	srv := fakeBroker(t, status)
	defer srv.Close()
	dir := t.TempDir()
	pw := filepath.Join(dir, "pw")
	_ = os.WriteFile(pw, []byte("secreta\n\n"), 0o600)
	port := strings.TrimPrefix(srv.URL, "http://127.0.0.1:")
	cfgPath := filepath.Join(dir, "config.toml")
	_ = os.WriteFile(cfgPath, []byte(fmt.Sprintf(`[http]
host = "127.0.0.1"
port = %s
[sudo_app]
enabled = true
internal_token = "tok"
password_file = %q
fallback_askpass = ""
approval_timeout_s = 7
`, port, pw)), 0o600)
	t.Setenv("APPPANDA_CONFIG", cfgPath)
	t.Setenv("SUDO_COMMAND", "ls /root")
	var out, errb bytes.Buffer
	code := -1
	x := &Exiter{
		Exit:   func(c int) { code = c },
		Exec:   func(string, []string, []string) error { return fmt.Errorf("no exec en tests") },
		Stdout: &out, Stderr: &errb,
	}
	run([]string{"sudo-app-askpass", "clave:"}, x)
	return code, out.String(), errb.String()
}

func TestFlujoCompleto(t *testing.T) {
	if code, out, _ := runWith(t, "approved"); code != 0 || out != "secreta\n" {
		t.Fatalf("approved: %d %q", code, out)
	}
	if code, out, errs := runWith(t, "denied"); code != 1 || out != "" || !strings.Contains(errs, "denegado") {
		t.Fatalf("denied: %d %q %q", code, out, errs)
	}
	if code, _, errs := runWith(t, "expired"); code != 1 || !strings.Contains(errs, "fallback '' not usable") {
		t.Fatalf("expired: %d %q", code, errs)
	}
}
