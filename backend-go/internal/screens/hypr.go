package screens

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"apppanda/internal/core"
	"apppanda/internal/py"
	"apppanda/internal/pyjson"
)

// ─── Hyprland (hyprctl + API Lua hl.*) ───────────────────────────────────────
// Con la config en Lua, las MUTACIONES van por el intérprete Lua (los
// `hyprctl dispatch`/`keyword` clásicos fallan: "keyword can't work with
// non-legacy parsers. Use eval."). Las CONSULTAS siguen en texto
// (`hyprctl -j monitors all`). Para actuar:
//   - dispatchers (dpms, foco, ventanas, workspaces) -> hl.dispatch(hl.dsp.<...>).
//     OJO: `hl.dsp.*` solo CONSTRUYE el dispatcher; sin hl.dispatch() no pasa
//     nada y hyprctl igual responde "ok".
//   - prender/apagar un output -> hl.monitor{...}.
// El servicio systemd no tiene HYPRLAND_INSTANCE_SIGNATURE: se descubre del
// socket vivo en $XDG_RUNTIME_DIR/hypr/<sig>/.

func hyprEnv() core.Env {
	runtimeDir := core.RuntimeDir()
	env := core.BaseEnv("LC_ALL", "C", "XDG_RUNTIME_DIR", runtimeDir)
	base := filepath.Join(runtimeDir, "hypr")
	entries, err := os.ReadDir(base)
	if err != nil {
		return env
	}
	var dirs []string
	for _, e := range entries {
		d := filepath.Join(base, e.Name())
		if core.Exists(filepath.Join(d, ".socket.sock")) {
			dirs = append(dirs, d)
		}
	}
	if newest := core.NewestByMtime(dirs); len(newest) > 0 {
		env = env.Set("HYPRLAND_INSTANCE_SIGNATURE", filepath.Base(newest[0]))
	}
	return env
}

func hyprRun(args []string, timeout time.Duration) (int, string, string) {
	env := hyprEnv()
	if !env.Has("HYPRLAND_INSTANCE_SIGNATURE") {
		return -1, "", "no encontré socket de Hyprland (¿está corriendo?)"
	}
	return runTriple(append([]string{"hyprctl"}, args...), timeout, env,
		"timeout consultando hyprctl", "hyprctl no encontrado")
}

var hyprEvalPrefixRe = regexp.MustCompile(`^(error|warning|info):\s*(=\[C\]:-?\d+:\s*)?`)

// hyprEval ejecuta una línea Lua con `hyprctl eval`. En éxito hyprctl responde
// 'ok'; ante un error de Lua devuelve el mensaje del intérprete con exit 0
// igual, así que cualquier salida distinta de 'ok' se trata como fallo.
func hyprEval(lua string) (int, string, string) {
	rc, stdout, stderr := hyprRun([]string{"eval", lua}, 5*time.Second)
	if rc != 0 {
		if stderr == "" {
			stderr = stdout
		}
		return rc, stdout, stderr
	}
	out := py.Strip(stdout)
	if strings.ToLower(out) == "ok" {
		return 0, out, ""
	}
	// Los errores de dispatchers llegan como 'warning: =[C]:-1: Bad
	// workspace'; a la app le sirve solo el mensaje.
	out = hyprEvalPrefixRe.ReplaceAllString(out, "")
	msg := out
	if msg == "" {
		msg = stderr
	}
	if msg == "" {
		msg = "error de hyprctl eval"
	}
	return 1, stdout, msg
}

// luaStr arma un literal de string Lua (escapando por si acaso, aunque solo
// se usa con nombres de monitor ya validados).
func luaStr(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}

// hyprDispatch ejecuta un dispatcher de la API Lua (de la whitelist del
// backend, nunca texto del cliente).
func hyprDispatch(dsp string) string {
	rc, _, stderr := hyprEval("hl.dispatch(" + dsp + ")")
	if rc == 0 {
		return "ok"
	}
	return py.Trunc(orExit(stderr, "", rc), 300)
}

func hyprOutputs() ([]*pyjson.Obj, any) {
	rc, stdout, stderr := hyprRun([]string{"-j", "monitors", "all"}, 5*time.Second)
	if rc != 0 {
		return []*pyjson.Obj{}, py.Trunc(orExit(stderr, stdout, rc), 300)
	}
	data, jerr := decodeJSON(stdout)
	if jerr != "" {
		return []*pyjson.Obj{}, "JSON inválido: " + jerr
	}
	return parseHyprOutputs(data), nil
}

