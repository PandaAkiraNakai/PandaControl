// Package config carga /etc/apppanda-backend/config.toml con los mismos
// valores por defecto que load_config() del backend Python.
//
// Las tablas se guardan como *Map, que conserva el orden en que aparecen en
// el TOML (igual que un dict de Python): el orden de [apps.*] es el orden en
// que la app dibuja la grilla, y lo mismo pasa con [scenes.*] y [vps.hosts.*].
package config

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"apppanda/internal/pyjson"
)

// DefaultPath es la ruta de la config; APPPANDA_CONFIG la reemplaza.
const DefaultPath = "/etc/apppanda-backend/config.toml"

// Path devuelve la ruta efectiva de la config.
func Path() string {
	if p := os.Getenv("APPPANDA_CONFIG"); p != "" {
		return p
	}
	return DefaultPath
}

// Map es una tabla TOML con orden de inserción.
type Map struct {
	keys []string
	m    map[string]any
}

// NewMap crea una tabla vacía.
func NewMap() *Map { return &Map{m: map[string]any{}} }

// OrderedPairs implementa pyjson.Ordered.
func (t *Map) OrderedPairs() []pyjson.KV {
	if t == nil {
		return nil
	}
	out := make([]pyjson.KV, 0, len(t.keys))
	for _, k := range t.keys {
		out = append(out, pyjson.KV{K: k, V: t.m[k]})
	}
	return out
}

// Keys devuelve las claves en orden.
func (t *Map) Keys() []string {
	if t == nil {
		return nil
	}
	return append([]string(nil), t.keys...)
}

// Get es dict.get(k) → (valor, existe).
func (t *Map) Get(k string) (any, bool) {
	if t == nil {
		return nil, false
	}
	v, ok := t.m[k]
	return v, ok
}

// Value devuelve el valor o nil.
func (t *Map) Value(k string) any {
	v, _ := t.Get(k)
	return v
}

// Set asigna una clave (al final si es nueva).
func (t *Map) Set(k string, v any) {
	if _, ok := t.m[k]; !ok {
		t.keys = append(t.keys, k)
	}
	t.m[k] = v
}

// SetDefault es dict.setdefault(k, v).
func (t *Map) SetDefault(k string, v any) any {
	if cur, ok := t.m[k]; ok {
		return cur
	}
	t.Set(k, v)
	return v
}

// Section devuelve la subtabla k (creándola vacía si falta: setdefault).
func (t *Map) Section(k string) *Map {
	if v, ok := t.m[k].(*Map); ok {
		return v
	}
	if _, ok := t.m[k]; ok {
		// Existe pero no es tabla: se devuelve una vacía sin pisarla.
		return NewMap()
	}
	nm := NewMap()
	t.Set(k, nm)
	return nm
}

// Sub devuelve la subtabla k sin crearla (nil si falta o no es tabla). Es el
// equivalente de (cfg.get(k) or {}).
func (t *Map) Sub(k string) *Map {
	if t == nil {
		return nil
	}
	v, _ := t.m[k].(*Map)
	return v
}

// Bool lee un booleano con la semántica de bool(cfg.get(k, def)).
func (t *Map) Bool(k string, def bool) bool {
	v, ok := t.Get(k)
	if !ok {
		return def
	}
	switch x := v.(type) {
	case bool:
		return x
	case int64:
		return x != 0
	case float64:
		return x != 0
	case string:
		return x != ""
	case nil:
		return false
	case []any:
		return len(x) > 0
	case *Map:
		return len(x.keys) > 0
	}
	return true
}

// Int lee un entero con la semántica de int(cfg.get(k, def)).
func (t *Map) Int(k string, def int) int {
	v, ok := t.Get(k)
	if !ok {
		return def
	}
	switch x := v.(type) {
	case int64:
		return int(x)
	case float64:
		return int(x)
	case bool:
		if x {
			return 1
		}
		return 0
	case string:
		var n int
		if _, err := fmt.Sscan(strings.TrimSpace(x), &n); err == nil {
			return n
		}
	}
	return def
}

