package system

import (
	"testing"

	"apppanda/internal/config"
	"apppanda/internal/pyjson"
)

// Solo validaciones que responden antes de ejecutar nada.
func TestValidacionesSinEfectos(t *testing.T) {
	cfg, _ := config.Parse("[services]\nmanageable = [\"monochrome\"]\n[apps.x]\nlabel = \"X\"\n")
	config.ApplyDefaults(cfg)
	cases := map[string]string{
		ExecuteKill("12a"):                    "pid inválido: 12a",
		ExecuteSvc("sshd", "restart", cfg):    "unit 'sshd' no está en services.manageable",
		ExecuteSvc("monochrome", "nuke", cfg): "acción desconocida: nuke",
		ExecuteApp("nada", cfg):               "app 'nada' no configurada",
		ExecuteApp("x", cfg):                  "app 'x' sin cmd válido",
		DockerAction(cfg, "a b", "start"):     "nombre de contenedor inválido",
		DockerAction(cfg, "web", "rm"):        "acción inválida: rm",
		ExecutePower("bailar"):                "acción desconocida: bailar",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("%q, quiero %q", got, want)
		}
	}
	if got := pyjson.MarshalString(DockerLogs(cfg, "../x", 5)); got != `{"error": "nombre de contenedor inválido", "lines": []}` {
		t.Fatal(got)
	}
	if got := pyjson.MarshalString(TerminalRun(cfg, "ls")); got != `{"error": "terminal deshabilitada ([terminal].enabled=true)", "exit": -1}` {
		t.Fatal(got)
	}
	if out, err := VPSStatus(cfg, "nada"); out != "" || err != "VPS 'nada' no configurado" {
		t.Fatal(out, err)
	}
}
