// Package media es el port de panda_media.py: audio (pactl), micrófono, MPRIS
// (playerctl) y portapapeles (wl-clipboard).
package media

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"apppanda/internal/config"
	"apppanda/internal/core"
	"apppanda/internal/py"
	"apppanda/internal/pyjson"
)

// ─── Audio (pactl) ───────────────────────────────────────────────────────────

func pactlEnv() core.Env {
	return core.BaseEnv("XDG_RUNTIME_DIR", core.RuntimeDir(), "LC_ALL", "C.UTF-8")
}

// PactlRun ejecuta `pactl args...` y devuelve (rc, stdout, stderr recortado).
func PactlRun(args []string, timeout time.Duration) (int, string, string) {
	r := core.Exec(append([]string{"pactl"}, args...), timeout, core.Opts{Env: pactlEnv()})
	switch {
	case r.Timeout:
		return -1, "", "timeout consultando pactl"
	case r.NotFound, r.Err != nil:
		return -1, "", "pactl no encontrado"
	}
	return r.RC, r.Stdout, py.Strip(r.Stderr)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func errText(stderr, stdout string, rc int, n int) string {
	return py.Trunc(firstNonEmpty(stderr, stdout, fmt.Sprintf("exit %d", rc)), n)
}

// jsonList decodifica la salida JSON de pactl como lista de objetos.
func jsonList(stdout string) ([]any, string) {
	v, err := pyjson.Decode([]byte(stdout))
	if err != nil {
		return nil, "JSON inválido: " + pyJSONError(stdout, err)
	}
	list, ok := v.([]any)
	if !ok {
		return []any{}, ""
	}
	return list, ""
}

// pyJSONError aproxima el texto de json.JSONDecodeError.
func pyJSONError(doc string, err error) string {
	if se, ok := err.(*json.SyntaxError); ok {
		line, col := 1, 1
		off := int(se.Offset) - 1
		if off < 0 {
			off = 0
		}
		if off > len(doc) {
			off = len(doc)
		}
		for _, c := range doc[:off] {
			if c == '\n' {
				line++
				col = 1
			} else {
				col++
			}
		}
		return fmt.Sprintf("%s: line %d column %d (char %d)", se.Error(), line, col, off)
	}
	if strings.TrimSpace(doc) == "" {
		return "Expecting value: line 1 column 1 (char 0)"
	}
	return err.Error()
}

func objStr(o *pyjson.Obj, k string) string {
	v, _ := o.Get(k)
	if s, ok := v.(string); ok {
		return s
	}
	if v == nil || v == false {
		return ""
	}
	return py.Str(v)
}

func objMap(o *pyjson.Obj, k string) *pyjson.Obj {
	v, _ := o.Get(k)
	m, _ := v.(*pyjson.Obj)
	if m == nil {
		return pyjson.New()
	}
	return m
}

// AudioSinks lista los sinks con etiqueta, ícono y tipo.
func AudioSinks() ([]*pyjson.Obj, any) {
	rc, stdout, stderr := PactlRun([]string{"-f", "json", "list", "sinks"}, 5*time.Second)
	if rc != 0 {
		return []*pyjson.Obj{}, errText(stderr, stdout, rc, 300)
	}
	data, perr := jsonList(stdout)
	if perr != "" {
		return []*pyjson.Obj{}, perr
	}
	out := []*pyjson.Obj{}
	for _, item := range data {
		s, ok := item.(*pyjson.Obj)
		if !ok {
			continue
		}
		name := objStr(s, "name")
		if name == "" {
			continue
		}
		props := objMap(s, "properties")
		prof := strings.ToLower(objStr(props, "device.profile.name"))
		lname := strings.ToLower(name)
		var kind, icon string
		switch {
		case strings.Contains(prof, "hdmi") || strings.Contains(lname, "hdmi"):
			kind, icon = "hdmi", "📺"
		case strings.Contains(prof, "analog") || strings.Contains(lname, "analog"):
			kind, icon = "analog", "🎧"
		case strings.Contains(lname, "bluez") || strings.Contains(prof, "bluetooth"):
			kind, icon = "bt", "🔵"
		case strings.Contains(strings.ToLower(objStr(props, "device.bus")), "usb"):
			kind, icon = "usb", "🎚"
		default:
			kind, icon = "other", "🔊"
		}
		label := firstNonEmpty(
			py.Strip(objStr(props, "node.nick")),
			py.Strip(objStr(props, "alsa.name")),
			py.Strip(objStr(props, "device.description")),
			name,
		)
		out = append(out, pyjson.New("name", name, "label", label, "icon", icon, "kind", kind))
	}
	return out, nil
}

// AudioDefaultSink devuelve el sink por defecto.
func AudioDefaultSink() (string, any) {
	rc, stdout, stderr := PactlRun([]string{"get-default-sink"}, 5*time.Second)
	if rc != 0 {
		return "", errText(stderr, stdout, rc, 300)
	}
	return py.Strip(stdout), nil
}

func volumeAvg(vol *pyjson.Obj) any {
	var vals []float64
	for _, p := range vol.Pairs() {
		ch, ok := p.V.(*pyjson.Obj)
		if !ok {
			continue
		}
		s := ""
		if raw, has := ch.Get("value_percent"); has {
			s = py.Str(raw)
		}
		pct := py.Strip(strings.TrimRight(s, "%"))
		if f, ok := py.ParseFloat(pct); ok {
			vals = append(vals, f)
		}
	}
	if len(vals) == 0 {
		return nil
	}
	sum := 0.0
	for _, v := range vals {
		sum += v
	}
	return py.RoundHalfEven(sum / float64(len(vals)))
}

// AudioMaster da volumen promedio y mute del sink por defecto.
func AudioMaster() *pyjson.Obj {
	def, err := AudioDefaultSink()
	if err != nil || def == "" {
		return pyjson.New("volume_pct", nil, "muted", nil, "sink", "", "error", err)
	}
	rc, stdout, stderr := PactlRun([]string{"-f", "json", "list", "sinks"}, 5*time.Second)
	if rc != 0 {
		return pyjson.New("volume_pct", nil, "muted", nil, "sink", def,
			"error", errText(stderr, stdout, rc, 200))
	}
	data, perr := jsonList(stdout)
	if perr != "" {
		return pyjson.New("volume_pct", nil, "muted", nil, "sink", def, "error", perr)
	}
	for _, item := range data {
		s, ok := item.(*pyjson.Obj)
		if !ok || objStr(s, "name") != def {
			continue
		}
		mute, _ := s.Get("mute")
		return pyjson.New(
			"volume_pct", volumeAvg(objMap(s, "volume")),
			"muted", py.Truthy(mute),
			"sink", def,
			"error", nil,
		)
	}
	return pyjson.New("volume_pct", nil, "muted", nil, "sink", def,
		"error", "sink por defecto no encontrado")
}

// pctArg replica max(0, min(150, int(pct))) con su mensaje de error.
func pctArg(pct any) (int, string) {
	n, ok := py.ToInt(pct)
	if !ok {
		return 0, "pct inválido: " + py.Repr(pct)
	}
	if n < 0 {
		n = 0
	}
	if n > 150 {
		n = 150
	}
	return n, ""
}

func simpleResult(rc int, stderr string) string {
	if rc != 0 {
		return py.Trunc(firstNonEmpty(stderr, fmt.Sprintf("exit %d", rc)), 200)
	}
	return "ok"
}

var muteArgs = map[string]string{"on": "1", "off": "0", "toggle": "toggle"}

// AudioSetVolume fija el volumen del sink por defecto (0–150 %).
func AudioSetVolume(pct any) string {
	n, e := pctArg(pct)
	if e != "" {
		return e
	}
	rc, _, stderr := PactlRun([]string{"set-sink-volume", "@DEFAULT_SINK@", fmt.Sprintf("%d%%", n)}, 5*time.Second)
	return simpleResult(rc, stderr)
}

// AudioSetMute: state on | off | toggle.
func AudioSetMute(state string) string {
	arg, ok := muteArgs[state]
	if !ok {
		return "estado inválido: " + state
	}
	rc, _, stderr := PactlRun([]string{"set-sink-mute", "@DEFAULT_SINK@", arg}, 5*time.Second)
	return simpleResult(rc, stderr)
}

// AudioAppInputs lista los streams por aplicación (sink-inputs).
func AudioAppInputs() ([]*pyjson.Obj, any) {
	rc, stdout, stderr := PactlRun([]string{"-f", "json", "list", "sink-inputs"}, 5*time.Second)
	if rc != 0 {
		return []*pyjson.Obj{}, errText(stderr, stdout, rc, 200)
	}
	data, perr := jsonList(stdout)
	if perr != "" {
		return []*pyjson.Obj{}, perr
	}
	out := []*pyjson.Obj{}
	for _, item := range data {
		si, ok := item.(*pyjson.Obj)
		if !ok {
			continue
		}
		props := objMap(si, "properties")
		idx, _ := si.Get("index")
		label := firstNonEmpty(
			py.Strip(objStr(props, "application.name")),
			py.Strip(objStr(props, "media.name")),
			py.Strip(objStr(props, "application.process.binary")),
			"stream "+py.Str(idx),
		)
		mute, _ := si.Get("mute")
		out = append(out, pyjson.New(
			"id", idx,
			"label", label,
			"media", py.Strip(objStr(props, "media.name")),
			"volume_pct", volumeAvg(objMap(si, "volume")),
			"muted", py.Truthy(mute),
		))
	}
	return out, nil
}

// AudioSetAppVolume fija el volumen de un sink-input.
func AudioSetAppVolume(inputID string, pct any) string {
	if !py.IsDigit(inputID) {
		return "id inválido: " + inputID
	}
	n, e := pctArg(pct)
	if e != "" {
		return e
	}
	rc, _, stderr := PactlRun([]string{"set-sink-input-volume", inputID, fmt.Sprintf("%d%%", n)}, 5*time.Second)
	return simpleResult(rc, stderr)
}

// AudioSetAppMute: on | off | toggle de un sink-input.
func AudioSetAppMute(inputID, state string) string {
	if !py.IsDigit(inputID) {
		return "id inválido: " + inputID
	}
	arg, ok := muteArgs[state]
	if !ok {
		return "estado inválido: " + state
	}
	rc, _, stderr := PactlRun([]string{"set-sink-input-mute", inputID, arg}, 5*time.Second)
	return simpleResult(rc, stderr)
}

// ─── Micrófono ───────────────────────────────────────────────────────────────

// AudioSource da volumen y mute de la fuente por defecto.
func AudioSource() *pyjson.Obj {
	rc, stdout, stderr := PactlRun([]string{"get-default-source"}, 5*time.Second)
	if rc != 0 {
		return pyjson.New("volume_pct", nil, "muted", nil, "source", "",
			"error", errText(stderr, stdout, rc, 200))
	}
	def := py.Strip(stdout)
	rc, stdout, stderr = PactlRun([]string{"-f", "json", "list", "sources"}, 5*time.Second)
	if rc != 0 {
		return pyjson.New("volume_pct", nil, "muted", nil, "source", def,
			"error", errText(stderr, stdout, rc, 200))
	}
	data, perr := jsonList(stdout)
	if perr != "" {
		return pyjson.New("volume_pct", nil, "muted", nil, "source", def, "error", perr)
	}
	for _, item := range data {
		s, ok := item.(*pyjson.Obj)
		if !ok || objStr(s, "name") != def {
			continue
		}
		mute, _ := s.Get("mute")
		return pyjson.New(
			"volume_pct", volumeAvg(objMap(s, "volume")),
			"muted", py.Truthy(mute),
			"source", def,
			"error", nil,
		)
	}
	return pyjson.New("volume_pct", nil, "muted", nil, "source", def,
		"error", "fuente por defecto no encontrada")
}

// AudioSetMicMute: on | off | toggle del micrófono.
func AudioSetMicMute(state string) string {
	arg, ok := muteArgs[state]
	if !ok {
		return "estado inválido: " + state
	}
	rc, _, stderr := PactlRun([]string{"set-source-mute", "@DEFAULT_SOURCE@", arg}, 5*time.Second)
	return simpleResult(rc, stderr)
}

// AudioSetMicVolume fija el volumen del micrófono (0–150 %).
func AudioSetMicVolume(pct any) string {
	n, e := pctArg(pct)
	if e != "" {
		return e
	}
	rc, _, stderr := PactlRun([]string{"set-source-volume", "@DEFAULT_SOURCE@", fmt.Sprintf("%d%%", n)}, 5*time.Second)
	return simpleResult(rc, stderr)
}

// ─── MPRIS (playerctl) ───────────────────────────────────────────────────────

// PlayerctlEnv es el entorno con el que se habla con la sesión D-Bus.
func PlayerctlEnv() core.Env {
	return core.BaseEnv("XDG_RUNTIME_DIR", core.RuntimeDir(), "LC_ALL", "C.UTF-8")
}

// PlayerctlRun ejecuta `playerctl args...`.
func PlayerctlRun(args []string, timeout time.Duration) (int, string, string) {
	r := core.Exec(append([]string{"playerctl"}, args...), timeout, core.Opts{Env: PlayerctlEnv()})
	switch {
	case r.Timeout:
		return -1, "", "timeout"
	case r.NotFound, r.Err != nil:
		return -1, "", "playerctl no encontrado"
	}
	return r.RC, r.Stdout, py.Strip(r.Stderr)
}

// MprisPlayers lista los players (sin los ignorados en [mpris]).
func MprisPlayers(cfg *config.Map) []string {
	rc, stdout, _ := PlayerctlRun([]string{"-l"}, 5*time.Second)
	if rc != 0 {
		return []string{}
	}
	ignore := map[string]bool{}
	for _, p := range cfg.Sub("mpris").Strings("ignore_players", nil) {
		ignore[p] = true
	}
	out := []string{}
	for _, line := range py.Splitlines(stdout) {
		p := py.Strip(line)
		if p != "" && !ignore[p] {
			out = append(out, p)
		}
	}
	return out
}

// MprisStatus da estado y metadatos de un player.
func MprisStatus(player string) *pyjson.Obj {
	out := pyjson.New("status", "?", "title", "", "artist", "", "album", "")
	rc, stdout, _ := PlayerctlRun([]string{"-p", player, "status"}, 5*time.Second)
	if rc == 0 {
		out.Set("status", py.Strip(stdout))
	}
	for _, field := range []string{"title", "artist", "album"} {
		rc, stdout, _ := PlayerctlRun([]string{"-p", player, "metadata", "xesam:" + field}, 5*time.Second)
		if rc == 0 {
			out.Set(field, py.Strip(stdout))
		}
	}
	return out
}

// ─── Portapapeles (wl-clipboard) ─────────────────────────────────────────────

func waylandEnv() core.Env {
	return core.BaseEnv("XDG_RUNTIME_DIR", core.RuntimeDir(), "WAYLAND_DISPLAY", "wayland-1")
}

// ClipboardGet lee el portapapeles (solo texto UTF-8, hasta 100 000 bytes).
func ClipboardGet() *pyjson.Obj {
	const maxBytes = 100_000
	r := core.Exec([]string{"wl-paste", "--no-newline", "--type", "text"}, 5*time.Second,
		core.Opts{Env: waylandEnv(), Binary: true})
	switch {
	case r.NotFound, r.Err != nil:
		return pyjson.New("text", "", "error", "wl-paste no instalado (wl-clipboard)")
	case r.Timeout:
		return pyjson.New("text", "", "error", "timeout")
	}
	if r.RC != 0 {
		errs := strings.ToLower(py.Strip(strings.ToValidUTF8(r.Stderr, "�")))
		if errs == "" || strings.Contains(errs, "empty") || strings.Contains(errs, "no selection") {
			return pyjson.New("text", "", "error", nil)
		}
		return pyjson.New("text", "", "error", py.Trunc(errs, 200))
	}
	data := r.Stdout
	if len(data) > maxBytes {
		data = data[:maxBytes]
	}
	if !utf8.ValidString(data) {
		return pyjson.New("text", "", "error", "el portapapeles no es texto UTF-8")
	}
	return pyjson.New("text", data, "error", nil)
}

// ClipboardSet escribe texto con wl-copy (el hijo que queda sirviendo el
// contenido no hereda los pipes, así no se espera su EOF).
func ClipboardSet(text string) string {
	r := core.Exec([]string{"wl-copy"}, 5*time.Second,
		core.Opts{Env: waylandEnv(), Stdin: []byte(text), Binary: true, Discard: true})
	switch {
	case r.NotFound, r.Err != nil:
		return "wl-copy no instalado (wl-clipboard)"
	case r.Timeout:
		return "timeout"
	}
	if r.RC != 0 {
		return fmt.Sprintf("exit %d", r.RC)
	}
	return "ok"
}