// Float lee un real con la semántica de float(cfg.get(k, def)).
func (t *Map) Float(k string, def float64) float64 {
	v, ok := t.Get(k)
	if !ok {
		return def
	}
	switch x := v.(type) {
	case int64:
		return float64(x)
	case float64:
		return x
	case bool:
		if x {
			return 1
		}
		return 0
	case string:
		var f float64
		if _, err := fmt.Sscan(strings.TrimSpace(x), &f); err == nil {
			return f
		}
	}
	return def
}

// String lee un string (def si falta o no es string).
func (t *Map) String(k string, def string) string {
	v, ok := t.Get(k)
	if !ok {
		return def
	}
	if s, ok := v.(string); ok {
		return s
	}
	if v == nil {
		return def
	}
	return fmt.Sprint(v)
}

// Strings lee una lista de strings (los elementos que no son string se
// convierten con str()).
func (t *Map) Strings(k string, def []string) []string {
	v, ok := t.Get(k)
	if !ok {
		return def
	}
	list, ok := v.([]any)
	if !ok {
		return def
	}
	out := make([]string, 0, len(list))
	for _, e := range list {
		if s, ok := e.(string); ok {
			out = append(out, s)
		} else {
			out = append(out, fmt.Sprint(e))
		}
	}
	return out
}

// List devuelve la lista cruda (nil si falta o no es lista).
func (t *Map) List(k string) []any {
	v, _ := t.Get(k)
	l, _ := v.([]any)
	return l
}

// ─── Carga ───────────────────────────────────────────────────────────────────

// Load lee y parsea el TOML (sin valores por defecto).
func Load(path string) (*Map, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(string(data))
}

// Parse convierte texto TOML en un *Map ordenado.
func Parse(text string) (*Map, error) {
	var raw map[string]any
	md, err := toml.Decode(text, &raw)
	if err != nil {
		return nil, err
	}
	// Orden de aparición de cada clave, por ruta completa.
	order := map[string]int{}
	for i, k := range md.Keys() {
		order[k.String()] = i
	}
	return convertTable(raw, "", order), nil
}

func convertTable(raw map[string]any, prefix string, order map[string]int) *Map {
	t := NewMap()
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	// Orden de aparición en el archivo; las claves sin posición conocida
	// (no debería pasar) quedan al final en orden alfabético.
	pos := func(k string) int {
		full := toml.Key(append(splitKey(prefix), k)).String()
		if p, ok := order[full]; ok {
			return p
		}
		return 1 << 30
	}
	sortStable(keys, func(a, b string) bool {
		pa, pb := pos(a), pos(b)
		if pa != pb {
			return pa < pb
		}
		return a < b
	})
	for _, k := range keys {
		full := k
		if prefix != "" {
			full = prefix + "\x00" + k
		}
		t.Set(k, convertValue(raw[k], full, order))
	}
	return t
}

func splitKey(prefix string) []string {
	if prefix == "" {
		return nil
	}
	return strings.Split(prefix, "\x00")
}

func convertValue(v any, path string, order map[string]int) any {
	switch x := v.(type) {
	case map[string]any:
		return convertTable(x, path, order)
	case []map[string]any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = convertTable(e, path, order)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = convertValue(e, path, order)
		}
		return out
	case time.Time:
		// default=str de Python sobre datetime: "YYYY-MM-DD HH:MM:SS".
		return x.Format("2006-01-02 15:04:05")
	}
	return v
}

func sortStable(a []string, less func(x, y string) bool) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && less(a[j], a[j-1]); j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

// ─── Valores por defecto (load_config) ───────────────────────────────────────

// DefaultAlerts replica DEFAULT_ALERTS (en el mismo orden).
var DefaultAlerts = []struct {
	Key       string
	Hi, Lo    float64
	CooldownS int64
}{
	{"cpu_pct", 90.0, 75.0, 600},
	{"ram_pct", 90.0, 80.0, 600},
	{"disk_pct", 90.0, 80.0, 3600},
	{"cpu_temp_c", 85.0, 75.0, 600},
	{"gpu_temp_c", 85.0, 75.0, 600},
	{"gpu_pct", 95.0, 80.0, 600},
	{"load1_per_core", 2.0, 1.5, 600},
}

func strList(items ...string) []any {
	out := make([]any, len(items))
	for i, s := range items {
		out[i] = s
	}
	return out
}

// LoadWithDefaults es load_config(path).
func LoadWithDefaults(path string) (*Map, error) {
	cfg, err := Load(path)
	if err != nil {
		return nil, err
	}
	ApplyDefaults(cfg)
	return cfg, nil
}

