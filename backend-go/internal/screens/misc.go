package screens

import (
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode"

	"apppanda/internal/config"
	"apppanda/internal/core"
	"apppanda/internal/py"
	"apppanda/internal/pyjson"
	"apppanda/internal/system"
)

// ─── Wake-on-LAN ─────────────────────────────────────────────────────────────

var (
	macRe    = regexp.MustCompile(`^[0-9A-Fa-f]{2}([:.\-]?[0-9A-Fa-f]{2}){5}$`)
	nonHexRe = regexp.MustCompile(`[^0-9A-Fa-f]`)
)

// ipv4Broadcasts devuelve el broadcast dirigido de cada red IPv4 con salida
// real (sin docker/tailscale).
func ipv4Broadcasts() []string {
	out := core.Run([]string{"ip", "-4", "-o", "addr", "show", "scope", "global"}, 3*time.Second, nil)
	res := []string{}
	for _, line := range py.Splitlines(out) {
		parts := py.Split(line)
		if len(parts) < 4 {
			continue
		}
		skip := false
		for _, p := range []string{"docker", "br-", "veth", "tailscale", "virbr"} {
			if strings.HasPrefix(parts[1], p) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		for i, p := range parts {
			if p == "brd" {
				if i+1 < len(parts) {
					res = append(res, parts[i+1])
				}
				break
			}
		}
	}
	return res
}

// magicPacket arma el paquete WoL: 6×0xFF + 16 repeticiones de la MAC.
func magicPacket(mac string) []byte {
	raw, _ := hex.DecodeString(nonHexRe.ReplaceAllString(mac, ""))
	packet := make([]byte, 0, 6+16*len(raw))
	for i := 0; i < 6; i++ {
		packet = append(packet, 0xff)
	}
	for i := 0; i < 16; i++ {
		packet = append(packet, raw...)
	}
	return packet
}

// strerror aproxima e.strerror de Python (primera letra en mayúscula).
func strerror(err error) string {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		s := errno.Error()
		if s != "" {
			r := []rune(s)
			r[0] = unicode.ToUpper(r[0])
			return string(r)
		}
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return dnsErr.Err
	}
	return err.Error()
}

// WolSend manda el magic packet desde la LAN de este PC (sirve de relay para
// encender a otro que está apagado). target es una MAC o un alias de
// [net.wake]. Sin binarios externos: UDP broadcast a los puertos 9 y 7.
func WolSend(target string, cfg *config.Map, broadcast string) string {
	mapping := cfg.Sub("net").Sub("wake")
	mac := target
	if v, ok := mapping.Get(target); ok {
		mac = py.Str(v)
	}
	mac = py.Strip(mac)
	if !macRe.MatchString(mac) {
		return "MAC inválida o alias no mapeado: " + target
	}
	packet := magicPacket(mac)
	var dests []string
	if b := py.Strip(broadcast); b != "" {
		dests = append(dests, b)
	}
	dests = append(dests, ipv4Broadcasts()...)
	dests = append(dests, "255.255.255.255")

	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		py.Raise("%s", strerror(err))
	}
	defer conn.Close()
	if raw, err := conn.SyscallConn(); err == nil {
		raw.Control(func(fd uintptr) {
			syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_BROADCAST, 1)
		})
	}
	sent := 0
	var errs []string
	seen := map[string]bool{}
	for _, dest := range dests {
		if seen[dest] {
			continue
		}
		seen[dest] = true
		for _, port := range []int{9, 7} {
			addr, err := net.ResolveUDPAddr("udp4", net.JoinHostPort(dest, fmt.Sprint(port)))
			if err == nil {
				_, err = conn.WriteToUDP(packet, addr)
			}
			if err != nil {
				errs = append(errs, fmt.Sprintf("%s:%d %s", dest, port, strerror(err)))
				continue
			}
			sent++
		}
	}
	if sent > 0 {
		return "ok"
	}
	msg := strings.Join(errs, "; ")
	if msg == "" {
		msg = "no hay red IPv4 para mandar el paquete"
	}
	return py.Trunc(msg, 200)
}

