// Package input es el port de input_control.py: control de mouse y teclado
// del PC desde Panda Control.
//
// Mouse: socket DGRAM persistente a ydotoold (escribe `struct input_event`
// directo, sin fork/exec por movimiento, así soporta alta frecuencia y se
// siente fluido). Si el socket no está, cae al binario `ydotool`.
//
// Teclado/texto: wtype (no necesita daemon). En compositores sin
// zwp_virtual_keyboard_v1 (KDE Plasma) cae a ydotoold, traduciendo el texto
// con la distribución de teclado de la sesión (libxkbcommon, ver xkb.go).
package input

import (
	"encoding/binary"
	"fmt"
	"math"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"apppanda/internal/core"
	"apppanda/internal/py"
)

// UnsupportedMsg es el texto con que wtype avisa que el compositor no tiene
// el protocolo de teclado virtual (KWin).
const UnsupportedMsg = "does not support the virtual keyboard protocol"

// ─── Entorno ─────────────────────────────────────────────────────────────────

// env es el entorno Wayland de la sesión viva: COSMIC usaba wayland-1 y KWin
// wayland-0, así que se toma el socket más reciente en vez de fijar uno.
func env() core.Env {
	display := "wayland-0"
	if socks := core.WaylandDisplays(); len(socks) > 0 {
		display = filepath.Base(socks[0])
	}
	return core.BaseEnv("XDG_RUNTIME_DIR", core.RuntimeDir(), "WAYLAND_DISPLAY", display)
}

func ydotoolSocketPath() string {
	if p, ok := os.LookupEnv("YDOTOOL_SOCKET"); ok {
		return p
	}
	return fmt.Sprintf("/run/user/%d/.ydotool_socket", os.Getuid())
}

// ─── Códigos de evento (linux/input-event-codes.h) ───────────────────────────

const (
	evSyn     = 0x00
	evKey     = 0x01
	evRel     = 0x02
	synReport = 0x00
	relX      = 0x00
	relY      = 0x01
	relWheel  = 0x08
	relHWheel = 0x06
	btnLeft   = 0x110
	btnRight  = 0x111
	btnMiddle = 0x112
	// Botones laterales: el compositor los mapea a botón 8 (atrás) y 9
	// (adelante), que navegadores y gestores de archivos interpretan como
	// retroceder/avanzar.
	btnSide  = 0x113
	btnExtra = 0x114
)

// eventSize es sizeof(struct input_event) en x86-64: timeval (2×long) +
// type (u16) + code (u16) + value (s32).
const eventSize = 24

func event(etype, code uint16, value int32) []byte {
	b := make([]byte, eventSize)
	// timeval queda en cero, igual que en Python.
	binary.NativeEndian.PutUint16(b[16:], etype)
	binary.NativeEndian.PutUint16(b[18:], code)
	binary.NativeEndian.PutUint32(b[20:], uint32(value))
	return b
}

var synEvent = event(evSyn, synReport, 0)

