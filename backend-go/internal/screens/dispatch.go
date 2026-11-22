package screens

import (
	"sort"
	"strings"
	"time"

	"apppanda/internal/media"
	"apppanda/internal/py"
	"apppanda/internal/pyjson"
)

// ─── Pantallas (dispatch niri / KDE / COSMIC / Hyprland) ─────────────────────
// Punto único para listar/prender/apagar monitores: elige backend según el
// compositor activo en este momento, así la misma app funciona en cualquiera
// sin reconfigurar nada.

const noCompositor = "no se detectó niri, KDE Plasma, COSMIC ni Hyprland corriendo"

// ScreenOutputs lista las salidas del compositor activo (error nil o string).
func ScreenOutputs() ([]*pyjson.Obj, any) {
	switch ActiveCompositor() {
	case "kde":
		return kdeOutputs()
	case "niri":
		return niriOutputs()
	case "cosmic":
		return cosmicOutputs()
	case "hyprland":
		return hyprOutputs()
	}
	return []*pyjson.Obj{}, noCompositor
}

// ScreenSetOutput prende o apaga una salida.
func ScreenSetOutput(name string, on bool) string {
	switch ActiveCompositor() {
	case "kde":
		return kdeSetOutput(name, on)
	case "niri":
		return niriSetOutput(name, on)
	case "cosmic":
		return cosmicSetOutput(name, on)
	case "hyprland":
		return hyprSetOutput(name, on)
	}
	return noCompositor
}

// ScreenDPMS prende o apaga la imagen de todos los monitores.
func ScreenDPMS(on bool) string {
	switch ActiveCompositor() {
	case "kde":
		return kdeDPMS(on)
	case "niri":
		return niriDPMS(on)
	case "cosmic":
		return cosmicDPMS(on)
	case "hyprland":
		return hyprDPMS(on)
	}
	return noCompositor
}

// niriCmdMap: comandos expuestos a la app → `niri msg action <args...>`. La
// whitelist es estricta.
var niriCmdMap = map[string][]string{
	"fullscreen-window":    {"action", "fullscreen-window"},
	"close-window":         {"action", "close-window"},
	"focus-column-right":   {"action", "focus-column-right"},
	"focus-column-left":    {"action", "focus-column-left"},
	"focus-workspace-down": {"action", "focus-workspace-down"},
	"focus-workspace-up":   {"action", "focus-workspace-up"},
	"maximize-column":      {"action", "maximize-column"},
	"toggle-overview":      {"action", "toggle-overview"},
	"media-workspace":      {"action", "spawn", "--", "media-workspace"},
	// "Fijar" un monitor: solo enfocarlo. Con warp-mouse-to-focus en niri el
	// cursor se mueve a ese monitor y las apps nuevas abren ahí.
	"focus-monitor": {},
}

func niriCmd(cmd, output string) string {
	args, ok := niriCmdMap[cmd]
	if !ok {
		return "comando desconocido: " + cmd
	}
	// Las acciones de niri operan sobre el monitor enfocado: con varias
	// pantallas hay que mover el foco primero.
	if output != "" {
		outs, _ := niriOutputs()
		if findOutput(outs, output) == nil {
			return "monitor desconocido: " + output
		}
		rc, _, stderr := niriRun([]string{"action", "focus-monitor", output}, 5*time.Second)
		if rc != 0 {
			if stderr == "" {
				stderr = "focus-monitor exit " + py.Str(rc)
			}
			return py.Trunc(stderr, 300)
		}
	}
	if len(args) == 0 {
		// Comando "solo foco": el trabajo era enfocar el monitor de arriba.
		if output != "" {
			return "ok"
		}
		return "falta output para focus-monitor"
	}
	rc, stdout, stderr := niriRun(args, 5*time.Second)
	if rc == 0 {
		return "ok"
	}
	return py.Trunc(orExit(stderr, stdout, rc), 300)
}

// WMCmd ejecuta un comando de ventana/foco/workspace con los mismos ids en
// todos los escritorios ("" en output = sin monitor).
func WMCmd(cmd, output string) string {
	switch ActiveCompositor() {
	case "niri":
		return niriCmd(cmd, output)
	case "cosmic":
		return cosmicCmd(cmd, output)
	case "kde":
		return kdeCmd(cmd, output)
	case "hyprland":
		return hyprCmd(cmd, output)
	}
	return noCompositor
}

func keysOf[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// WMCmds devuelve (ordenados) los ids que soporta el compositor activo, para
// que la app muestre solo los botones que van a funcionar.
func WMCmds() []string {
	var keys []string
	switch ActiveCompositor() {
	case "niri":
		keys = keysOf(niriCmdMap)
	case "cosmic":
		keys = append(keysOf(cosmicCmdKeys), "toggle-overview", "focus-monitor")
	case "kde":
		keys = append(keysOf(kdeCmdShortcuts), "focus-monitor")
	case "hyprland":
		keys = hyprCmdKeys()
	default:
		return []string{}
	}
	sort.Strings(keys)
	return keys
}

// AudioSetSink fija el sink por defecto y mueve ahí los streams activos.
func AudioSetSink(sink string) string {
	rc, _, stderr := media.PactlRun([]string{"set-default-sink", sink}, 5*time.Second)
	if rc != 0 {
		return py.Trunc(orExit(stderr, "", rc), 300)
	}
	rc, stdout, _ := media.PactlRun([]string{"list", "short", "sink-inputs"}, 5*time.Second)
	if rc == 0 {
		for _, line := range py.Splitlines(stdout) {
			id, _, _ := py.Partition(line, "\t")
			id = py.Strip(id)
			if py.IsDigit(id) {
				media.PactlRun([]string{"move-sink-input", id, sink}, 5*time.Second)
			}
		}
	}
	return "ok"
}

// MprisAction: play-pause | next | previous | vol-up | vol-down | seek:±N.
func MprisAction(action, player string) string {
	base := []string{"-p", player}
	var args []string
	switch {
	case action == "vol-up":
		args = append(base, "volume", "0.05+")
	case action == "vol-down":
		args = append(base, "volume", "0.05-")
	case action == "play-pause" || action == "next" || action == "previous":
		args = append(base, action)
	case strings.HasPrefix(action, "seek:"):
		// seek:+15 avanza 15 s, seek:-15 retrocede; playerctl espera el signo
		// como sufijo ("15+" / "15-").
		spec := action[len("seek:"):]
		switch {
		case strings.HasPrefix(spec, "+"):
			args = append(base, "position", spec[1:]+"+")
		case strings.HasPrefix(spec, "-"):
			args = append(base, "position", spec[1:]+"-")
		default:
			return "seek inválido: " + action
		}
	default:
		return "acción desconocida: " + action
	}
	rc, _, stderr := media.PlayerctlRun(args, 5*time.Second)
	if rc == 0 {
		return "ok"
	}
	return py.Trunc(orExit(stderr, "", rc), 200)
}
