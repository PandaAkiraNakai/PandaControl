package metrics

import (
	"path/filepath"
	"testing"
	"time"

	"apppanda/internal/config"
	"apppanda/internal/pyjson"
)

func TestAlertsHisteresisYCooldown(t *testing.T) {
	cfg := config.NewMap()
	config.ApplyDefaults(cfg)
	a := NewAlerts(cfg)
	now := 1000.0
	a.now = func() float64 { return now }
	if !a.Evaluate("cpu_pct", 95) {
		t.Fatal("debería disparar al cruzar hi")
	}
	if a.Evaluate("cpu_pct", 96) {
		t.Fatal("desarmada: no repite")
	}
	a.Evaluate("cpu_pct", 70) // baja de lo: se rearma
	if a.Evaluate("cpu_pct", 95) {
		t.Fatal("rearmada pero dentro del cooldown")
	}
	now += 601
	if !a.Evaluate("cpu_pct", 95) {
		t.Fatal("pasado el cooldown debería disparar")
	}
	if a.Evaluate("desconocida", 1e9) {
		t.Fatal("clave desconocida")
	}
}

func TestHistoryInsertFetch(t *testing.T) {
	h, err := NewHistory(filepath.Join(t.TempDir(), "m.db"), 14)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	snap := pyjson.New("cpu_pct", 12.5, "ram_pct", 40.0, "gpu_pct", 0.0, "cpu_temp", 50.0,
		"gpu_temp", 0.0, "load1", 1.25, "disk_pct", 93.0, "disk_mount", "/")
	if err := h.Insert(now, snap); err != nil {
		t.Fatal(err)
	}
	if err := h.Insert(now-20*86400, snap); err != nil {
		t.Fatal(err)
	}
	if err := h.Prune(); err != nil {
		t.Fatal(err)
	}
	rows, err := h.Fetch(30 * 86400)
	if err != nil || len(rows) != 1 {
		t.Fatalf("%v %v", rows, err)
	}
	if got := pyjson.MarshalString(rows[0]); got != "["+itoa(now)+", 12.5, 40.0, 0.0, 50.0, 0.0, 1.25, 93.0]" {
		t.Fatal(got)
	}
}

func itoa(n int64) string { return pyjson.MarshalString(n) }

func TestCalendarCRUDYRecordatorios(t *testing.T) {
	c, err := NewCalendar(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	ini := time.Now().Add(10 * time.Minute).Format("2006-01-02T15:04")
	ev, err := c.Create(Evento{Titulo: "Reunión", Inicio: ini, RecordatorioMin: int64(15)})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := ev.Get("id")
	keys := ev.Keys()
	want := []string{"id", "titulo", "descripcion", "ubicacion", "inicio", "fin", "todo_el_dia",
		"color", "recordatorio_min", "creado", "actualizado"}
	if len(keys) != len(want) {
		t.Fatalf("claves %v", keys)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Fatalf("claves %v", keys)
		}
	}
	if v, _ := ev.Get("fin"); v != "" {
		t.Fatal("fin vacío debería ser \"\"")
	}
	list, _ := c.List(ini[:10], ini[:10])
	if len(list) != 1 {
		t.Fatal("List")
	}
	due, _ := c.PopDueReminders(time.Now())
	if len(due) != 1 {
		t.Fatalf("debería tocar el recordatorio: %v", due)
	}
	if due, _ := c.PopDueReminders(time.Now()); len(due) != 0 {
		t.Fatal("no se repite")
	}
	up, _ := c.Update(id.(int64), Evento{Titulo: "Otra", Inicio: "2020-01-01", TodoElDia: true})
	if v, _ := up.Get("todo_el_dia"); v != true {
		t.Fatal("update")
	}
	if missing, _ := c.Update(999, Evento{Titulo: "x", Inicio: "2020-01-01"}); missing != nil {
		t.Fatal("inexistente debería dar nil")
	}
	if ok, _ := c.Delete(id.(int64)); !ok {
		t.Fatal("delete")
	}
	if ok, _ := c.Delete(id.(int64)); ok {
		t.Fatal("delete repetido")
	}
}
