package screens

import (
	"path/filepath"
	"time"

	"apppanda/internal/config"
	"apppanda/internal/core"
	"apppanda/internal/py"
	"apppanda/internal/pyjson"
)

func consolaScript() string {
	return filepath.Join(core.Home(), ".local/bin/modo-consola")
}

func consolaActiva() bool {
	env := core.BaseEnv("XDG_RUNTIME_DIR", core.RuntimeDir(), "LC_ALL", "C")
	r := core.Exec([]string{"systemctl", "--user", "is-active", "--quiet", "gamescope-session.service"}, 5*time.Second, core.Opts{Env: env})
	return !r.Timeout && !r.NotFound && r.Err == nil && r.RC == 0
}

func ConsolaEstado() *pyjson.Obj {
	return pyjson.New("available", core.Exists(consolaScript()), "active", consolaActiva())
}

func consolaSalidaValida(output string) bool {
	rc, stdout, _ := hyprRun([]string{"-j", "monitors", "all"}, 5*time.Second)
	if rc != 0 {
		return false
	}
	data, jerr := decodeJSON(stdout)
	if jerr != "" {
		return false
	}
	for _, m := range parseHyprOutputs(data) {
		if v, _ := m.Get("name"); v == output {
			return true
		}
	}
	return false
}

func ConsolaActivar(cfg *config.Map, output string) string {
	if !core.Exists(consolaScript()) {
		return "el modo consola no está instalado en este PC"
	}
	if output == "salir" {
		if !consolaActiva() {
			return "el PC no está en modo consola"
		}
		return consolaEjecutar("--salir")
	}
	if !consolaSalidaValida(output) {
		return "pantalla no disponible (¿ya está en modo consola?)"
	}
	if SteamRunning(cfg) != nil {
		return "cierra el juego antes de entrar al modo consola"
	}
	return consolaEjecutar("--salida", output)
}

func consolaEjecutar(args ...string) string {
	env := core.BaseEnv("XDG_RUNTIME_DIR", core.RuntimeDir(), "LC_ALL", "C")
	r := core.Exec(append([]string{consolaScript()}, args...), 10*time.Second, core.Opts{Env: env})
	switch {
	case r.Timeout:
		return "timeout al cambiar de modo"
	case r.NotFound, r.Err != nil:
		return "no se pudo ejecutar modo-consola"
	}
	if r.RC == 0 {
		return "ok"
	}
	if msg := py.Strip(r.Stderr); msg != "" {
		return msg
	}
	return "no se pudo cambiar de modo"
}