// ApplyDefaults aplica los mismos setdefault que load_config().
func ApplyDefaults(cfg *Map) {
	mon := cfg.Section("monitor")
	mon.SetDefault("enabled", true)
	mon.SetDefault("interval_s", int64(60))
	mon.SetDefault("tick_publish_s", int64(5))
	alerts := cfg.Section("alerts")
	for _, a := range DefaultAlerts {
		s := alerts.Section(a.Key)
		s.SetDefault("hi", a.Hi)
		s.SetDefault("lo", a.Lo)
		s.SetDefault("cooldown_s", a.CooldownS)
	}
	hist := cfg.Section("history")
	hist.SetDefault("db_path", "/var/lib/apppanda-backend/metrics.db")
	hist.SetDefault("retain_days", int64(14))
	cfg.Section("audit").SetDefault("log_path", "/var/log/apppanda-backend/audit.log")
	h := cfg.Section("http")
	h.SetDefault("enabled", true)
	h.SetDefault("host", "127.0.0.1")
	h.SetDefault("port", int64(8890))
	h.SetDefault("tokens", []any{})
	cfg.Section("auth").SetDefault("require_token", false)
	ts := cfg.Section("auth").Section("tailscale")
	ts.SetDefault("enabled", false)
	ts.SetDefault("allowed_logins", []any{})
	ts.SetDefault("whois_cache_s", int64(60))
	sa := cfg.Section("sudo_app")
	sa.SetDefault("enabled", false)
	sa.SetDefault("internal_token", "")
	sa.SetDefault("password_file", "/etc/apppanda-backend/sudo-password")
	sa.SetDefault("fallback_askpass", "/usr/local/bin/sudo-telegram-askpass")
	sa.SetDefault("approval_timeout_s", int64(60))
	cfg.Section("network").SetDefault("ping_hosts", strList("1.1.1.1"))
	svc := cfg.Section("services")
	svc.SetDefault("watch", strList("sshd", "NetworkManager", "systemd-resolved",
		"apppanda-backend", "docker"))
	svc.SetDefault("manageable", []any{})
	cfg.Section("smart").SetDefault("devices", []any{})
	cfg.Section("sudo").SetDefault("enabled", false)
	cfg.Section("updates").SetDefault("command", strList("checkupdates"))
	cfg.Section("apps")
	cfg.Section("mpris").SetDefault("ignore_players", []any{})
	cfg.Section("vps").SetDefault("hosts", NewMap())
	steam := cfg.Section("steam")
	steam.SetDefault("use_gamescope", true)
	files := cfg.Section("files")
	files.SetDefault("enabled", true)
	files.SetDefault("shared_dirs", strList("~/Descargas"))
	files.SetDefault("max_upload_mb", int64(500))
	cfg.Section("themes").SetDefault("dir", "~/.config/apppanda-backend/temas")
	steam.SetDefault("exclude_appids", strList("228980", "1070560", "1391110",
		"1493710", "1628350", "4183110"))
	cfg.Section("scenes")
	term := cfg.Section("terminal")
	term.SetDefault("enabled", false)
	term.SetDefault("timeout_s", int64(20))
	term.SetDefault("max_output_kb", int64(64))
	mem := cfg.Section("memorias")
	mem.SetDefault("enabled", true)
	mem.SetDefault("db_path", "~/.local/share/mem/memory.db")
	cfg.Section("docker").SetDefault("enabled", true)
	cal := cfg.Section("calendario")
	cal.SetDefault("enabled", true)
	cal.SetDefault("db_path", "/var/lib/apppanda-backend/calendario.db")
	cfg.Section("modo").SetDefault("enlace", false)
	enl := cfg.Section("enlace")
	enl.SetDefault("enabled", true)
	enl.SetDefault("notificaciones", true)
	enl.SetDefault("portapapeles", true)
	enl.SetDefault("cache_dir", "/var/lib/apppanda-backend/enlace")
	enl.SetDefault("descargas", "~/Descargas")
	enl.SetDefault("max_subida_mb", int64(2048))
}

// GetOr es dict.get(k, def).
func (t *Map) GetOr(k string, def any) any {
	if v, ok := t.Get(k); ok {
		return v
	}
	return def
}
