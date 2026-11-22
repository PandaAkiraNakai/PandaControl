package screens

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"apppanda/internal/core"
	"apppanda/internal/input"
	"apppanda/internal/media"
	"apppanda/internal/py"
	"apppanda/internal/pyjson"
)

// ─── niri ────────────────────────────────────────────────────────────────────

func niriSocketEnv() core.Env {
	matches, _ := filepath.Glob(filepath.Join(core.RuntimeDir(), "niri.*.sock"))
	candidates := core.NewestByMtime(matches)
	env := core.BaseEnv("LC_ALL", "C")
	if len(candidates) > 0 {
		env = env.Set("NIRI_SOCKET", candidates[0])
	}
	return env
}

func niriRun(args []string, timeout time.Duration) (int, string, string) {
	env := niriSocketEnv()
	if !env.Has("NIRI_SOCKET") {
		return -1, "", "no encontré socket de niri (¿está corriendo?)"
	}
	return runTriple(append([]string{"niri", "msg"}, args...), timeout, env,
		"timeout consultando niri", "niri no encontrado")
}

// processRunning es true si hay un proceso vivo cuyo /proc/<pid>/comm sea
// exactamente comm. Con skipArg se ignoran los que lleven ese argumento (un
// `kwin_wayland --virtual` de pruebas no es la sesión del usuario).
func processRunning(comm, skipArg string) bool {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false
	}
	for _, e := range entries {
		pid := e.Name()
		if !py.IsDigit(pid) {
			continue
		}
		data, err := os.ReadFile("/proc/" + pid + "/comm")
		if err != nil || py.Strip(string(data)) != comm {
			continue
		}
		if skipArg != "" {
			cmdline, err := os.ReadFile("/proc/" + pid + "/cmdline")
			if err != nil {
				continue
			}
			skip := false
			for _, a := range strings.Split(string(cmdline), "\x00") {
				if a == skipArg {
					skip = true
					break
				}
			}
			if skip {
				continue
			}
		}
		return true
	}
	return false
}

// ActiveCompositor devuelve "niri", "kde", "cosmic", "hyprland" o "unknown".
// Se resuelve en cada llamada (sin caché) porque el usuario alterna de sesión
// sin reiniciar el backend.
func ActiveCompositor() string {
	if niriSocketEnv().Has("NIRI_SOCKET") {
		return "niri"
	}
	if processRunning("Hyprland", "") {
		return "hyprland"
	}
	if processRunning("kwin_wayland", "--virtual") || processRunning("kwin_x11", "") {
		return "kde"
	}
	if processRunning("cosmic-comp", "") {
		return "cosmic"
	}
	return "unknown"
}

func niriOutputs() ([]*pyjson.Obj, any) {
	rc, stdout, stderr := niriRun([]string{"-j", "outputs"}, 5*time.Second)
	if rc != 0 {
		return []*pyjson.Obj{}, py.Trunc(orExit(stderr, stdout, rc), 300)
	}
	data, jerr := decodeJSON(stdout)
	if jerr != "" {
		return []*pyjson.Obj{}, "JSON inválido: " + jerr
	}
	return parseNiriOutputs(data), nil
}

// parseNiriOutputs arma la lista desde `niri msg -j outputs` (dict por nombre).
func parseNiriOutputs(data any) []*pyjson.Obj {
	out := []*pyjson.Obj{}
	obj, ok := data.(*pyjson.Obj)
	if !ok {
		return out
	}
	names := obj.Keys()
	sort.Strings(names)
	for _, name := range names {
		v, _ := obj.Get(name)
		info, ok := v.(*pyjson.Obj)
		if !ok {
			continue
		}
		label := joinNonEmpty(py.Strip(strOr(info, "make")), py.Strip(strOr(info, "model")))
		if label == "" {
			label = name
		}
		logical, _ := info.Get("logical")
		out = append(out, pyjson.New("name", name, "label", label, "on", logical != nil))
	}
	return out
}

func playerAppIDPrefix(player string) string {
	before, _, _ := py.Partition(player, ".")
	return strings.ToLower(before)
}