func concat(parts ...[]byte) []byte {
	var out []byte
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// ─── Cliente persistente a ydotoold ──────────────────────────────────────────

// ydotoolSocket mantiene un socket DGRAM abierto a ydotoold y reenvía
// input_events. Reconecta solo si el envío falla. Seguro entre goroutines.
type ydotoolSocket struct {
	mu   sync.Mutex
	conn *net.UnixConn
}

func (y *ydotoolSocket) connect() *net.UnixConn {
	addr := &net.UnixAddr{Name: ydotoolSocketPath(), Net: "unixgram"}
	c, err := net.DialUnix("unixgram", nil, addr)
	if err != nil {
		return nil
	}
	return c
}

func sendChunks(c *net.UnixConn, chunks [][]byte) bool {
	for _, ch := range chunks {
		if _, err := c.Write(ch); err != nil {
			return false
		}
	}
	return true
}

// send envía input_events a ydotoold. CADA evento va en su propio datagrama:
// ydotoold lee un solo `struct input_event` por recv, así que un datagrama con
// varios eventos se trunca y se pierden todos menos el primero (era el bug que
// rompía las diagonales: REL_Y y SYN se descartaban).
func (y *ydotoolSocket) send(payload []byte) bool {
	var chunks [][]byte
	for i := 0; i < len(payload); i += eventSize {
		end := i + eventSize
		if end > len(payload) {
			end = len(payload)
		}
		chunks = append(chunks, payload[i:end])
	}
	y.mu.Lock()
	defer y.mu.Unlock()
	if y.conn == nil {
		y.conn = y.connect()
	}
	if y.conn == nil {
		return false
	}
	if sendChunks(y.conn, chunks) {
		return true
	}
	// ydotoold reinició o cerró: reconecta una vez y reintenta.
	y.conn.Close()
	y.conn = y.connect()
	if y.conn == nil {
		return false
	}
	return sendChunks(y.conn, chunks)
}

var yd = &ydotoolSocket{}

func movePayload(dx, dy int) []byte {
	var p []byte
	if dx != 0 {
		p = append(p, event(evRel, relX, int32(dx))...)
	}
	if dy != 0 {
		p = append(p, event(evRel, relY, int32(dy))...)
	}
	return append(p, synEvent...)
}

// ─── Interpolador de movimiento (suaviza saltos grandes) ─────────────────────

// quantize es el entero a aplicar este tick avanzando hacia el objetivo. Si el
// paso suavizado es <1 px pero todavía queda ≥1 px pendiente, avanza 1 px para
// no estancarse; si lo pendiente ya es subpíxel, devuelve 0 (lo conserva).
func quantize(step, total float64) int {
	if step >= 1.0 || step <= -1.0 {
		return int(step) // trunca hacia cero
	}
	if total >= 1.0 {
		return 1
	}
	if total <= -1.0 {
		return -1
	}
	return 0
}

// Parámetros del interpolador. FREQ × MAX_STEP = velocidad máxima de salida
// (px/s): debe SUPERAR la velocidad de entrada del dedo (hasta ~16000 px/s en
// flicks) o lo pendiente se acumula y el cursor se arrastra detrás.
const (
	moverFreq        = 400.0 // Hz de la goroutine aplicadora
	moverAlpha       = 0.5   // fracción de lo pendiente que se consume por tick
	moverMaxStep     = 40.0  // tope de px por tick (por magnitud)
	moverIdleTimeout = 2.0   // s sin pendiente: la goroutine se apaga sola
)

// mouseMover recibe deltas objetivo y los aplica al socket en subpasos finos
// a alta frecuencia, así un delta grande (p. ej. 50 px de un flick) no se ve
// como un salto: se reparte a 400 Hz con easing.
type mouseMover struct {
	mu      sync.Mutex
	tx, ty  float64
	started bool
}

func (m *mouseMover) add(dx, dy float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tx += dx
	m.ty += dy
	if !m.started {
		m.started = true
		go m.loop()
	}
}

func (m *mouseMover) loop() {
	dt := time.Duration(float64(time.Second) / moverFreq)
	idleTicks := 0
	idleLimit := int(moverIdleTimeout * moverFreq)
	if idleLimit < 1 {
		idleLimit = 1
	}
	for {
		m.mu.Lock()
		tx, ty := m.tx, m.ty
		if tx != 0 || ty != 0 {
			idleTicks = 0
		} else {
			idleTicks++
			if idleTicks >= idleLimit {
				// Nada pendiente hace moverIdleTimeout: apagarse. El chequeo
				// y el apagado quedan atómicos bajo el mismo lock que add()
				// usa para relanzar, así no se pierde un delta que llegue
				// justo en este instante.
				m.started = false
				m.mu.Unlock()
				return
			}
		}
		m.mu.Unlock()
		if tx != 0 || ty != 0 {
			sx := tx * moverAlpha
			sy := ty * moverAlpha
			// Tope por MAGNITUD del vector (no por eje) para no deformar la
			// dirección: escalar ambos ejes por igual mantiene el ángulo.
			mag := math.Sqrt(sx*sx + sy*sy)
			if mag > moverMaxStep {
				f := moverMaxStep / mag
				sx *= f
				sy *= f
			}
			ix := quantize(sx, tx)
			iy := quantize(sy, ty)
			if ix != 0 || iy != 0 {
				if !yd.send(movePayload(ix, iy)) {
					ydotoolCLI([]string{"mousemove", "--", strconv.Itoa(ix), strconv.Itoa(iy)})
				}
				m.mu.Lock()
				m.tx -= float64(ix)
				m.ty -= float64(iy)
				m.mu.Unlock()
			}
		}
		time.Sleep(dt)
	}
}

var mover = &mouseMover{}

// ─── Fallback: binario ydotool ───────────────────────────────────────────────

// procResult replica `(stderr or stdout or f"exit {rc}").strip()[:200]`.
func procResult(r core.Result) string {
	msg := r.Stderr
	if msg == "" {
		msg = r.Stdout
	}
	if msg == "" {
		msg = fmt.Sprintf("exit %d", r.RC)
	}
	return py.Trunc(py.Strip(msg), 200)
}

func ydotoolCLI(args []string) string {
	r := core.Exec(append([]string{"ydotool"}, args...), 3*time.Second, core.Opts{Env: env()})
	switch {
	case r.NotFound, r.Err != nil:
		return "ydotool no instalado (sudo pacman -S ydotool && " +
			"systemctl --user enable --now ydotool.service)"
	case r.Timeout:
		return "timeout"
	}
	if r.RC != 0 {
		return procResult(r)
	}
	return "ok"
}

// ─── Mouse ───────────────────────────────────────────────────────────────────

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// MouseMove encola el delta en el interpolador, que lo aplica suavizado a
// alta frecuencia (aplicarlo de golpe causaba tirones con deltas grandes).
func MouseMove(dx, dy int) string {
	dx = clamp(dx, -5000, 5000)
	dy = clamp(dy, -5000, 5000)
	if dx != 0 || dy != 0 {
		mover.add(float64(dx), float64(dy))
	}
	return "ok"
}

var buttonCodes = map[string]uint16{
	"left": btnLeft, "right": btnRight, "middle": btnMiddle,
	"back": btnSide, "forward": btnExtra,
}

var buttonCLI = map[string]string{
	"left": "0xC0", "right": "0xC1", "middle": "0xC2",
	"back": "0xC3", "forward": "0xC4",
}

// MouseMoveAbsolute teletransporta el puntero a una coordenada del layout (no
// pasa por el interpolador: es un salto, no un gesto). Lo usa "fijar monitor"
// en COSMIC, donde la pantalla activa es la que tiene el cursor.
func MouseMoveAbsolute(x, y int) string {
	return ydotoolCLI([]string{"mousemove", "--absolute", "-x", strconv.Itoa(x), "-y", strconv.Itoa(y)})
}

// MouseClick hace clic con left | right | middle | back | forward.
func MouseClick(button string) string {
	code, ok := buttonCodes[button]
	if !ok {
		return "botón desconocido: " + button
	}
	payload := concat(event(evKey, code, 1), synEvent, event(evKey, code, 0), synEvent)
	if yd.send(payload) {
		return "ok"
	}
	return ydotoolCLI([]string{"click", buttonCLI[button]})
}

var scrollDelta = map[string]int32{"up": 1, "down": -1}
var scrollCLI = map[string]string{"up": "0xC4", "down": "0xC5"}

// MouseScroll mueve la rueda: up | down.
func MouseScroll(direction string) string {
	delta, ok := scrollDelta[direction]
	if !ok {
		return "dirección desconocida: " + direction
	}
	if yd.send(concat(event(evRel, relWheel, delta), synEvent)) {
		return "ok"
	}
	return ydotoolCLI([]string{"click", scrollCLI[direction]})
}

// ─── Resaltar cursor (agrandarlo un rato para ubicarlo) ──────────────────────
//
// niri redibuja el cursor en caliente al cambiar `xcursor-size` en su config.
// Para "encontrar el mouse" (p. ej. en la tele, donde el puntero se pierde) se
// agranda unos segundos y vuelve solo a su tamaño. Se edita la línea
// `xcursor-size` en la config de niri sin importar en qué archivo incluido viva.

func niriConfigDir() string {
	d := "~/.config/niri"
	if v, ok := os.LookupEnv("NIRI_CONFIG_DIR"); ok {
		d = v
	}
	return core.ExpandUser(d)
}

var xcursorRe = regexp.MustCompile(`(xcursor-size\s+)(\d+)`)

var (
	cursorMu     sync.Mutex
	cursorGen    int  // cada pulsación incrementa; solo revierte la última
	cursorNormal *int // tamaño "de reposo" recordado entre pulsos
)

// globRecursive replica sorted(glob.glob(root/**/pattern, recursive=True)):
// recorre el árbol (siguiendo symlinks a carpetas, sin entrar ni devolver
// nombres ocultos) y devuelve las rutas cuyo nombre cumple match.
func globRecursive(root string, match func(name string) bool) []string {
	var out []string
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		if depth > 40 {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			p := filepath.Join(dir, name)
			if match(name) {
				out = append(out, p)
			}
			if core.IsDir(p) {
				walk(p, depth+1)
			}
		}
	}
	if core.IsDir(root) {
		walk(root, 0)
	}
	sort.Strings(out)
	return out
}

