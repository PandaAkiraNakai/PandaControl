// Package system es el port de panda_system.py: red, VPS, Steam, mini
// terminal, memorias/pedidos, Docker, acciones de poder, desbloqueo, apps e
// íconos.
package system

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"apppanda/internal/config"
	"apppanda/internal/core"
	"apppanda/internal/metrics"
	"apppanda/internal/py"
	"apppanda/internal/pyjson"
)

func indexOf(list []string, s string) int {
	for i, v := range list {
		if v == s {
			return i
		}
	}
	return -1
}

// after devuelve el elemento que sigue a key en parts (o def). Si key es el
// último, Python lanzaría IndexError; acá se devuelve def.
func after(parts []string, key, def string) string {
	if i := indexOf(parts, key); i >= 0 {
		if i+1 < len(parts) {
			return parts[i+1]
		}
		py.Raise("list index out of range")
	}
	return def
}

// ─── Red ─────────────────────────────────────────────────────────────────────

// LanNeighbors es `ip -4 neigh show` parseado.
func LanNeighbors() []*pyjson.Obj {
	out := core.Run([]string{"ip", "-4", "neigh", "show"}, 5*time.Second, nil)
	rows := []*pyjson.Obj{}
	for _, line := range py.Splitlines(py.Strip(out)) {
		parts := py.Split(line)
		if len(parts) < 4 {
			continue
		}
		rows = append(rows, pyjson.New(
			"ip", parts[0],
			"mac", after(parts, "lladdr", ""),
			"dev", after(parts, "dev", "?"),
			"state", parts[len(parts)-1],
		))
	}
	return rows
}

// DefaultGateway es la IP del gateway por defecto ("" si no hay).
func DefaultGateway() string {
	lines := py.Splitlines(py.Strip(core.Run([]string{"ip", "route", "show", "default"}, 3*time.Second, nil)))
	if len(lines) == 0 {
		return ""
	}
	return after(py.Split(lines[0]), "via", "")
}

// ─── VPS ─────────────────────────────────────────────────────────────────────

// DefaultVPSSummary es el resumen por defecto que se corre por SSH.
const DefaultVPSSummary = "echo '== uptime ==' && uptime && " +
	"echo '== disk /  ==' && df -hT / | tail -1 && " +
	"echo '== mem    ==' && free -h | sed -n '1,2p' && " +
	"echo '== docker ==' && (docker ps --format '{{.Names}}\\t{{.Status}}' 2>/dev/null | head -10 || echo 'sin docker')"

// VPSStatus corre el resumen en el VPS por SSH (BatchMode).
func VPSStatus(cfg *config.Map, alias string) (string, any) {
	spec := cfg.Sub("vps").Sub("hosts").Sub(alias)
	if spec == nil {
		return "", fmt.Sprintf("VPS '%s' no configurado", alias)
	}
	sshAlias := spec.String("ssh_alias", "")
	if sshAlias == "" {
		sshAlias = alias
	}
	cmd := spec.String("summary_cmd", "")
	if cmd == "" {
		cmd = DefaultVPSSummary
	}
	out := core.Run([]string{"ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5",
		sshAlias, "bash", "-lc", cmd}, 20*time.Second, nil)
	return out, nil
}

// ─── Mini terminal ───────────────────────────────────────────────────────────

// TerminalRun ejecuta `bash -lc cmd` si [terminal].enabled.
func TerminalRun(cfg *config.Map, cmd string) *pyjson.Obj {
	t := cfg.Sub("terminal")
	if !t.Bool("enabled", false) {
		return pyjson.New("error", "terminal deshabilitada ([terminal].enabled=true)", "exit", -1)
	}
	cmd = py.Strip(cmd)
	if cmd == "" {
		return pyjson.New("error", "comando vacío", "exit", -1)
	}
	timeout := t.Int("timeout_s", 20)
	maxChars := t.Int("max_output_kb", 64) * 1024
	env := core.BaseEnv("XDG_RUNTIME_DIR", core.RuntimeDir(), "LC_ALL", "C.UTF-8")
	r := core.Exec([]string{"bash", "-lc", cmd}, time.Duration(timeout)*time.Second, core.Opts{Env: env})
	if r.Timeout {
		return pyjson.New("error", fmt.Sprintf("timeout (%ds)", timeout), "exit", -1)
	}
	if r.NotFound || r.Err != nil {
		py.Raise("[Errno 2] No such file or directory: 'bash'")
	}
	truncated := py.Len(r.Stdout) > maxChars || py.Len(r.Stderr) > maxChars
	return pyjson.New(
		"stdout", py.Trunc(r.Stdout, maxChars),
		"stderr", py.Trunc(r.Stderr, maxChars),
		"exit", r.RC,
		"truncated", truncated,
	)
}