// WolInfo lista las interfaces cableadas con su MAC (para configurar el
// encendido de este PC) y marca la que lleva la ruta por defecto.
func WolInfo() *pyjson.Obj {
	defaultDev := ""
	route := py.Split(core.Run([]string{"ip", "-4", "route", "show", "default"}, 3*time.Second, nil))
	for i, p := range route {
		if p == "dev" {
			if i+1 < len(route) {
				defaultDev = route[i+1]
			}
			break
		}
	}
	type iface struct {
		obj           *pyjson.Obj
		name          string
		up, isDefault bool
	}
	var ifaces []iface
	entries, _ := os.ReadDir("/sys/class/net")
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	for _, dev := range names {
		base := filepath.Join("/sys/class/net", dev)
		if !core.Exists(filepath.Join(base, "device")) || core.Exists(filepath.Join(base, "wireless")) {
			continue // solo cableadas reales: WoL por wifi casi nunca funciona
		}
		mac, err1 := os.ReadFile(filepath.Join(base, "address"))
		oper, err2 := os.ReadFile(filepath.Join(base, "operstate"))
		if err1 != nil || err2 != nil {
			continue
		}
		up := py.Strip(string(oper)) == "up"
		ifaces = append(ifaces, iface{
			obj: pyjson.New("name", dev, "mac", py.Strip(string(mac)), "up", up,
				"default", dev == defaultDev),
			name: dev, up: up, isDefault: dev == defaultDev,
		})
	}
	sort.SliceStable(ifaces, func(i, j int) bool {
		a, b := ifaces[i], ifaces[j]
		if a.isDefault != b.isDefault {
			return a.isDefault
		}
		if a.up != b.up {
			return a.up
		}
		return a.name < b.name
	})
	list := make([]*pyjson.Obj, len(ifaces))
	for i, f := range ifaces {
		list[i] = f.obj
	}
	return pyjson.New("interfaces", list, "broadcasts", ipv4Broadcasts())
}

// ─── Steam ───────────────────────────────────────────────────────────────────

// SteamLaunch lanza un juego por su appid (`steam steam://rungameid/<id>` en
// una unidad transitoria del usuario).
func SteamLaunch(appid string, cfg *config.Map) string {
	// Los appid de Steam son siempre numéricos: un valor raro daría un
	// "steam://rungameid/<basura>" roto en vez de un error claro.
	if !py.IsDigit(appid) {
		return "appid inválido"
	}
	cmd := []string{"steam", "steam://rungameid/" + appid}
	env := core.BaseEnv("XDG_RUNTIME_DIR", core.RuntimeDir(), "LC_ALL", "C")
	full := append([]string{"systemd-run", "--user", "--collect", "--quiet", "--"}, cmd...)
	r := core.Exec(full, 10*time.Second, core.Opts{Env: env})
	switch {
	case r.Timeout:
		return "timeout esperando a systemd-run"
	case r.NotFound, r.Err != nil:
		return "systemd-run no encontrado"
	}
	if r.RC == 0 {
		return "ok"
	}
	msg := r.Stderr
	if msg == "" {
		msg = r.Stdout
	}
	if msg = py.Strip(msg); msg == "" {
		msg = fmt.Sprintf("exit %d", r.RC)
	}
	return msg
}

var runningAppIDRe = regexp.MustCompile(`"RunningAppID"\s+"(\d+)"`)

// SteamRunning devuelve el juego de Steam que corre ahora ({appid, name}),
// leyendo RunningAppID del registry.vdf, o nil si no hay ninguno.
func SteamRunning(cfg *config.Map) *pyjson.Obj {
	home := core.Home()
	candidates := []string{
		filepath.Join(home, ".steam/registry.vdf"),
		filepath.Join(home, ".steam/steam/registry.vdf"),
	}
	appid := ""
	for _, reg := range candidates {
		if !core.Exists(reg) {
			continue
		}
		data, err := os.ReadFile(reg)
		if err != nil {
			continue
		}
		if m := runningAppIDRe.FindStringSubmatch(strings.ToValidUTF8(string(data), "")); m != nil {
			appid = m[1]
			break
		}
	}
	if appid == "" || appid == "0" {
		return nil
	}
	name := ""
	for _, g := range system.SteamGames(cfg) {
		// Un juego que no es de Steam figura en RunningAppID con su id
		// corto, no con el de 64 bits con que se lanza.
		id, _ := g.Get("appid")
		short, _ := g.Get("shortcut_id")
		if id == appid || short == appid {
			n, _ := g.Get("name")
			name, _ = n.(string)
			break
		}
	}
	if name == "" {
		name = "AppID " + appid
	}
	return pyjson.New("appid", appid, "name", name)
}