// findCursorCfg devuelve (ruta, tamaño actual) del primer .kdl de niri que
// define xcursor-size.
func findCursorCfg() (string, int, bool) {
	paths := globRecursive(niriConfigDir(), func(n string) bool { return strings.HasSuffix(n, ".kdl") })
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		m := xcursorRe.FindStringSubmatch(string(data))
		if m != nil {
			n, _ := strconv.Atoi(m[2])
			return p, n, true
		}
	}
	return "", 0, false
}

// setCursorSize reescribe xcursor-size en path. Atómico (tmp + rename) para
// que niri nunca lea el archivo a medio escribir.
func setCursorSize(path string, size int) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	text := string(data)
	loc := xcursorRe.FindStringSubmatchIndex(text)
	if loc == nil {
		return false
	}
	newText := text[:loc[2]] + text[loc[2]:loc[3]] + strconv.Itoa(size) + text[loc[1]:]
	if newText == text {
		return false
	}
	tmp := path + ".apppanda.tmp"
	if err := os.WriteFile(tmp, []byte(newText), 0o666); err != nil {
		os.Remove(tmp)
		return false
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return false
	}
	return true
}

// cursorNudge hace un micromovimiento (1 px ida y vuelta) para que el
// compositor redibuje el cursor con el tamaño nuevo al instante.
func cursorNudge() {
	yd.send(movePayload(1, 0))
	yd.send(movePayload(-1, 0))
}