func asObjs(data any) []*pyjson.Obj {
	list, _ := data.([]any)
	out := make([]*pyjson.Obj, 0, len(list))
	for _, e := range list {
		if o, ok := e.(*pyjson.Obj); ok {
			out = append(out, o)
		}
	}
	return out
}

// parseHyprOutputs arma la lista desde `hyprctl -j monitors all`.
func parseHyprOutputs(data any) []*pyjson.Obj {
	out := []*pyjson.Obj{}
	monitors := asObjs(data)
	sort.SliceStable(monitors, func(i, j int) bool { return strOr(monitors[i], "name") < strOr(monitors[j], "name") })
	for _, info := range monitors {
		nameV, _ := info.Get("name")
		if !py.Truthy(nameV) || strings.HasPrefix(strOr(info, "model"), "Fantasma") {
			continue
		}
		name := py.Str(nameV)
		label := joinNonEmpty(py.Strip(strOr(info, "make")), py.Strip(strOr(info, "model")))
		if label == "" {
			label = name
		}
		enabled := !py.Truthy(info.GetOr("disabled", false))
		on := enabled && py.Truthy(info.GetOr("dpmsStatus", true))
		item := pyjson.New("name", nameV, "label", label, "on", on)
		// Geometría lógica (tamaño del modo / escala), para llevar el cursor
		// al centro de un monitor en escenas y foco, igual que en KDE/COSMIC.
		scale := floatOr1(info.GetOr("scale", nil))
		w := intOrZero(info.GetOr("width", nil))
		h := intOrZero(info.GetOr("height", nil))
		if enabled && w != 0 {
			item.Set("x", intOf(info.GetOr("x", 0)))
			item.Set("y", intOf(info.GetOr("y", 0)))
			item.Set("width", int(float64(w)/scale))
			item.Set("height", int(float64(h)/scale))
		}
		out = append(out, item)
	}
	return out
}

// intOrZero replica int(v or 0).
func intOrZero(v any) int {
	if !py.Truthy(v) {
		return 0
	}
	return intOf(v)
}

var hyprMu sync.Mutex

type hyprGeo struct {
	mode, position string
	scale          any
}

func hyprRulesPath() string {
	return filepath.Join(core.RuntimeDir(), "apppanda", "hyprland-geometria.json")
}

func hyprSavedRules() map[string]string {
	rules := map[string]string{}
	if data, err := os.ReadFile(hyprRulesPath()); err == nil {
		_ = json.Unmarshal(data, &rules)
	}
	return rules
}

func hyprRemember(name, lua string) {
	hyprMu.Lock()
	defer hyprMu.Unlock()
	rules := hyprSavedRules()
	rules[name] = lua
	data, err := json.Marshal(rules)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(hyprRulesPath()), 0o700)
	}
	if err == nil {
		err = os.WriteFile(hyprRulesPath(), data, 0o600)
	}
	if err != nil {
		stderrf("hypr: could not save geometry of %s: %v", name, err)
	}
}

func hyprRecall(name string) string {
	hyprMu.Lock()
	defer hyprMu.Unlock()
	if lua, ok := hyprSavedRules()[name]; ok {
		return lua
	}
	return hyprMonitorLua(name, hyprGeo{mode: "preferred", position: "auto", scale: 1})
}

func hyprEnabled(name string) bool {
	rc, stdout, _ := hyprRun([]string{"-j", "monitors", "all"}, 5*time.Second)
	if rc != 0 {
		return false
	}
	data, jerr := decodeJSON(stdout)
	if jerr != "" {
		return false
	}
	for _, m := range asObjs(data) {
		if v, _ := m.Get("name"); v == name {
			return !py.Truthy(m.GetOr("disabled", false))
		}
	}
	return false
}

func hyprWaitEnabled(name string) bool {
	for range 10 {
		if hyprEnabled(name) {
			return true
		}
		sleep(0.3)
	}
	return false
}

func hyprWake(name string) string {
	return hyprDispatch(fmt.Sprintf(`hl.dsp.dpms({ action = "on", monitor = %s })`, luaStr(name)))
}

// hyprGeometry devuelve modo/posición/escala actuales de name en la sintaxis
// de hl.monitor, o false si no se puede leer.
func hyprGeometry(name string) (hyprGeo, bool) {
	rc, stdout, _ := hyprRun([]string{"-j", "monitors", "all"}, 5*time.Second)
	if rc != 0 {
		return hyprGeo{}, false
	}
	data, jerr := decodeJSON(stdout)
	if jerr != "" {
		return hyprGeo{}, false
	}
	return hyprGeometryFrom(data, name)
}

