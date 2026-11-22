package metrics

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite" // driver "sqlite" sin cgo

	"apppanda/internal/config"
	"apppanda/internal/core"
	"apppanda/internal/pyjson"
)

// openSQLite abre una base SQLite con una sola conexión (como el
// sqlite3.connect compartido del backend Python, protegido por un lock).
func openSQLite(path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// OpenReadOnly abre una base existente en modo solo lectura (mode=ro).
func OpenReadOnly(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

// ScanValue normaliza un valor leído de SQLite al tipo que daría sqlite3 de
// Python (int, float, str, bytes→str, None).
func ScanValue(v any) any {
	switch x := v.(type) {
	case nil:
		return nil
	case int64:
		return x
	case float64:
		return x
	case string:
		return x
	case []byte:
		return fmt.Sprintf("b'%s'", string(x))
	case bool:
		if x {
			return int64(1)
		}
		return int64(0)
	case time.Time:
		return x.Format("2006-01-02 15:04:05")
	}
	return v
}

// ─── Histórico ───────────────────────────────────────────────────────────────

// History es el histórico de métricas en SQLite (WAL).
type History struct {
	Path       string
	RetainDays int
	mu         sync.Mutex
	db         *sql.DB
}

// NewHistory abre (o crea) la base del histórico.
func NewHistory(path string, retainDays int) (*History, error) {
	db, err := openSQLite(path)
	if err != nil {
		return nil, err
	}
	_, err = db.Exec(`
            CREATE TABLE IF NOT EXISTS metrics (
                ts INTEGER PRIMARY KEY,
                cpu_pct REAL,
                ram_pct REAL,
                gpu_pct REAL,
                cpu_temp REAL,
                gpu_temp REAL,
                load1 REAL,
                disk_pct REAL
            )
        `)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &History{Path: path, RetainDays: retainDays, db: db}, nil
}

// Insert guarda un snapshot (INSERT OR REPLACE por ts).
func (h *History) Insert(ts int64, snap *pyjson.Obj) error {
	get := func(k string) any { v, _ := snap.Get(k); return v }
	h.mu.Lock()
	defer h.mu.Unlock()
	_, err := h.db.Exec("INSERT OR REPLACE INTO metrics VALUES (?,?,?,?,?,?,?,?)",
		ts, get("cpu_pct"), get("ram_pct"), get("gpu_pct"), get("cpu_temp"),
		get("gpu_temp"), get("load1"), get("disk_pct"))
	return err
}

// Prune borra lo más viejo que retain_days.
func (h *History) Prune() error {
	cutoff := time.Now().Unix() - int64(h.RetainDays)*86400
	h.mu.Lock()
	defer h.mu.Unlock()
	_, err := h.db.Exec("DELETE FROM metrics WHERE ts < ?", cutoff)
	return err
}

// Fetch devuelve las filas de los últimos sinceS segundos, ordenadas por ts.
func (h *History) Fetch(sinceS int) ([][]any, error) {
	cutoff := time.Now().Unix() - int64(sinceS)
	h.mu.Lock()
	defer h.mu.Unlock()
	rows, err := h.db.Query("SELECT ts,cpu_pct,ram_pct,gpu_pct,cpu_temp,gpu_temp,load1,disk_pct "+
		"FROM metrics WHERE ts >= ? ORDER BY ts", cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := [][]any{}
	for rows.Next() {
		vals := make([]any, 8)
		ptrs := make([]any, 8)
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		for i := range vals {
			vals[i] = ScanValue(vals[i])
		}
		out = append(out, vals)
	}
	return out, rows.Err()
}

// ─── Calendario ──────────────────────────────────────────────────────────────

// Calendar guarda eventos en una SQLite propia (CRUD completo).
type Calendar struct {
	Path string
	mu   sync.Mutex
	db   *sql.DB
}

// NewCalendar abre (o crea) la base del calendario.
func NewCalendar(path string) (*Calendar, error) {
	db, err := openSQLite(path)
	if err != nil {
		return nil, err
	}
	_, err = db.Exec(`
            CREATE TABLE IF NOT EXISTS eventos (
                id               INTEGER PRIMARY KEY AUTOINCREMENT,
                titulo           TEXT NOT NULL,
                descripcion      TEXT,
                ubicacion        TEXT,
                inicio           TEXT NOT NULL,
                fin              TEXT,
                todo_el_dia      INTEGER NOT NULL DEFAULT 0,
                color            TEXT,
                recordatorio_min INTEGER,
                recordado        INTEGER NOT NULL DEFAULT 0,
                creado           TEXT NOT NULL,
                actualizado      TEXT NOT NULL
            )
        `)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Calendar{Path: path, db: db}, nil
}

const calCols = "id, titulo, descripcion, ubicacion, inicio, fin, todo_el_dia, color, " +
	"recordatorio_min, recordado, creado, actualizado"

type calRow struct {
	vals map[string]any
}

func (c *Calendar) query(q string, args ...any) ([]calRow, error) {
	rows, err := c.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	var out []calRow
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		r := calRow{vals: map[string]any{}}
		for i, col := range cols {
			r.vals[col] = ScanValue(vals[i])
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// orEmpty es `valor or ""` de Python.
func orEmpty(v any) any {
	if !truthyNum(v) {
		return ""
	}
	return v
}

func truthyNum(v any) bool {
	switch x := v.(type) {
	case int64:
		return x != 0
	case float64:
		return x != 0
	case string:
		return x != ""
	}
	return v != nil
}

func (r calRow) obj() *pyjson.Obj {
	v := r.vals
	return pyjson.New(
		"id", v["id"],
		"titulo", v["titulo"],
		"descripcion", orEmpty(v["descripcion"]),
		"ubicacion", orEmpty(v["ubicacion"]),
		"inicio", v["inicio"],
		"fin", orEmpty(v["fin"]),
		"todo_el_dia", truthyNum(v["todo_el_dia"]),
		"color", orEmpty(v["color"]),
		"recordatorio_min", v["recordatorio_min"],
		"creado", v["creado"],
		"actualizado", v["actualizado"],
	)
}

// List devuelve los eventos que solapan [from, to] (YYYY-MM-DD).
func (c *Calendar) List(from, to string) ([]*pyjson.Obj, error) {
	c.mu.Lock()
	rows, err := c.query(`SELECT * FROM eventos
                   WHERE substr(inicio, 1, 10) <= ?
                     AND substr(COALESCE(NULLIF(fin, ''), inicio), 1, 10) >= ?
                   ORDER BY inicio`, to, from)
	c.mu.Unlock()
	if err != nil {
		return nil, err
	}
	out := []*pyjson.Obj{}
	for _, r := range rows {
		out = append(out, r.obj())
	}
	return out, nil
}

// Get devuelve un evento o nil.
func (c *Calendar) Get(id int64) (*pyjson.Obj, error) {
	c.mu.Lock()
	rows, err := c.query("SELECT * FROM eventos WHERE id = ?", id)
	c.mu.Unlock()
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0].obj(), nil
}

// Evento es el cuerpo validado de un evento (_calendario_payload).
type Evento struct {
	Titulo, Descripcion, Ubicacion, Inicio string
	Fin                                    any // nil o string
	TodoElDia                              bool
	Color                                  string
	RecordatorioMin                        any // nil o int
}

func (e Evento) finArg() any {
	if s, ok := e.Fin.(string); ok && s != "" {
		return s
	}
	return nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Create inserta un evento y lo devuelve.
func (c *Calendar) Create(e Evento) (*pyjson.Obj, error) {
	now := core.NowISO()
	c.mu.Lock()
	res, err := c.db.Exec(`INSERT INTO eventos
                   (titulo, descripcion, ubicacion, inicio, fin, todo_el_dia,
                    color, recordatorio_min, recordado, creado, actualizado)
                   VALUES (?,?,?,?,?,?,?,?,0,?,?)`,
		e.Titulo, e.Descripcion, e.Ubicacion, e.Inicio, e.finArg(),
		boolInt(e.TodoElDia), e.Color, e.RecordatorioMin, now, now)
	c.mu.Unlock()
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return c.Get(id)
}

// Update reemplaza un evento (y resetea "recordado"). nil si no existe.
func (c *Calendar) Update(id int64, e Evento) (*pyjson.Obj, error) {
	cur, err := c.Get(id)
	if err != nil || cur == nil {
		return nil, err
	}
	c.mu.Lock()
	_, err = c.db.Exec(`UPDATE eventos SET
                     titulo=?, descripcion=?, ubicacion=?, inicio=?, fin=?,
                     todo_el_dia=?, color=?, recordatorio_min=?, recordado=0,
                     actualizado=?
                   WHERE id=?`,
		e.Titulo, e.Descripcion, e.Ubicacion, e.Inicio, e.finArg(),
		boolInt(e.TodoElDia), e.Color, e.RecordatorioMin, core.NowISO(), id)
	c.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return c.Get(id)
}

// Delete borra un evento; true si existía.
func (c *Calendar) Delete(id int64) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	res, err := c.db.Exec("DELETE FROM eventos WHERE id = ?", id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// parseDT replica _parse_dt: fecha local sin zona.
func parseDT(s string, allDay bool) (time.Time, bool) {
	if allDay || !strings.Contains(s, "T") {
		if len(s) < 10 {
			return time.Time{}, false
		}
		t, err := time.ParseInLocation("2006-01-02", s[:10], time.Local)
		return t, err == nil
	}
	if len(s) < 16 {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation("2006-01-02T15:04", s[:16], time.Local)
	return t, err == nil
}

// PopDueReminders devuelve los eventos cuyo recordatorio ya toca y los marca
// como recordados (los vencidos hace más de 2 min se marcan sin avisar).
func (c *Calendar) PopDueReminders(now time.Time) ([]*pyjson.Obj, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	rows, err := c.query("SELECT * FROM eventos " +
		"WHERE recordado = 0 AND recordatorio_min IS NOT NULL")
	if err != nil {
		return nil, err
	}
	fire := []*pyjson.Obj{}
	var mark []any
	for _, r := range rows {
		ini, _ := r.vals["inicio"].(string)
		inicio, ok := parseDT(ini, truthyNum(r.vals["todo_el_dia"]))
		if !ok {
			mark = append(mark, r.vals["id"])
			continue
		}
		var mins int64
		switch x := r.vals["recordatorio_min"].(type) {
		case int64:
			mins = x
		case float64:
			mins = int64(x)
		}
		remindAt := inicio.Add(-time.Duration(mins) * time.Minute)
		if !remindAt.After(now) {
			mark = append(mark, r.vals["id"])
			if !inicio.Before(now.Add(-2 * time.Minute)) {
				fire = append(fire, r.obj())
			}
		}
	}
	for _, id := range mark {
		if _, err := c.db.Exec("UPDATE eventos SET recordado = 1 WHERE id = ?", id); err != nil {
			return fire, err
		}
	}
	return fire, nil
}

// CalendarFromConfig abre el calendario si [calendario].enabled.
func CalendarFromConfig(cfg *config.Map) (*Calendar, error) {
	cal := cfg.Sub("calendario")
	if !cal.Bool("enabled", true) {
		return nil, nil
	}
	return NewCalendar(cal.String("db_path", "/var/lib/apppanda-backend/calendario.db"))
}