// CursorJiggle sacude el puntero para ubicarlo a ojo. Reemplaza al cursor
// grande en escritorios que no releen el tamaño en caliente (COSMIC toma
// XCURSOR_SIZE al arrancar la sesión). Queda en el mismo lugar: los pulsos se
// cancelan de ida y vuelta.
func CursorJiggle() string {
	const pulsos, amplitud = 8, 70
	for i := 0; i < pulsos; i++ {
		dx := amplitud
		if i%2 != 0 {
			dx = -amplitud
		}
		yd.send(movePayload(dx, 0))
		time.Sleep(50 * time.Millisecond)
	}
	return "ok"
}

// Hyprland cambia tema y tamaño del cursor en caliente con `hyprctl
// setcursor`, sin tocar archivos. El tema/tamaño de reposo se leen de las
// variables HYPRCURSOR_*/XCURSOR_* que declara la config (hl.env(...) en Lua o
// `env = ...` en hyprland.conf); el backend corre como servicio y no las hereda.

func hyprConfigDir() string {
	d := "~/.config/hypr"
	if v, ok := os.LookupEnv("HYPR_CONFIG_DIR"); ok {
		d = v
	}
	return core.ExpandUser(d)
}

var hyprCursorRe = regexp.MustCompile(`(HYPRCURSOR|XCURSOR)_(THEME|SIZE)["']?\s*[,=]\s*["']?([\p{L}\p{N}_.+-]+)`)

// hyprEnv es el entorno con HYPRLAND_INSTANCE_SIGNATURE del Hyprland vivo, o
// nil si no hay ninguno corriendo.
func hyprEnv() core.Env {
	runtimeDir := core.RuntimeDir()
	base := filepath.Join(runtimeDir, "hypr")
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil
	}
	var best string
	var bestT time.Time
	for _, e := range entries {
		d := filepath.Join(base, e.Name())
		if !core.Exists(filepath.Join(d, ".socket.sock")) {
			continue
		}
		st, err := os.Stat(d)
		if err != nil {
			continue
		}
		if best == "" || st.ModTime().After(bestT) {
			best, bestT = e.Name(), st.ModTime()
		}
	}
	if best == "" {
		return nil
	}
	return core.BaseEnv("XDG_RUNTIME_DIR", runtimeDir, "HYPRLAND_INSTANCE_SIGNATURE", best)
}