// hyprGeometryFrom es la parte pura de hyprGeometry.
func hyprGeometryFrom(data any, name string) (hyprGeo, bool) {
	var info *pyjson.Obj
	for _, m := range asObjs(data) {
		if v, _ := m.Get("name"); v == name {
			info = m
			break
		}
	}
	if info == nil || py.Truthy(info.GetOr("disabled", nil)) || !py.Truthy(info.GetOr("width", nil)) {
		return hyprGeo{}, false
	}
	refresh := 0.0
	if r := info.GetOr("refreshRate", nil); py.Truthy(r) {
		refresh = numOf(r)
	}
	scale := info.GetOr("scale", nil)
	if !py.Truthy(scale) {
		scale = 1
	}
	return hyprGeo{
		mode: fmt.Sprintf("%dx%d@%s", intOf(info.GetOr("width", nil)), intOf(info.GetOr("height", nil)),
			strconv.FormatFloat(refresh, 'f', 5, 64)),
		position: fmt.Sprintf("%dx%d", intOf(info.GetOr("x", 0)), intOf(info.GetOr("y", 0))),
		scale:    scale,
	}, true
}

func hyprMonitorLua(name string, g hyprGeo) string {
	return fmt.Sprintf(`hl.monitor({ output = "%s", mode = "%s", position = "%s", scale = "%s", disabled = false })`,
		name, g.mode, g.position, py.Str(g.scale))
}

func hyprSetOutput(name string, on bool) string {
	outputs, err := hyprOutputs()
	if err != nil {
		return err.(string)
	}
	if findOutput(outputs, name) == nil {
		return "monitor desconocido: " + name
	}
	var lua string
	if !on {
		// Como en COSMIC: apagar la última salida deja el escritorio
		// inalcanzable desde la propia PC.
		if onlyOnIs(outputs, name) {
			return unicaPantallaMsg
		}
		if geo, ok := hyprGeometry(name); ok {
			hyprRemember(name, hyprMonitorLua(name, geo))
		}
		lua = fmt.Sprintf(`hl.monitor({ output = "%s", disabled = true })`, name)
	} else if hyprEnabled(name) {
		return hyprWake(name)
	} else {
		lua = hyprRecall(name)
	}
	rc, _, stderr := hyprEval(lua)
	if rc != 0 {
		return py.Trunc(orExit(stderr, "", rc), 300)
	}
	if on {
		if !hyprWaitEnabled(name) {
			return "Hyprland aceptó la orden pero " + name + " sigue apagada"
		}
		if geo, ok := hyprGeometry(name); ok {
			lua = hyprMonitorLua(name, geo)
		}
	}
	hyprPersistRule(name, lua)
	if on {
		return hyprWake(name)
	}
	return "ok"
}

func hyprOverridesPath() string {
	return filepath.Join(core.RuntimeDir(), "apppanda", "hyprland.lua")
}

// hyprPersistRule guarda la última regla aplicada a name en
// $XDG_RUNTIME_DIR/apppanda/hyprland.lua (una línea por output). `hyprctl
// eval` solo cambia el estado en caliente: cualquier `hyprctl reload` vuelve a
// las reglas del config. Si el config de Hyprland hace dofile de este archivo
// al final de sus reglas de monitores, lo elegido desde la app sobrevive a
// los reloads. Vive en /run: al reiniciar desaparece y manda el config.
func hyprPersistRule(name, lua string) {
	path := hyprOverridesPath()
	marker := fmt.Sprintf(`output = "%s"`, name)
	var lines []string
	if data, err := os.ReadFile(path); err == nil {
		lines = py.Splitlines(string(data))
	}
	kept := []string{}
	for _, ln := range lines {
		if !strings.Contains(ln, marker) && py.Strip(ln) != "" {
			kept = append(kept, ln)
		}
	}
	kept = append(kept, lua)
	persist := func() error {
		if err := os.Mkdir(filepath.Dir(path), 0o700); err != nil && !os.IsExist(err) {
			return err
		}
		tmp := strings.TrimSuffix(path, filepath.Ext(path)) + ".tmp"
		if err := os.WriteFile(tmp, []byte(strings.Join(kept, "\n")+"\n"), 0o666); err != nil {
			return err
		}
		return os.Rename(tmp, path)
	}
	if err := persist(); err != nil {
		stderrf("hypr: could not persist %s: %v", path, err)
	}
}