// SteamClose cierra el juego en curso: SIGTERM a los procesos cuyo cmdline
// contiene `AppId=<appid>` (el reaper de SteamLaunch y sus hijos directos).
func SteamClose(cfg *config.Map) string {
	running := SteamRunning(cfg)
	if running == nil {
		return "no hay juego corriendo"
	}
	appidV, _ := running.Get("appid")
	appid := appidV.(string)
	needle := []byte("AppId=" + appid)
	killed := 0
	entries, _ := os.ReadDir("/proc")
	for _, e := range entries {
		name := e.Name()
		if name == "" || name[0] < '0' || name[0] > '9' {
			continue
		}
		cmdline, err := os.ReadFile(filepath.Join("/proc", name, "cmdline"))
		if err != nil || !containsBytes(cmdline, needle) {
			continue
		}
		pid, ok := py.ParseInt(name)
		if !ok {
			continue
		}
		if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
			continue
		}
		killed++
	}
	if killed == 0 {
		return "no encontré proceso para AppID " + appid
	}
	return "ok"
}

func containsBytes(haystack, needle []byte) bool {
	return strings.Contains(string(haystack), string(needle))
}

// ─── Escenas (presets de monitores + audio) ──────────────────────────────────

// ScenesList lista las escenas configuradas ({name, label}).
func ScenesList(cfg *config.Map) []*pyjson.Obj {
	scenes := cfg.Sub("scenes")
	out := []*pyjson.Obj{}
	for _, name := range scenes.Keys() {
		spec, ok := scenes.Value(name).(*config.Map)
		if !ok {
			continue
		}
		label, has := spec.Get("label")
		if !has {
			label = name
		}
		out = append(out, pyjson.New("name", name, "label", label))
	}
	return out
}

func sceneList(spec *config.Map, k string) []string {
	out := []string{}
	for _, v := range spec.List(k) {
		out = append(out, py.Str(v))
	}
	return out
}

// SceneApply aplica una escena: apaga/enciende outputs, fija el foco y el
// sink de audio. Devuelve 'ok' o los errores juntos.
func SceneApply(cfg *config.Map, name string) string {
	spec, ok := cfg.Sub("scenes").Value(name).(*config.Map)
	if !ok {
		return fmt.Sprintf("escena '%s' no configurada", name)
	}
	var errs []string
	// Apagar primero (por si se libera una salida), luego encender.
	for _, o := range sceneList(spec, "outputs_off") {
		if r := ScreenSetOutput(o, false); r != "ok" {
			errs = append(errs, fmt.Sprintf("off %s: %s", o, r))
		}
	}
	for _, o := range sceneList(spec, "outputs_on") {
		if r := ScreenSetOutput(o, true); r != "ok" {
			errs = append(errs, fmt.Sprintf("on %s: %s", o, r))
		}
	}
	if focusV, _ := spec.Get("focus"); py.Truthy(focusV) {
		focus := py.Str(focusV)
		// "Fijar" un monitor: en niri, KDE Plasma y Hyprland es una acción del
		// compositor; en COSMIC se traduce a llevar el cursor ahí.
		switch comp := ActiveCompositor(); comp {
		case "niri":
			rc, _, stderr := niriRun([]string{"action", "focus-monitor", focus}, 5*time.Second)
			if rc != 0 {
				detail := stderr
				if detail == "" {
					detail = py.Str(rc)
				}
				errs = append(errs, fmt.Sprintf("focus %s: %s", focus, detail))
			}
		case "hyprland":
			if r := hyprDispatch(fmt.Sprintf("hl.dsp.focus({ monitor = %s })", luaStr(focus))); r != "ok" {
				errs = append(errs, fmt.Sprintf("focus %s: %s", focus, r))
			}
		case "cosmic", "kde":
			var r string
			if comp == "cosmic" {
				r = cosmicFocusOutput(focus)
			} else {
				r = kdeFocusOutput(focus)
			}
			if r != "ok" {
				errs = append(errs, fmt.Sprintf("focus %s: %s", focus, r))
			}
		}
	}
	if sinkV, _ := spec.Get("sink"); py.Truthy(sinkV) {
		if r := AudioSetSink(py.Str(sinkV)); r != "ok" {
			errs = append(errs, "sink: "+r)
		}
	}
	if len(errs) > 0 {
		return py.Trunc(strings.Join(errs, "; "), 300)
	}
	return "ok"
}