// hyprCursorCfg devuelve (tema, tamaño) de reposo según la config de
// Hyprland. HYPRCURSOR_* manda sobre XCURSOR_*; sin nada declarado cae al tema
// por defecto y 24 px.
func hyprCursorCfg() (string, int) {
	found := map[[2]string]string{}
	paths := globRecursive(hyprConfigDir(), func(string) bool { return true })
	for _, p := range paths {
		if !strings.HasSuffix(p, ".lua") && !strings.HasSuffix(p, ".conf") {
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		text := py.UniversalNewlines(string(data))
		for _, line := range strings.SplitAfter(text, "\n") {
			trimmed := strings.TrimLeftFunc(line, unicode.IsSpace)
			if strings.HasPrefix(trimmed, "--") || strings.HasPrefix(trimmed, "#") {
				continue
			}
			for _, m := range hyprCursorRe.FindAllStringSubmatch(line, -1) {
				k := [2]string{m[1], m[2]}
				if _, ok := found[k]; !ok {
					found[k] = m[3]
				}
			}
		}
	}
	theme := firstNonEmpty(found[[2]string{"HYPRCURSOR", "THEME"}], found[[2]string{"XCURSOR", "THEME"}], "default")
	size := firstNonEmpty(found[[2]string{"HYPRCURSOR", "SIZE"}], found[[2]string{"XCURSOR", "SIZE"}], "24")
	n, ok := py.ParseInt(size)
	if !ok {
		return theme, 24
	}
	return theme, n
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func hyprSetCursor(e core.Env, theme string, size int) bool {
	r := core.Exec([]string{"hyprctl", "setcursor", theme, strconv.Itoa(size)}, 3*time.Second, core.Opts{Env: e})
	if !r.Started() {
		return false
	}
	return r.RC == 0 && py.Strip(r.Stdout) == "ok"
}

func hyprCursorHighlight(e core.Env, big int, seconds float64) string {
	theme, normal := hyprCursorCfg()
	cursorMu.Lock()
	cursorGen++
	myGen := cursorGen
	cursorMu.Unlock()
	if !hyprSetCursor(e, theme, big) {
		return CursorJiggle()
	}
	cursorNudge()
	go func() {
		time.Sleep(time.Duration(seconds * float64(time.Second)))
		cursorMu.Lock()
		stale := cursorGen != myGen
		cursorMu.Unlock()
		if stale {
			return // una pulsación más nueva se hará cargo
		}
		hyprSetCursor(e, theme, normal)
		cursorNudge()
	}()
	return "ok"
}

// CursorHighlight agranda el cursor a 72 px durante 2 s y lo devuelve a su
// tamaño normal. Si se pulsa de nuevo mientras está grande, extiende la
// ventana en vez de encogerlo antes. Hyprland va por `hyprctl setcursor`;
// niri, editando xcursor-size en su config; el resto, sacudiendo el puntero.
func CursorHighlight() string { return cursorHighlight(72, 2.0) }

func cursorHighlight(big int, seconds float64) string {
	if e := hyprEnv(); e != nil {
		return hyprCursorHighlight(e, big, seconds)
	}
	path, cur, ok := findCursorCfg()
	if !ok {
		// Sin Hyprland ni config de niri (COSMIC, Plasma) no hay tamaño que
		// cambiar en caliente: se sacude el puntero, que cumple el mismo fin.
		return CursorJiggle()
	}
	cursorMu.Lock()
	// El tamaño normal es el de reposo: se captura cuando se ve un valor
	// distinto del agrandado y se recuerda durante la ráfaga de pulsos.
	if cur != big {
		c := cur
		cursorNormal = &c
	}
	normal := 24 // si se arrancó con el cursor ya grande
	if cursorNormal != nil {
		normal = *cursorNormal
	}
	cursorGen++
	myGen := cursorGen
	cursorMu.Unlock()
	if cur != big && !setCursorSize(path, big) {
		return "no pude editar la config de niri"
	}
	cursorNudge()
	go func() {
		time.Sleep(time.Duration(seconds * float64(time.Second)))
		cursorMu.Lock()
		stale := cursorGen != myGen
		cursorMu.Unlock()
		if stale {
			return
		}
		if setCursorSize(path, normal) {
			cursorNudge()
		}
	}()
	return "ok"
}

// ─── Teclado sin zwp_virtual_keyboard_v1 (KDE Plasma) ────────────────────────
//
// KWin no ofrece el protocolo de teclado virtual a clientes comunes, así que
// wtype falla con "Compositor does not support the virtual keyboard protocol".
// En ese caso las teclas salen por el uinput de ydotoold, que son códigos de
// tecla físicos: el compositor los traduce con SU distribución (p. ej. "es").
// Para escribir texto hace falta el mapa inverso carácter → tecla +
// modificadores de esa distribución; se arma con libxkbcommon (xkb.go).

const (
	keyLeftShift = 42
	keyLeftCtrl  = 29
	keyLeftAlt   = 56
	keyRightAlt  = 100
	keyLeftMeta  = 125
)

var evdevKeys = map[string]int{
	"Return": 28, "Escape": 1, "Tab": 15, "BackSpace": 14, "Delete": 111,
	"Up": 103, "Down": 108, "Left": 105, "Right": 106, "Home": 102, "End": 107,
	"Page_Up": 104, "Page_Down": 109, "Print": 99, "super_L": keyLeftMeta,
	"F1": 59, "F2": 60, "F3": 61, "F4": 62, "F5": 63, "F6": 64, "F7": 65,
	"F8": 66, "F9": 67, "F10": 68, "F11": 87, "F12": 88,
}

var evdevMods = map[string]int{"ctrl": keyLeftCtrl, "shift": keyLeftShift, "alt": keyLeftAlt,
	"logo": keyLeftMeta}

// deadKeysyms: marca combinante → keysym de la tecla muerta que la compone.
var deadKeysyms = map[rune]uint32{
	'́': 0xFE51, // dead_acute
	'̀': 0xFE50, // dead_grave
	'̂': 0xFE52, // dead_circumflex
	'̃': 0xFE53, // dead_tilde
	'̈': 0xFE57, // dead_diaeresis
}

// spacingAccents: signos que en distribuciones como "es" solo existen como
// tecla muerta + espacio. El orden importa (es el del dict de Python).
var spacingAccents = []struct {
	signo rune
	marca rune
}{
	{'^', '̂'}, {'`', '̀'}, {'´', '́'}, {'¨', '̈'}, {'~', '̃'},
}

func spacingMark(ch rune) (rune, bool) {
	for _, s := range spacingAccents {
		if s.signo == ch {
			return s.marca, true
		}
	}
	return 0, false
}

func isDeadKeysym(sym uint32) bool {
	for _, v := range deadKeysyms {
		if v == sym {
			return true
		}
	}
	return false
}

var keypadCodes = map[int]bool{55: true, 71: true, 72: true, 73: true, 74: true, 75: true,
	76: true, 77: true, 78: true, 79: true, 80: true, 81: true, 82: true, 83: true,
	96: true, 98: true, 117: true, 121: true}

// combo es una tecla evdev con sus modificadores.
type combo struct {
	code int
	mods []int
}

// pesoLess compara la preferencia entre teclas que dan el mismo carácter
// (_peso): teclado principal antes que teclas multimedia (códigos altos) o el
// numérico, y menos modificadores.
func pesoLess(a, b combo) bool {
	ka := [3]int{b2i(a.code > 255), b2i(keypadCodes[a.code]), len(a.mods)}
	kb := [3]int{b2i(b.code > 255), b2i(keypadCodes[b.code]), len(b.mods)}
	for i := 0; i < 3; i++ {
		if ka[i] != kb[i] {
			return ka[i] < kb[i]
		}
	}
	return false
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// keymap es el mapa inverso de una distribución: carácter → combo (nil para
// los signos que se escriben con tecla muerta + espacio) y keysym de tecla
// muerta → combo.
type keymap struct {
	chars   map[rune]*combo
	muertas map[uint32]combo
}

var (
	layoutRe     = regexp.MustCompile(`(?m)^LayoutList=([^,\n]+)`)
	variantRe    = regexp.MustCompile(`(?m)^VariantList=([^,\n]*)`)
	xorgLayoutRe = regexp.MustCompile(`"XkbLayout"\s+"([^",]+)`)
)

// layoutActual devuelve la distribución de teclado de la sesión: kxkbrc (KDE)
// o, si no, la del sistema.
func layoutActual() (string, string) {
	if data, err := os.ReadFile(core.ExpandUser("~/.config/kxkbrc")); err == nil {
		txt := py.UniversalNewlines(string(data))
		if lay := layoutRe.FindStringSubmatch(txt); lay != nil {
			variant := ""
			if v := variantRe.FindStringSubmatch(txt); v != nil {
				variant = py.Strip(v[1])
			}
			return py.Strip(lay[1]), variant
		}
	}
	if data, err := os.ReadFile("/etc/X11/xorg.conf.d/00-keyboard.conf"); err == nil {
		if lay := xorgLayoutRe.FindStringSubmatch(string(data)); lay != nil {
			return lay[1], ""
		}
	}
	return "us", ""
}

var (
	keymapMu    sync.Mutex
	keymapCache = map[[2]string]*keymap{}
)

// mapaTeclas devuelve (y cachea) el mapa inverso de layout/variant.
func mapaTeclas(layout, variant string) (*keymap, error) {
	k := [2]string{layout, variant}
	keymapMu.Lock()
	defer keymapMu.Unlock()
	if km, ok := keymapCache[k]; ok {
		return km, nil
	}
	km, err := buildKeymap(layout, variant)
	if err != nil {
		return nil, err
	}
	if _, ok := km.chars['\n']; !ok {
		km.chars['\n'] = &combo{28, []int{}}
	}
	if _, ok := km.chars['\t']; !ok {
		km.chars['\t'] = &combo{15, []int{}}
	}
	for _, s := range spacingAccents {
		_, has := km.chars[s.signo]
		_, dead := km.muertas[deadKeysyms[s.marca]]
		_, space := km.chars[' ']
		if !has && dead && space {
			km.chars[s.signo] = nil // muerta + espacio, se resuelve en combosParaTexto
		}
	}
	keymapCache[k] = km
	return km, nil
}

func comboPayload(code int, mods []int) []byte {
	var p []byte
	for _, m := range mods {
		p = append(p, event(evKey, uint16(m), 1)...)
		p = append(p, synEvent...)
	}
	p = append(p, event(evKey, uint16(code), 1)...)
	p = append(p, synEvent...)
	p = append(p, event(evKey, uint16(code), 0)...)
	p = append(p, synEvent...)
	for i := len(mods) - 1; i >= 0; i-- {
		p = append(p, event(evKey, uint16(mods[i]), 0)...)
		p = append(p, synEvent...)
	}
	return p
}

// combosParaTexto traduce el texto a combos; devuelve además los caracteres
// que la distribución no puede escribir.
func combosParaTexto(text string) ([]combo, []rune, error) {
	km, err := mapaTeclas(layoutActual())
	if err != nil {
		return nil, nil, err
	}
	combos, faltan := combosConMapa(km, text)
	return combos, faltan, nil
}

// combosConMapa es la parte pura de combosParaTexto.
func combosConMapa(km *keymap, text string) ([]combo, []rune) {
	var combos []combo
	var faltan []rune
	for _, ch := range strings.ReplaceAll(text, "\r\n", "\n") {
		c, in := km.chars[ch]
		if in && c != nil {
			combos = append(combos, *c)
			continue
		}
		if in { // signo de tecla muerta: muerta + espacio
			marca, _ := spacingMark(ch)
			combos = append(combos, km.muertas[deadKeysyms[marca]], *km.chars[' '])
			continue
		}
		if d, ok := nfdAcento[ch]; ok {
			base, marca := d[0], d[1]
			bc, inBase := km.chars[base]
			dead, inDead := km.muertas[deadKeysyms[marca]]
			if inBase && bc != nil && inDead {
				combos = append(combos, dead, *bc)
				continue
			}
		}
		faltan = append(faltan, ch)
	}
	return combos, faltan
}

func uinputCombos(combos []combo) string {
	for _, c := range combos {
		if !yd.send(comboPayload(c.code, c.mods)) {
			return "no pude hablar con ydotoold (systemctl --user status ydotool)"
		}
		time.Sleep(4 * time.Millisecond)
	}
	return "ok"
}

// UinputKey manda una tecla de la whitelist (formato "ctrl+shift+z", "F5",
// "super") por uinput. Si no se puede cargar la distribución de teclado,
// lanza un py.Error (en Python la excepción escapaba y el servidor respondía
// 500 con su texto).
func UinputKey(key string) string {
	if key == "super" {
		return uinputCombos([]combo{{keyLeftMeta, []int{}}})
	}
	parts := strings.Split(key, "+")
	mods, final := parts[:len(parts)-1], parts[len(parts)-1]
	code, ok := evdevKeys[final]
	if !ok {
		km, err := mapaTeclas(layoutActual())
		if err != nil {
			panic(&py.Error{Msg: err.Error()})
		}
		var c *combo
		if rs := []rune(final); len(rs) == 1 {
			c = km.chars[rs[0]]
		}
		if c == nil {
			return "tecla desconocida en la distribución actual: " + final
		}
		code = c.code
	}
	codes := make([]int, 0, len(mods))
	for _, m := range mods {
		mc, ok := evdevMods[m]
		if !ok {
			return "modificador desconocido: " + py.Repr(m)
		}
		codes = append(codes, mc)
	}
	return uinputCombos([]combo{{code, codes}})
}

func uinputText(text string) string {
	combos, faltan, err := combosParaTexto(text)
	if err != nil {
		return "no pude cargar la distribución de teclado: " + err.Error()
	}
	result := uinputCombos(combos)
	if result == "ok" && len(faltan) > 0 {
		set := map[rune]bool{}
		var uniq []rune
		for _, r := range faltan {
			if !set[r] {
				set[r] = true
				uniq = append(uniq, r)
			}
		}
		sort.Slice(uniq, func(i, j int) bool { return uniq[i] < uniq[j] })
		fmt.Fprintf(os.Stderr, "teclado: sin tecla en la distribución para %s\n",
			py.Repr(py.Trunc(string(uniq), 40)))
	}
	return result
}

// ─── Teclado (wtype) ─────────────────────────────────────────────────────────

func wtype(args []string) string {
	r := core.Exec(append([]string{"wtype"}, args...), 3*time.Second, core.Opts{Env: env()})
	switch {
	case r.NotFound, r.Err != nil:
		return "wtype no instalado (sudo pacman -S wtype)"
	case r.Timeout:
		return "timeout"
	}
	if r.RC != 0 {
		return procResult(r)
	}
	return "ok"
}

// keyCommands es la whitelist de teclas especiales → args para wtype.
var keyCommands = map[string][]string{
	"Return":       {"-k", "Return"},
	"Escape":       {"-k", "Escape"},
	"Tab":          {"-k", "Tab"},
	"BackSpace":    {"-k", "BackSpace"},
	"Delete":       {"-k", "Delete"},
	"Up":           {"-k", "Up"},
	"Down":         {"-k", "Down"},
	"Left":         {"-k", "Left"},
	"Right":        {"-k", "Right"},
	"Home":         {"-k", "Home"},
	"End":          {"-k", "End"},
	"Page_Up":      {"-k", "Page_Up"},
	"Page_Down":    {"-k", "Page_Down"},
	"ctrl+c":       {"-M", "ctrl", "-k", "c", "-m", "ctrl"},
	"ctrl+v":       {"-M", "ctrl", "-k", "v", "-m", "ctrl"},
	"ctrl+z":       {"-M", "ctrl", "-k", "z", "-m", "ctrl"},
	"ctrl+x":       {"-M", "ctrl", "-k", "x", "-m", "ctrl"},
	"ctrl+a":       {"-M", "ctrl", "-k", "a", "-m", "ctrl"},
	"ctrl+shift+z": {"-M", "ctrl", "-M", "shift", "-k", "z", "-m", "shift", "-m", "ctrl"},
	"ctrl+Return":  {"-M", "ctrl", "-k", "Return", "-m", "ctrl"},
	"alt+F4":       {"-M", "alt", "-k", "F4", "-m", "alt"},
	"alt+Tab":      {"-M", "alt", "-k", "Tab", "-m", "alt"},
	"super":        {"-k", "super_L"},
	"Print":        {"-k", "Print"},
	"F1":           {"-k", "F1"}, "F2": {"-k", "F2"}, "F3": {"-k", "F3"},
	"F4": {"-k", "F4"}, "F5": {"-k", "F5"}, "F6": {"-k", "F6"},
	"F7": {"-k", "F7"}, "F8": {"-k", "F8"}, "F9": {"-k", "F9"},
	"F10": {"-k", "F10"}, "F11": {"-k", "F11"}, "F12": {"-k", "F12"},
}

// KeyPress manda una tecla de la whitelist.
func KeyPress(key string) string {
	args, ok := keyCommands[key]
	if !ok {
		return "tecla no permitida: " + key
	}
	result := wtype(args)
	if strings.Contains(result, UnsupportedMsg) {
		return UinputKey(key)
	}
	return result
}

// TypeText escribe texto libre (máximo 2000 caracteres).
func TypeText(text string) string {
	if text == "" {
		return "texto vacío"
	}
	if py.Len(text) > 2000 {
		return "texto demasiado largo (max 2000 chars)"
	}
	result := wtype([]string{text})
	if strings.Contains(result, UnsupportedMsg) {
		return uinputText(text)
	}
	return result
}