func hyprDPMS(on bool) string {
	action := "off"
	if on {
		action = "on"
	}
	return hyprDispatch(fmt.Sprintf(`hl.dsp.dpms({ action = "%s" })`, action))
}

// Comandos de ventana/foco/workspace de Hyprland → dispatcher de la API Lua.
// Siguen los atajos de la config: 'Maximizar' es el fullscreen modo 1 (respeta
// la barra) y el modo 0 es pantalla completa real; los workspaces son
// relativos al monitor (m-1/m+1) y 'emptym' salta al primero vacío. Los ids
// viejos de niri quedan como alias para versiones anteriores de la app.
var hyprCmdMap = map[string]string{
	// ventana
	"fullscreen-window": "hl.dsp.window.fullscreen()",
	"maximize-window":   "hl.dsp.window.fullscreen({ mode = 1 })",
	"toggle-floating":   `hl.dsp.window.float({ action = "toggle" })`,
	"toggle-split":      `hl.dsp.layout("togglesplit")`,
	"pin-window":        "hl.dsp.window.pin()",
	"close-window":      "hl.dsp.window.close()",
	// foco
	"focus-left":   `hl.dsp.focus({ direction = "left" })`,
	"focus-right":  `hl.dsp.focus({ direction = "right" })`,
	"focus-up":     `hl.dsp.focus({ direction = "up" })`,
	"focus-down":   `hl.dsp.focus({ direction = "down" })`,
	"cycle-window": "hl.dsp.window.cycle_next()",
	// workspaces del monitor
	"workspace-prev":  `hl.dsp.focus({ workspace = "m-1" })`,
	"workspace-next":  `hl.dsp.focus({ workspace = "m+1" })`,
	"workspace-empty": `hl.dsp.focus({ workspace = "emptym" })`,
	"toggle-special":  "hl.dsp.workspace.toggle_special()",
	// mover la ventana activa
	"move-workspace-prev": `hl.dsp.window.move({ workspace = "m-1" })`,
	"move-workspace-next": `hl.dsp.window.move({ workspace = "m+1" })`,
	"move-to-special":     `hl.dsp.window.move({ workspace = "special" })`,
	"move-monitor-next":   `hl.dsp.window.move({ monitor = "+1" })`,
	// alias de la app anterior (ids de niri)
	"maximize-column":      "hl.dsp.window.fullscreen({ mode = 1 })",
	"focus-column-left":    `hl.dsp.focus({ direction = "left" })`,
	"focus-column-right":   `hl.dsp.focus({ direction = "right" })`,
	"focus-workspace-up":   `hl.dsp.focus({ workspace = "m-1" })`,
	"focus-workspace-down": `hl.dsp.focus({ workspace = "m+1" })`,
}

// Paneles de Noctalia: se lanzan con el exec de Hyprland para que hereden el
// entorno de la sesión gráfica; solo se ofrecen si `noctalia` está instalado.
var hyprNoctaliaCmds = map[string]string{
	"window-switcher": "noctalia msg window-switcher",
	"launcher":        "noctalia msg panel-toggle launcher",
	"control-center":  "noctalia msg panel-toggle control-center",
}

func hyprCmd(cmd, output string) string {
	// Los dispatchers actúan sobre el monitor/ventana enfocado: si se pidió un
	// monitor concreto se enfoca primero (como en niri).
	if output != "" {
		outs, _ := hyprOutputs()
		if findOutput(outs, output) == nil {
			return "monitor desconocido: " + output
		}
		result := hyprDispatch(fmt.Sprintf("hl.dsp.focus({ monitor = %s })", luaStr(output)))
		if result != "ok" || cmd == "focus-monitor" {
			return result
		}
		sleep(0.15)
	} else if cmd == "focus-monitor" {
		return "falta output para focus-monitor"
	}
	dsp, ok := hyprCmdMap[cmd]
	if !ok {
		if n, isN := hyprNoctaliaCmds[cmd]; isN && core.Which("noctalia") {
			dsp, ok = fmt.Sprintf(`hl.dsp.exec_cmd("%s")`, n), true
		}
	}
	if !ok {
		return "comando no disponible en Hyprland: " + cmd
	}
	return hyprDispatch(dsp)
}

func hyprCmdKeys() []string {
	keys := make([]string, 0, len(hyprCmdMap)+4)
	for k := range hyprCmdMap {
		keys = append(keys, k)
	}
	keys = append(keys, "focus-monitor")
	if core.Which("noctalia") {
		for k := range hyprNoctaliaCmds {
			keys = append(keys, k)
		}
	}
	return keys
}