// niriFocusPlayerWindow enfoca la ventana cuyo app_id contiene el prefijo del
// player MPRIS ('brave.instance4662' → ventana con app_id que contenga 'brave').
func niriFocusPlayerWindow(player string) string {
	rc, stdout, stderr := niriRun([]string{"-j", "windows"}, 5*time.Second)
	if rc != 0 {
		return py.Trunc(orExit(stderr, "", rc), 200)
	}
	data, jerr := decodeJSON(stdout)
	if jerr != "" {
		return "json: " + jerr
	}
	prefix := playerAppIDPrefix(player)
	if prefix == "" {
		return "player sin prefijo"
	}
	windows, _ := data.([]any)
	var match *pyjson.Obj
	for _, w := range windows {
		wo, ok := w.(*pyjson.Obj)
		if ok && strings.Contains(strings.ToLower(strOr(wo, "app_id")), prefix) {
			match = wo
			break
		}
	}
	if match == nil {
		return "sin ventana con app_id ~ " + prefix
	}
	wid, _ := match.Get("id")
	if wid == nil {
		return "ventana sin id"
	}
	rc, _, stderr = niriRun([]string{"action", "focus-window", "--id", py.Str(wid)}, 5*time.Second)
	if rc != 0 {
		return py.Trunc(orExit(stderr, "", rc), 200)
	}
	return "ok"
}

// wtypeKey envía una tecla al compositor vía wtype. KWin no ofrece ese
// protocolo: ahí la tecla sale por ydotoold (input).
func wtypeKey(key string) string {
	rc, stdout, stderr := waylandClientRun("wtype", []string{key}, 5*time.Second)
	if rc != 0 {
		errMsg := py.Strip(orExit(stderr, stdout, rc))
		if strings.Contains(errMsg, input.UnsupportedMsg) {
			return input.UinputKey(key)
		}
		return py.Trunc(errMsg, 200)
	}
	return "ok"
}

// mprisRaise pide al player que traiga su ventana al frente
// (org.mpris.MediaPlayer2.Raise): el reemplazo portable de `niri msg action
// focus-window`, porque ni COSMIC ni Plasma tienen cliente de consola para
// enfocar ventanas.
func mprisRaise(player string) string {
	r := core.Exec([]string{"busctl", "--user", "call", "org.mpris.MediaPlayer2." + player,
		"/org/mpris/MediaPlayer2", "org.mpris.MediaPlayer2", "Raise"},
		5*time.Second, core.Opts{Env: media.PlayerctlEnv()})
	switch {
	case r.NotFound, r.Err != nil:
		return "busctl no encontrado"
	case r.Timeout:
		return "timeout en busctl"
	}
	if r.RC != 0 {
		return py.Trunc(py.Strip(orExit(r.Stderr, r.Stdout, r.RC)), 200)
	}
	return "ok"
}

// PlayerVideoFullscreen pone en pantalla completa el VIDEO (no la ventana):
// enfoca la ventana del player y manda la tecla F (atajo estándar de
// YouTube/Twitch/mpv/Spotify).
func PlayerVideoFullscreen(player string) string {
	var result string
	if ActiveCompositor() == "niri" {
		result = niriFocusPlayerWindow(player)
	} else {
		result = mprisRaise(player)
	}
	if result != "ok" {
		return "focus: " + result
	}
	sleep(0.15)
	return wtypeKey("f")
}

func niriSetOutput(name string, on bool) string {
	state := "off"
	if on {
		state = "on"
	}
	rc, stdout, stderr := niriRun([]string{"output", name, state}, 5*time.Second)
	if rc == 0 {
		return "ok"
	}
	return py.Trunc(orExit(stderr, stdout, rc), 300)
}

func niriDPMS(on bool) string {
	action := "power-off-monitors"
	if on {
		action = "power-on-monitors"
	}
	rc, stdout, stderr := niriRun([]string{"action", action}, 5*time.Second)
	if rc == 0 {
		return "ok"
	}
	return py.Trunc(orExit(stderr, stdout, rc), 300)
}