// ─── Memorias y pedidos (solo lectura) ───────────────────────────────────────

func memDBPath(cfg *config.Map) string {
	return core.ExpandUser(cfg.Sub("memorias").String("db_path", "~/.local/share/mem/memory.db"))
}

func queryRO(db string, q string) ([]map[string]any, error) {
	conn, err := metrics.OpenReadOnly(db)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	rows, err := conn.Query(q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	var out []map[string]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := map[string]any{}
		for i, c := range cols {
			m[c] = metrics.ScanValue(vals[i])
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// sqliteErr imita el texto de sqlite3.Error de Python (sin el prefijo del
// driver de Go).
func sqliteErr(err error) string {
	msg := err.Error()
	if i := strings.Index(msg, ": "); i >= 0 && strings.HasPrefix(msg, "SQL logic error") {
		msg = msg[i+2:]
	}
	if j := strings.LastIndex(msg, " ("); j > 0 && strings.HasSuffix(msg, ")") {
		msg = msg[:j]
	}
	return msg
}

func orEmpty(v any) any {
	if !py.Truthy(v) || v == int64(0) {
		return ""
	}
	return v
}

// MemoriasList lee la tabla memorias de la base de `mem`.
func MemoriasList(cfg *config.Map, includeInactive bool) *pyjson.Obj {
	if !cfg.Sub("memorias").Bool("enabled", true) {
		return pyjson.New("enabled", false, "total", 0, "memorias", []any{})
	}
	db := memDBPath(cfg)
	if !core.Exists(db) {
		return pyjson.New("enabled", true, "error", "base no encontrada: "+db, "total", 0, "memorias", []any{})
	}
	where := "WHERE activo = 1"
	if includeInactive {
		where = ""
	}
	rows, err := queryRO(db, `SELECT id, tipo, nombre, resumen, contenido, tags,
                           activo, creado, actualizado, dispositivo
                    FROM memorias `+where+`
                    ORDER BY activo DESC, actualizado DESC`)
	if err != nil {
		return pyjson.New("enabled", true, "error", "sqlite: "+sqliteErr(err), "total", 0, "memorias", []any{})
	}
	mems := []*pyjson.Obj{}
	for _, r := range rows {
		mems = append(mems, pyjson.New(
			"id", r["id"], "tipo", r["tipo"], "nombre", r["nombre"],
			"resumen", r["resumen"], "contenido", r["contenido"],
			"tags", orEmpty(r["tags"]), "activo", r["activo"],
			"creado", r["creado"], "actualizado", r["actualizado"],
			"dispositivo", r["dispositivo"],
		))
	}
	return pyjson.New("enabled", true, "total", len(mems), "memorias", mems)
}

// PedidosList lee la tabla pedidos de la base de `mem`.
func PedidosList(cfg *config.Map, includeDone bool) *pyjson.Obj {
	db := memDBPath(cfg)
	if !core.Exists(db) {
		return pyjson.New("error", "base no encontrada: "+db, "total", 0, "pedidos", []any{})
	}
	where := "WHERE estado IN ('pendiente', 'en_progreso')"
	if includeDone {
		where = ""
	}
	rows, err := queryRO(db, `SELECT id, titulo, detalle, estado, prioridad, vence,
                           notas, creado, actualizado, completado
                    FROM pedidos `+where+`
                    ORDER BY
                        CASE estado WHEN 'en_progreso' THEN 0 WHEN 'pendiente' THEN 1
                                    WHEN 'hecho' THEN 2 ELSE 3 END,
                        CASE prioridad WHEN 'urgente' THEN 0 WHEN 'alta' THEN 1
                                       WHEN 'normal' THEN 2 ELSE 3 END,
                        (vence IS NULL), vence ASC`)
	if err != nil {
		return pyjson.New("error", "sqlite: "+sqliteErr(err), "total", 0, "pedidos", []any{})
	}
	pedidos := []*pyjson.Obj{}
	for _, r := range rows {
		pedidos = append(pedidos, pyjson.New(
			"id", r["id"], "titulo", r["titulo"], "detalle", orEmpty(r["detalle"]),
			"estado", r["estado"], "prioridad", r["prioridad"], "vence", orEmpty(r["vence"]),
			"notas", orEmpty(r["notas"]), "creado", r["creado"], "actualizado", r["actualizado"],
			"completado", orEmpty(r["completado"]),
		))
	}
	return pyjson.New("total", len(pedidos), "pedidos", pedidos)
}

// ─── Docker ──────────────────────────────────────────────────────────────────

var dockerNameRe = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,128}$`)

func dockerEnabled(cfg *config.Map) bool { return cfg.Sub("docker").Bool("enabled", true) }

// DockerList lista todos los contenedores (corriendo primero, luego nombre).
func DockerList(cfg *config.Map) *pyjson.Obj {
	if !dockerEnabled(cfg) {
		return pyjson.New("enabled", false, "total", 0, "containers", []any{})
	}
	out := core.Run([]string{"docker", "ps", "-a", "--format", "{{json .}}"}, 10*time.Second, nil)
	if strings.HasPrefix(out, "<") {
		return pyjson.New("enabled", true, "error", out, "total", 0, "containers", []any{})
	}
	containers := []*pyjson.Obj{}
	for _, line := range py.Splitlines(out) {
		line = py.Strip(line)
		if line == "" {
			continue
		}
		v, err := pyjson.Decode([]byte(line))
		j, ok := v.(*pyjson.Obj)
		if err != nil || !ok {
			if err != nil {
				continue
			}
			py.Raise("'%s' object has no attribute 'get'", py.TypeName(v))
		}
		str := func(k string) any {
			x, has := j.Get(k)
			if !has {
				return ""
			}
			return x
		}
		id, _ := j.Get("ID")
		ids, _ := id.(string)
		containers = append(containers, pyjson.New(
			"id", py.Trunc(ids, 12),
			"name", str("Names"),
			"image", str("Image"),
			"state", str("State"),
			"status", str("Status"),
			"ports", str("Ports"),
		))
	}
	key := func(c *pyjson.Obj) (bool, string) {
		st, _ := c.Get("state")
		nm, _ := c.Get("name")
		ns, _ := nm.(string)
		return st != "running", strings.ToLower(ns)
	}
	sort.SliceStable(containers, func(a, b int) bool {
		ra, na := key(containers[a])
		rb, nb := key(containers[b])
		if ra != rb {
			return !ra
		}
		return na < nb
	})
	return pyjson.New("enabled", true, "total", len(containers), "containers", containers)
}

// DockerLogs devuelve las últimas n líneas del log de un contenedor.
func DockerLogs(cfg *config.Map, name string, n int) *pyjson.Obj {
	if !dockerEnabled(cfg) {
		return pyjson.New("error", "docker deshabilitado", "lines", []any{})
	}
	if !dockerNameRe.MatchString(name) {
		return pyjson.New("error", "nombre de contenedor inválido", "lines", []any{})
	}
	if n > 1000 {
		n = 1000
	}
	if n < 1 {
		n = 1
	}
	out := core.Run([]string{"docker", "logs", "--tail", strconv.Itoa(n), name}, 15*time.Second, nil)
	lines := py.Splitlines(out)
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return pyjson.New("name", name, "lines", lines)
}

// DockerAction hace start/stop/restart de un contenedor.
func DockerAction(cfg *config.Map, name, action string) string {
	if !dockerEnabled(cfg) {
		return "docker deshabilitado"
	}
	if action != "start" && action != "stop" && action != "restart" {
		return "acción inválida: " + action
	}
	if !dockerNameRe.MatchString(name) {
		return "nombre de contenedor inválido"
	}
	out := py.Strip(core.Run([]string{"docker", action, name}, 30*time.Second, nil))
	if strings.HasPrefix(out, "<") || strings.HasPrefix(strings.ToLower(out), "error") {
		if out == "" {
			return "error"
		}
		return out
	}
	return "ok"
}

// ─── Acciones de poder ───────────────────────────────────────────────────────

var powerCmds = map[string][]string{
	"off":     {"systemctl", "poweroff"},
	"reboot":  {"systemctl", "reboot"},
	"suspend": {"systemctl", "suspend"},
	"lock":    {"loginctl", "lock-sessions"},
}

// procResult traduce un Result a "ok" o al texto del error.
func procResult(r core.Result) string {
	if r.RC == 0 {
		return "ok"
	}
	if s := py.Strip(firstNonEmpty(r.Stderr, r.Stdout)); s != "" {
		return s
	}
	return fmt.Sprintf("exit %d", r.RC)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// ExecutePower ejecuta off/reboot/suspend/lock/unlock.
func ExecutePower(action string) string {
	if action == "unlock" {
		return ExecuteUnlock()
	}
	cmd, ok := powerCmds[action]
	if !ok {
		return "acción desconocida: " + action
	}
	r := core.Exec(cmd, 10*time.Second, core.Opts{})
	switch {
	case r.Timeout:
		return "timeout"
	case r.NotFound, r.Err != nil:
		return cmd[0] + " no encontrado"
	}
	return procResult(r)
}

// ─── Desbloqueo ──────────────────────────────────────────────────────────────

// UnlockUnit es la unidad oneshot que inicia sesión desde el greeter.
const UnlockUnit = "apppanda-desbloqueo.service"

// UnlockExitMessages traduce los códigos de salida de apppanda-desbloqueo.
var UnlockExitMessages = map[int]string{
	10: "ya había una sesión gráfica activa",
	11: "no se encontró la pantalla de inicio de sesión de plasmalogin",
	12: "plasmalogin rechazó la contraseña (revisa [sudo_app].password_file)",
	13: "plasmalogin no respondió",
	14: "falta la contraseña en [sudo_app].password_file",
	15: "configuración [desbloqueo] inválida",
}

// Session es una sesión gráfica de logind.
type Session struct {
	ID     string
	Type   string
	Active bool
	Locked bool
}

func currentUser() string {
	if u, err := user.LookupId(strconv.Itoa(os.Getuid())); err == nil {
		return u.Username
	}
	return ""
}

// GraphicalSession devuelve la sesión gráfica del usuario (la activa si hay).
func GraphicalSession() *Session {
	me := currentUser()
	var found *Session
	for _, sid := range metrics.SortedKeys(metrics.ListSessions()) {
		out := core.Run([]string{"loginctl", "show-session", sid, "-p", "Name", "-p", "Type",
			"-p", "Class", "-p", "State", "-p", "Active", "-p", "LockedHint"}, 10*time.Second, nil)
		props := map[string]string{}
		for _, l := range py.Splitlines(out) {
			if k, v, ok := strings.Cut(l, "="); ok {
				props[k] = v
			}
		}
		if props["Name"] != me || props["Class"] != "user" ||
			(props["Type"] != "wayland" && props["Type"] != "x11") || props["State"] == "closing" {
			continue
		}
		s := &Session{ID: sid, Type: props["Type"], Active: props["Active"] == "yes",
			Locked: props["LockedHint"] == "yes"}
		if s.Active {
			return s
		}
		if found == nil {
			found = s
		}
	}
	return found
}

// SessionState: login | locked | unlocked.
func SessionState() *pyjson.Obj {
	s := GraphicalSession()
	if s == nil || !s.Active {
		var sid any
		if s != nil {
			sid = s.ID
		}
		return pyjson.New("state", "login", "session", sid, "type", nil)
	}
	state := "unlocked"
	if s.Locked {
		state = "locked"
	}
	return pyjson.New("state", state, "session", s.ID, "type", s.Type)
}

// ExecuteUnlock desbloquea la sesión o inicia sesión desde el greeter.
func ExecuteUnlock() string {
	s := GraphicalSession()
	if s != nil && s.Active {
		if !s.Locked {
			return "ok"
		}
		if out := py.Strip(core.Run([]string{"loginctl", "unlock-session", s.ID}, 10*time.Second, nil)); out != "" {
			return out
		}
		for i := 0; i < 20; i++ {
			time.Sleep(250 * time.Millisecond)
			cur := GraphicalSession()
			if cur == nil || !cur.Locked {
				return "ok"
			}
		}
		return "la sesión sigue bloqueada"
	}
	r := core.Exec([]string{"systemctl", "start", UnlockUnit}, 40*time.Second, core.Opts{})
	if r.Timeout {
		return "timeout"
	}
	if r.NotFound || r.Err != nil {
		py.Raise("[Errno 2] No such file or directory: 'systemctl'")
	}
	if r.RC != 0 {
		status := py.Strip(core.Run([]string{"systemctl", "show", "-p", "ExecMainStatus", "--value",
			UnlockUnit}, 10*time.Second, nil))
		if py.IsDigit(status) {
			if n, ok := py.ParseInt(status); ok {
				if msg, ok := UnlockExitMessages[n]; ok {
					return msg
				}
			}
		}
		return procResult(r)
	}
	for i := 0; i < 40; i++ {
		if cur := GraphicalSession(); cur != nil && cur.Active {
			return "ok"
		}
		time.Sleep(500 * time.Millisecond)
	}
	return "login aceptado, pero la sesión gráfica todavía no aparece"
}

// ExecuteKill manda SIGTERM a un PID.
func ExecuteKill(pid string) string {
	if !py.IsDigit(pid) {
		return "pid inválido: " + pid
	}
	r := core.Exec([]string{"kill", "-TERM", pid}, 5*time.Second, core.Opts{})
	if r.Timeout {
		return "timeout"
	}
	if r.NotFound || r.Err != nil {
		py.Raise("[Errno 2] No such file or directory: 'kill'")
	}
	return procResult(r)
}

// ExecuteSvc hace start/stop/restart de una unidad de services.manageable.
func ExecuteSvc(svc, action string, cfg *config.Map) string {
	if action != "start" && action != "stop" && action != "restart" {
		return "acción desconocida: " + action
	}
	allowed := map[string]bool{}
	for _, s := range cfg.Sub("services").Strings("manageable", nil) {
		allowed[s] = true
	}
	simple, _, _ := strings.Cut(svc, ".")
	if !allowed[svc] && !allowed[simple] {
		return fmt.Sprintf("unit '%s' no está en services.manageable", svc)
	}
	unit := svc
	if !strings.Contains(svc, ".") {
		unit = svc + ".service"
	}
	r := core.Exec([]string{"systemctl", action, unit}, 15*time.Second, core.Opts{})
	if r.Timeout {
		return "timeout"
	}
	if r.NotFound || r.Err != nil {
		py.Raise("[Errno 2] No such file or directory: 'systemctl'")
	}
	return procResult(r)
}

// SystemdRunUser lanza cmd como unidad transitoria del usuario (hereda la
// sesión gráfica) y devuelve "ok" o el error.
func SystemdRunUser(cmd []string) string {
	env := core.BaseEnv("XDG_RUNTIME_DIR", core.RuntimeDir(), "LC_ALL", "C")
	full := append([]string{"systemd-run", "--user", "--collect", "--quiet", "--"}, cmd...)
	r := core.Exec(full, 10*time.Second, core.Opts{Env: env})
	switch {
	case r.Timeout:
		return "timeout esperando a systemd-run"
	case r.NotFound, r.Err != nil:
		return "systemd-run no encontrado"
	}
	return procResult(r)
}

// ExecuteApp lanza una app de [apps.X].
func ExecuteApp(name string, cfg *config.Map) string {
	spec := cfg.Sub("apps").Sub(name)
	if spec == nil {
		return fmt.Sprintf("app '%s' no configurada", name)
	}
	raw := spec.List("cmd")
	if len(raw) == 0 {
		return fmt.Sprintf("app '%s' sin cmd válido", name)
	}
	cmd := make([]string, len(raw))
	for i, a := range raw {
		s, ok := a.(string)
		if !ok {
			s = fmt.Sprint(a)
		}
		cmd[i] = s
	}
	return SystemdRunUser(cmd)
}

// ExecuteApplyUpdates arranca pacman-update.service sin esperar a que termine:
// es un oneshot que puede tardar varios minutos, y sin --no-block systemctl
// se quedaba esperándolo hasta que esta llamada vencía con "timeout".
func ExecuteApplyUpdates() string {
	r := core.Exec([]string{"systemctl", "start", "--no-block", "pacman-update.service"}, 10*time.Second, core.Opts{})
	if r.Timeout {
		return "timeout"
	}
	if r.NotFound || r.Err != nil {
		py.Raise("[Errno 2] No such file or directory: 'systemctl'")
	}
	if r.RC == 0 {
		return "started"
	}
	return procResult(r)
}

// ─── Íconos de apps ──────────────────────────────────────────────────────────

const iconPx = 128

var (
	iconMu    sync.Mutex
	iconCache = map[string][]byte{}
	iconSeen  = map[string]bool{}
	sizeDirRe = regexp.MustCompile(`^(\d+)x\d+(?:@\d+)?$`)
)

func desktopIcon(desktopID string) string {
	for _, base := range []string{filepath.Join(core.Home(), ".local/share/applications"), "/usr/share/applications"} {
		data, err := os.ReadFile(filepath.Join(base, desktopID))
		if err != nil {
			continue
		}
		for _, line := range py.Splitlines(strings.ToValidUTF8(string(data), "�")) {
			if strings.HasPrefix(line, "Icon=") {
				return py.Strip(line[5:])
			}
		}
	}
	return ""
}

func gtkIconTheme() string {
	data, err := os.ReadFile(filepath.Join(core.Home(), ".config/gtk-3.0/settings.ini"))
	if err == nil {
		for _, line := range py.Splitlines(string(data)) {
			k, _, v := py.Partition(line, "=")
			if py.Strip(k) == "gtk-icon-theme-name" && py.Strip(v) != "" {
				return py.Strip(v)
			}
		}
	}
	return "hicolor"
}

func iconSizeRank(p string) int {
	for _, part := range strings.Split(p, "/") {
		if part == "scalable" {
			return 0
		}
		if m := sizeDirRe.FindStringSubmatch(part); m != nil {
			n, _ := strconv.Atoi(m[1])
			d := n - iconPx
			if d < 0 {
				d = -d
			}
			return 1 + d
		}
	}
	return 999
}

func findIconFile(name string) string {
	if strings.HasPrefix(name, "/") {
		if core.IsFile(name) {
			return name
		}
		return ""
	}
	themes := []string{gtkIconTheme()}
	if strings.HasSuffix(themes[0], "-Dark") || strings.HasSuffix(themes[0], "-Light") {
		themes = append(themes, themes[0][:strings.LastIndex(themes[0], "-")])
	}
	themes = append(themes, "breeze-dark", "breeze", "Adwaita", "hicolor")
	roots := []string{filepath.Join(core.Home(), ".local/share/icons"), "/usr/share/icons"}
	seen := map[string]bool{}
	for _, theme := range themes {
		if seen[theme] {
			continue
		}
		seen[theme] = true
		var dirs []string
		for _, root := range roots {
			if d := filepath.Join(root, theme); core.IsDir(d) {
				dirs = append(dirs, d)
			}
		}
		var found []string
		for _, d := range dirs {
			for _, pat := range []string{"*/apps", "apps/*"} {
				for _, ext := range []string{"svg", "png"} {
					m, _ := filepath.Glob(filepath.Join(d, pat, name+"."+ext))
					found = append(found, m...)
				}
			}
		}
		if len(found) > 0 {
			best := found[0]
			for _, p := range found[1:] {
				if iconSizeRank(p) < iconSizeRank(best) {
					best = p
				}
			}
			return best
		}
	}
	for _, ext := range []string{"svg", "png"} {
		if p := filepath.Join("/usr/share/pixmaps", name+"."+ext); core.IsFile(p) {
			return p
		}
	}
	return ""
}

func appIconName(spec *config.Map) string {
	if s, ok := spec.Value("icon").(string); ok && py.Strip(s) != "" {
		return py.Strip(s)
	}
	for _, a := range spec.List("cmd") {
		if s, ok := a.(string); ok && strings.HasSuffix(s, ".desktop") {
			return desktopIcon(filepath.Base(s))
		}
	}
	return ""
}

// AppIconPNG devuelve el PNG (128 px) del ícono de [apps.name] o nil.
func AppIconPNG(name string, cfg *config.Map) []byte {
	spec := cfg.Sub("apps").Sub(name)
	if spec == nil {
		return nil
	}
	iconMu.Lock()
	if iconSeen[name] {
		data := iconCache[name]
		iconMu.Unlock()
		return data
	}
	iconMu.Unlock()
	var data []byte
	icon := appIconName(spec)
	path := ""
	if icon != "" {
		path = findIconFile(icon)
	}
	if path != "" {
		if strings.HasSuffix(path, ".svg") {
			r := core.Exec([]string{"rsvg-convert", "-w", strconv.Itoa(iconPx), "-h", strconv.Itoa(iconPx),
				"--keep-aspect-ratio", path}, 10*time.Second, core.Opts{Binary: true})
			if r.Started() && r.RC == 0 && r.Stdout != "" {
				data = []byte(r.Stdout)
			}
		} else if st, err := os.Stat(path); err == nil && st.Size() <= 2*1024*1024 {
			if b, err := os.ReadFile(path); err == nil {
				data = b
			}
		}
	}
	iconMu.Lock()
	iconCache[name] = data
	iconSeen[name] = true
	iconMu.Unlock()
	return data
}
