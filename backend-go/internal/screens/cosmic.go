package screens

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"apppanda/internal/core"
	"apppanda/internal/input"
	"apppanda/internal/py"
	"apppanda/internal/pyjson"
)

// ─── COSMIC (cosmic-randr + wlopm) ───────────────────────────────────────────
// cosmic-comp no tiene IPC propio como niri ni D-Bus como KWin: se maneja con
// los clientes Wayland que trae el escritorio.
//   - listar / prender / apagar outputs -> cosmic-randr
//   - DPMS real (power off del panel)   -> wlopm (zwlr_output_power_manager_v1)
// cosmic-randr NO expone dpms: `disable` saca el output del layout (las
// ventanas se reacomodan), mientras que wlopm apaga la alimentación dejando la
// distribución intacta.

// waylandSessionEnv: cosmic-randr, wlopm y wtype son clientes Wayland y
// necesitan WAYLAND_DISPLAY y XDG_RUNTIME_DIR, que el servicio systemd no
// hereda. Se toma el socket más reciente, que es el de la sesión viva.
func waylandSessionEnv() core.Env {
	runtimeDir := core.RuntimeDir()
	env := core.BaseEnv("LC_ALL", "C", "XDG_RUNTIME_DIR", runtimeDir)
	if displays := core.WaylandDisplays(); len(displays) > 0 {
		env = env.Set("WAYLAND_DISPLAY", filepath.Base(displays[0]))
	}
	return env
}

func waylandClientRun(binary string, args []string, timeout time.Duration) (int, string, string) {
	return runTriple(append([]string{binary}, args...), timeout, waylandSessionEnv(),
		"timeout consultando "+binary, binary+" no encontrado")
}

func cosmicRun(args []string) (int, string, string) {
	return waylandClientRun("cosmic-randr", args, 5*time.Second)
}

func wlopmRun(args []string) (int, string, string) {
	return waylandClientRun("wlopm", args, 5*time.Second)
}

// `cosmic-randr list` sin --kdl viene con colores ANSI incrustados; el KDL
// sale limpio y estable.
var (
	cosmicOutputRe = regexp.MustCompile(`^output\s+"([^"]+)"\s+enabled=#(true|false)`)
	cosmicDescRe   = regexp.MustCompile(`make="([^"]*)"\s+model="([^"]*)"`)
	cosmicPosRe    = regexp.MustCompile(`^position\s+(-?\d+)\s+(-?\d+)$`)
	// Ojo: `adaptive_sync_support` NO matchea porque el patrón exige espacio.
	cosmicAsyncRe = regexp.MustCompile(`^adaptive_sync\s+(\S+)$`)
	cosmicModeRe  = regexp.MustCompile(`^mode\s+(\d+)\s+(\d+)\s+(\d+)\b`)
)