// ─── KDE Plasma (kscreen-doctor) ─────────────────────────────────────────────

// KDESessionEnv arma el entorno de la sesión gráfica: kscreen-doctor habla con
// KWin por D-Bus y el backend corre como servicio systemd sin
// WAYLAND_DISPLAY/DBUS_SESSION_BUS_ADDRESS propios (sin esto kscreen-doctor
// aborta con SIGABRT en vez de fallar limpio).
func KDESessionEnv() core.Env {
	runtimeDir := core.RuntimeDir()
	env := core.BaseEnv("LC_ALL", "C", "XDG_RUNTIME_DIR", runtimeDir)
	bus := filepath.Join(runtimeDir, "bus")
	if core.Exists(bus) {
		env = env.Set("DBUS_SESSION_BUS_ADDRESS", "unix:path="+bus)
	}
	if displays := core.WaylandDisplays(); len(displays) > 0 {
		env = env.Set("WAYLAND_DISPLAY", filepath.Base(displays[0]))
	}
	return env
}

func kscreenRun(args []string, timeout time.Duration) (int, string, string) {
	return runTriple(append([]string{"kscreen-doctor"}, args...), timeout, KDESessionEnv(),
		"timeout consultando kscreen-doctor", "kscreen-doctor no encontrado")
}

func kdeOutputs() ([]*pyjson.Obj, any) {
	rc, stdout, stderr := kscreenRun([]string{"-j"}, 5*time.Second)
	if rc != 0 {
		return []*pyjson.Obj{}, py.Trunc(orExit(stderr, stdout, rc), 300)
	}
	data, jerr := decodeJSON(stdout)
	if jerr != "" {
		return []*pyjson.Obj{}, "JSON inválido: " + jerr
	}
	return parseKDEOutputs(data), nil
}

func objList(o *pyjson.Obj, k string) []*pyjson.Obj {
	v, _ := o.Get(k)
	list, _ := v.([]any)
	out := make([]*pyjson.Obj, 0, len(list))
	for _, e := range list {
		if eo, ok := e.(*pyjson.Obj); ok {
			out = append(out, eo)
		}
	}
	return out
}

func objOr(o *pyjson.Obj, k string) *pyjson.Obj {
	v, _ := o.Get(k)
	if m, ok := v.(*pyjson.Obj); ok && m != nil {
		return m
	}
	return pyjson.New()
}

// parseKDEOutputs arma la lista desde `kscreen-doctor -j`.
func parseKDEOutputs(data any) []*pyjson.Obj {
	out := []*pyjson.Obj{}
	root, ok := data.(*pyjson.Obj)
	if !ok {
		return out
	}
	outputs := objList(root, "outputs")
	sort.SliceStable(outputs, func(i, j int) bool { return strOr(outputs[i], "name") < strOr(outputs[j], "name") })
	for _, info := range outputs {
		connected, _ := info.Get("connected")
		if !py.Truthy(connected) {
			continue
		}
		nameV, _ := info.Get("name")
		if !py.Truthy(nameV) {
			continue
		}
		enabled, _ := info.Get("enabled")
		item := pyjson.New("name", nameV, "label", nameV, "on", py.Truthy(enabled))
		// Geometría lógica (tamaño del modo / escala), para llevar el cursor
		// al centro de un monitor. kscreen-doctor no expone marca ni modelo.
		size, pos := objOr(info, "size"), objOr(info, "pos")
		scaleV, _ := info.Get("scale")
		scale := floatOr1(scaleV)
		if py.Truthy(enabled) && numOf(size.GetOr("width", int64(-1))) > 0 {
			w, _ := size.Get("width")
			h, _ := size.Get("height")
			item.Set("x", intOf(pos.GetOr("x", int64(0))))
			item.Set("y", intOf(pos.GetOr("y", int64(0))))
			item.Set("width", int(numOf(w)/scale))
			item.Set("height", int(numOf(h)/scale))
		}
		out = append(out, item)
	}
	return out
}

func kdeSetOutput(name string, on bool) string {
	action := "disable"
	if on {
		action = "enable"
	}
	rc, stdout, stderr := kscreenRun([]string{"output." + name + "." + action}, 5*time.Second)
	if rc == 0 {
		return "ok"
	}
	return py.Trunc(orExit(stderr, stdout, rc), 300)
}

func kdeDPMS(on bool) string {
	state := "off"
	if on {
		state = "on"
	}
	rc, stdout, stderr := kscreenRun([]string{"--dpms", state}, 5*time.Second)
	if rc == 0 {
		return "ok"
	}
	return py.Trunc(orExit(stderr, stdout, rc), 300)
}

// Comandos de ventana en KWin: sus acciones son atajos globales con nombre
// que se disparan por D-Bus (kglobalaccel), sin sintetizar teclas, así que
// funcionan aunque se reasignen las combinaciones en Preferencias del sistema.
var kdeCmdShortcuts = map[string]string{
	"fullscreen-window":    "Window Fullscreen",
	"close-window":         "Window Close",
	"maximize-column":      "Window Maximize",
	"focus-column-left":    "Switch Window Left",
	"focus-column-right":   "Switch Window Right",
	"focus-workspace-up":   "Switch One Desktop Up",
	"focus-workspace-down": "Switch One Desktop Down",
	"toggle-overview":      "Overview",
}

// kdeFocusOutput hace activo un monitor con la acción nativa de KWin "Switch
// to Screen N" (N = orden por prioridad de las salidas encendidas).
func kdeFocusOutput(name string) string {
	rc, stdout, stderr := kscreenRun([]string{"-j"}, 5*time.Second)
	if rc != 0 {
		return py.Trunc(orExit(stderr, stdout, rc), 300)
	}
	data, jerr := decodeJSON(stdout)
	if jerr != "" {
		return "JSON inválido: " + jerr
	}
	root, _ := data.(*pyjson.Obj)
	if root == nil {
		root = pyjson.New()
	}
	outputs := objList(root, "outputs")
	var target *pyjson.Obj
	for _, o := range outputs {
		if v, _ := o.Get("name"); v == name {
			target = o
			break
		}
	}
	if target == nil || !py.Truthy(target.GetOr("connected", nil)) {
		return "monitor desconocido: " + name
	}
	if !py.Truthy(target.GetOr("enabled", nil)) {
		return name + " está apagada"
	}
	var orden []*pyjson.Obj
	for _, o := range outputs {
		if py.Truthy(o.GetOr("enabled", nil)) {
			orden = append(orden, o)
		}
	}
	prio := func(o *pyjson.Obj) float64 {
		v, _ := o.Get("priority")
		if !py.Truthy(v) {
			return 99
		}
		return numOf(v)
	}
	sort.SliceStable(orden, func(i, j int) bool { return prio(orden[i]) < prio(orden[j]) })
	index := -1
	for i, o := range orden {
		if v, _ := o.Get("name"); v == name {
			index = i
			break
		}
	}
	return kdeShortcut("Switch to Screen " + py.Str(index))
}

func kdeShortcut(shortcut string) string {
	r := core.Exec([]string{"busctl", "--user", "call", "org.kde.kglobalaccel", "/component/kwin",
		"org.kde.kglobalaccel.Component", "invokeShortcut", "s", shortcut},
		5*time.Second, core.Opts{Env: KDESessionEnv()})
	switch {
	case r.NotFound, r.Err != nil:
		return "busctl no encontrado"
	case r.Timeout:
		return "timeout en kglobalaccel"
	}
	if r.RC != 0 {
		return py.Trunc(py.Strip(orExit(r.Stderr, r.Stdout, r.RC)), 300)
	}
	return "ok"
}

func kdeCmd(cmd, output string) string {
	if output != "" {
		result := kdeFocusOutput(output)
		if result != "ok" || cmd == "focus-monitor" {
			return result
		}
		sleep(0.15)
	} else if cmd == "focus-monitor" {
		return "falta output para focus-monitor"
	}
	shortcut, ok := kdeCmdShortcuts[cmd]
	if !ok {
		return "comando no disponible en KDE Plasma: " + cmd
	}
	return kdeShortcut(shortcut)
}