func cosmicOutputs() ([]*pyjson.Obj, any) {
	rc, stdout, stderr := cosmicRun([]string{"list", "--kdl"})
	if rc != 0 {
		return []*pyjson.Obj{}, py.Trunc(orExit(stderr, stdout, rc), 300)
	}
	return parseCosmicKDL(stdout), nil
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// parseCosmicKDL extrae nombre, etiqueta, estado, modo actual y posición de
// cada salida. En COSMIC la geometría hace falta para reponer el modo al
// reencender (cosmic-comp no lo persiste) y para llevar el cursor al centro
// de cada monitor.
func parseCosmicKDL(stdout string) []*pyjson.Obj {
	out := []*pyjson.Obj{}
	var cur *pyjson.Obj
	for _, raw := range py.Splitlines(stdout) {
		line := py.Strip(raw)
		if m := cosmicOutputRe.FindStringSubmatch(line); m != nil {
			if cur != nil {
				out = append(out, cur)
			}
			cur = pyjson.New("name", m[1], "label", nil, "on", m[2] == "true")
			continue
		}
		if cur == nil {
			continue
		}
		if label, _ := cur.Get("label"); label == nil {
			if d := cosmicDescRe.FindStringSubmatch(line); d != nil {
				l := joinNonEmpty(py.Strip(d[1]), py.Strip(d[2]))
				if l == "" {
					cur.Set("label", nil)
				} else {
					cur.Set("label", l)
				}
				continue
			}
		}
		if pos := cosmicPosRe.FindStringSubmatch(line); pos != nil {
			cur.Set("x", atoi(pos[1]))
			cur.Set("y", atoi(pos[2]))
			continue
		}
		if vrr := cosmicAsyncRe.FindStringSubmatch(line); vrr != nil {
			cur.Set("adaptive_sync", strings.Trim(vrr[1], `"#`))
			continue
		}
		if strings.Contains(line, "current=#true") {
			if mode := cosmicModeRe.FindStringSubmatch(line); mode != nil {
				cur.Set("width", atoi(mode[1]))
				cur.Set("height", atoi(mode[2]))
				cur.Set("refresh_mhz", atoi(mode[3]))
			}
		}
	}
	if cur != nil {
		out = append(out, cur)
	}
	for _, o := range out {
		if label, _ := o.Get("label"); !py.Truthy(label) {
			name, _ := o.Get("name")
			o.Set("label", name)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strOr(out[i], "name") < strOr(out[j], "name") })
	return out
}

// cosmic-comp NO persiste la configuración de salidas: modo, refresco, VRR y
// posición viven solo en su memoria. Por eso un `disable` + `enable` devolvía
// la pantalla en su modo preferido. Acá se recuerda lo último visto para
// reponerlo.
var (
	cosmicMu       sync.Mutex
	cosmicSaved    = map[string]*pyjson.Obj{}
	cosmicGeomKeys = []string{"width", "height", "refresh_mhz", "x", "y", "adaptive_sync"}
)

// cosmicRestoreGeometry reaplica modo/refresco/VRR/posición recordados al
// reencender. Best effort: si falla, la pantalla queda encendida igual.
func cosmicRestoreGeometry(name string) {
	cosmicMu.Lock()
	saved := cosmicSaved[name]
	delete(cosmicSaved, name)
	cosmicMu.Unlock()
	if saved == nil || !py.Truthy(saved.GetOr("width", nil)) {
		return
	}
	// cosmic-comp necesita un instante entre el enable y el modeset; sin la
	// espera el `mode` sale con UnknownOutput.
	sleep(0.8)
	args := []string{"mode", name, py.Str(saved.GetOr("width", nil)), py.Str(saved.GetOr("height", nil))}
	if r := saved.GetOr("refresh_mhz", nil); py.Truthy(r) {
		args = append(args, "--refresh", strconv.FormatFloat(numOf(r)/1000, 'f', 3, 64))
	}
	if x, ok := saved.Get("x"); ok && x != nil {
		args = append(args, "--pos-x", py.Str(x), "--pos-y", py.Str(saved.GetOr("y", 0)))
	}
	if vrr, _ := saved.Get("adaptive_sync"); py.Truthy(vrr) && vrr != "false" {
		args = append(args, "--adaptive-sync", py.Str(vrr))
	}
	rc, stdout, stderr := cosmicRun(args)
	if rc != 0 {
		detail := stderr
		if detail == "" {
			detail = stdout
		}
		if detail == "" {
			detail = strconv.Itoa(rc)
		}
		stderrf("cosmic: no pude restaurar el modo de %s: %s", name, detail)
	}
}

const unicaPantallaMsg = "es la única pantalla encendida: usa DPMS para apagarle la " +
	"imagen sin sacarla del escritorio"

func findOutput(outputs []*pyjson.Obj, name string) *pyjson.Obj {
	for _, o := range outputs {
		if v, _ := o.Get("name"); v == name {
			return o
		}
	}
	return nil
}

func isOn(o *pyjson.Obj) bool {
	v, _ := o.Get("on")
	return py.Truthy(v)
}

func onlyOnIs(outputs []*pyjson.Obj, name string) bool {
	var on []string
	for _, o := range outputs {
		if isOn(o) {
			on = append(on, strOr(o, "name"))
		}
	}
	return len(on) == 1 && on[0] == name
}

func cosmicSetOutput(name string, on bool) string {
	outputs, err := cosmicOutputs()
	if err != nil {
		return err.(string)
	}
	target := findOutput(outputs, name)
	if target == nil {
		return "monitor desconocido: " + name
	}
	if !on {
		// cosmic-comp no admite quedarse sin ninguna salida: apagar la última
		// deja el escritorio inalcanzable desde la propia PC.
		if onlyOnIs(outputs, name) {
			return unicaPantallaMsg
		}
		if py.Truthy(target.GetOr("width", nil)) {
			saved := pyjson.New()
			for _, k := range cosmicGeomKeys {
				if v, ok := target.Get(k); ok {
					saved.Set(k, v)
				}
			}
			cosmicMu.Lock()
			cosmicSaved[name] = saved
			cosmicMu.Unlock()
		}
	}
	action := "disable"
	if on {
		action = "enable"
	}
	rc, stdout, stderr := cosmicRun([]string{action, name})
	if rc != 0 {
		return py.Trunc(orExit(stderr, stdout, rc), 300)
	}
	if on {
		cosmicRestoreGeometry(name)
	}
	return "ok"
}

// cosmicDPMS recorre output por output (wlopm no acepta comodín en todas las
// builds) y solo toca los habilitados.
func cosmicDPMS(on bool) string {
	outputs, err := cosmicOutputs()
	if err != nil {
		return err.(string)
	}
	var targets []string
	for _, o := range outputs {
		if isOn(o) {
			targets = append(targets, strOr(o, "name"))
		}
	}
	if len(targets) == 0 {
		return "no hay outputs habilitados"
	}
	flag := "--off"
	if on {
		flag = "--on"
	}
	var errs []string
	for _, t := range targets {
		rc, stdout, stderr := wlopmRun([]string{flag, t})
		if rc != 0 {
			errs = append(errs, fmt.Sprintf("%s: %s", t, py.Strip(orExit(stderr, stdout, rc))))
		}
	}
	if len(errs) > 0 {
		return py.Trunc(strings.Join(errs, "; "), 300)
	}
	return "ok"
}

// ─── Comandos de ventana / foco en COSMIC ────────────────────────────────────
// No hay cliente de consola para zcosmic_toplevel_manager_v1: se sintetizan
// los atajos por defecto del escritorio con wtype. Si se reasignan en Ajustes
// de COSMIC, hay que actualizar este mapa. Los ids son los mismos que en niri.
var cosmicCmdKeys = map[string][]string{
	"fullscreen-window":  {"-M", "logo", "-k", "F11", "-m", "logo"},
	"close-window":       {"-M", "logo", "-k", "q", "-m", "logo"},
	"maximize-column":    {"-M", "logo", "-k", "m", "-m", "logo"},
	"focus-column-left":  {"-M", "logo", "-k", "Left", "-m", "logo"},
	"focus-column-right": {"-M", "logo", "-k", "Right", "-m", "logo"},
	"focus-workspace-up": {"-M", "logo", "-M", "ctrl", "-k", "Up",
		"-m", "ctrl", "-m", "logo"},
	"focus-workspace-down": {"-M", "logo", "-M", "ctrl", "-k", "Down",
		"-m", "ctrl", "-m", "logo"},
}

// La vista de workspaces de COSMIC es un binario propio (cosmic-workspaces):
// se guarda el proceso para que el segundo toque la cierre.
var cosmicOverview *bgProc

func cosmicToggleOverview() string {
	bgMu.Lock()
	defer bgMu.Unlock()
	if cosmicOverview.running() {
		cosmicOverview.terminate()
		cosmicOverview = nil
		return "ok"
	}
	p, err := startBg([]string{"cosmic-workspaces"}, waylandSessionEnv(), true)
	if err != nil {
		return "cosmic-workspaces no encontrado"
	}
	cosmicOverview = p
	return "ok"
}

// cosmicFocusOutput lleva el cursor al centro de la pantalla: en COSMIC la
// salida activa es la que tiene el puntero. Asume escala 1.
func cosmicFocusOutput(name string) string {
	outputs, err := cosmicOutputs()
	if err != nil {
		return err.(string)
	}
	target := findOutput(outputs, name)
	if target == nil {
		return "monitor desconocido: " + name
	}
	if !isOn(target) {
		return name + " está apagada"
	}
	if !py.Truthy(target.GetOr("width", nil)) {
		return "no pude leer la geometría de " + name
	}
	cx := intOf(target.GetOr("x", 0)) + floorDiv(intOf(target.GetOr("width", 0)), 2)
	cy := intOf(target.GetOr("y", 0)) + floorDiv(intOf(target.GetOr("height", 0)), 2)
	return input.MouseMoveAbsolute(cx, cy)
}

// floorDiv es // de Python.
func floorDiv(a, b int) int {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

func cosmicCmd(cmd, output string) string {
	if output != "" {
		result := cosmicFocusOutput(output)
		if result != "ok" {
			return result
		}
		if cmd == "focus-monitor" {
			return "ok"
		}
		sleep(0.15)
	} else if cmd == "focus-monitor" {
		return "falta output para focus-monitor"
	}
	if cmd == "toggle-overview" {
		return cosmicToggleOverview()
	}
	keys, ok := cosmicCmdKeys[cmd]
	if !ok {
		return "comando no disponible en COSMIC: " + cmd
	}
	rc, stdout, stderr := waylandClientRun("wtype", keys, 5*time.Second)
	if rc != 0 {
		return py.Trunc(orExit(stderr, stdout, rc), 300)
	}
	return "ok"
}
