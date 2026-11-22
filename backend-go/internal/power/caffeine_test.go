package power

// Port de backend/tests/test_caffeine.py: temporizador, persistencia en disco
// y restauración al arrancar, sin tocar el escritorio (las funciones que
// hablan con Noctalia/logind se reemplazan por dobles).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type doble struct {
	mu       sync.Mutex
	activo   bool
	llamadas []bool
}

func preparar(t *testing.T) (*doble, string) {
	t.Helper()
	d := &doble{}
	origApply, origBackend, origActive := caffeineApply, caffeineBackend, caffeineActive
	caffeineApply = func(on bool, _ string) string {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.llamadas = append(d.llamadas, on)
		d.activo = on
		return "ok"
	}
	caffeineBackend = func() string { return "systemd" }
	caffeineActive = func(string) bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		return d.activo
	}
	caffeineState = ""
	caffeineMu.Lock()
	caffeineCancelTimer()
	caffeineMu.Unlock()
	dir := t.TempDir()
	caffeineState = filepath.Join(dir, "caffeine.json")
	t.Cleanup(func() {
		caffeineMu.Lock()
		caffeineCancelTimer()
		caffeineMu.Unlock()
		caffeineState = ""
		caffeineApply, caffeineBackend, caffeineActive = origApply, origBackend, origActive
	})
	return d, dir
}

func (d *doble) set(v bool) { d.mu.Lock(); d.activo = v; d.mu.Unlock() }

func (d *doble) calls() []bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]bool(nil), d.llamadas...)
}

func intp(n int) *int { return &n }

func existe(p string) bool { _, err := os.Stat(p); return err == nil }

func TestMinutosFueraDeRango(t *testing.T) {
	d, _ := preparar(t)
	for _, m := range []int{0, 24*60 + 1} {
		if r := CaffeineSet(true, intp(m)); !strings.Contains(r, "fuera de rango") {
			t.Fatalf("minutes=%d: %q", m, r)
		}
	}
	if len(d.calls()) != 0 {
		t.Fatal("no debería tocar el estado")
	}
}

func TestSinLimiteNoGuardaTemporizador(t *testing.T) {
	_, _ = preparar(t)
	if r := CaffeineSet(true, nil); r != "ok" {
		t.Fatal(r)
	}
	st := CaffeineState()
	if v, _ := st.Get("active"); v != true {
		t.Fatal("debería estar activo")
	}
	if v, _ := st.Get("until"); v != nil {
		t.Fatal("until debería ser None")
	}
	if existe(caffeineState) {
		t.Fatal("no debería guardar archivo")
	}
}

func TestConMinutosGuardaYReportaRestante(t *testing.T) {
	_, _ = preparar(t)
	CaffeineSet(true, intp(30))
	st := CaffeineState()
	rem, _ := st.Get("remaining_s")
	if r := rem.(int64); r <= 29*60 || r > 30*60 {
		t.Fatalf("remaining_s=%d", r)
	}
	data, err := os.ReadFile(caffeineState)
	if err != nil {
		t.Fatal(err)
	}
	var saved struct{ Until float64 }
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	until, _ := st.Get("until")
	if d := saved.Until - float64(until.(int64)); d < 0 || d > 1 {
		t.Fatalf("guardado %v vs %v", saved.Until, until)
	}
}

func TestApagarBorraElArchivo(t *testing.T) {
	_, _ = preparar(t)
	CaffeineSet(true, intp(30))
	CaffeineSet(false, nil)
	if existe(caffeineState) {
		t.Fatal("debería borrar el archivo")
	}
	if v, _ := CaffeineState().Get("until"); v != nil {
		t.Fatal("until debería ser None")
	}
}

func TestApagadoDesdeElPCCancelaElTemporizador(t *testing.T) {
	d, _ := preparar(t)
	CaffeineSet(true, intp(30))
	d.set(false) // lo apagaron desde la barra de Noctalia
	if v, _ := CaffeineState().Get("until"); v != nil {
		t.Fatal("until debería ser None")
	}
	if existe(caffeineState) {
		t.Fatal("debería borrar el archivo")
	}
}

func TestVenceYApaga(t *testing.T) {
	d, _ := preparar(t)
	caffeineMu.Lock()
	caffeineSchedule(nowEpoch() + 0.2)
	caffeineMu.Unlock()
	d.set(true)
	time.Sleep(600 * time.Millisecond)
	c := d.calls()
	if len(c) == 0 || c[len(c)-1] != false {
		t.Fatalf("llamadas %v", c)
	}
	if existe(caffeineState) {
		t.Fatal("debería borrar el archivo")
	}
}

func TestRestoreRetomaElTemporizador(t *testing.T) {
	d, dir := preparar(t)
	until := nowEpoch() + 600
	data, _ := json.Marshal(map[string]float64{"until": until})
	_ = os.WriteFile(filepath.Join(dir, "caffeine.json"), data, 0o644)
	d.set(true)
	CaffeineRestore(dir)
	if v, _ := CaffeineState().Get("until"); v != int64(until) {
		t.Fatalf("until %v vs %v", v, int64(until))
	}
	if len(d.calls()) != 0 {
		t.Fatal("no debería tocar el estado actual")
	}
}

func TestRestoreVencidoApaga(t *testing.T) {
	d, dir := preparar(t)
	data, _ := json.Marshal(map[string]float64{"until": nowEpoch() - 5})
	_ = os.WriteFile(filepath.Join(dir, "caffeine.json"), data, 0o644)
	d.set(true)
	CaffeineRestore(dir)
	if c := d.calls(); len(c) != 1 || c[0] != false {
		t.Fatalf("llamadas %v", c)
	}
	if existe(filepath.Join(dir, "caffeine.json")) {
		t.Fatal("debería borrar el archivo")
	}
}

func TestRestoreIgnoraArchivoCorrupto(t *testing.T) {
	d, dir := preparar(t)
	_ = os.WriteFile(filepath.Join(dir, "caffeine.json"), []byte("no es json"), 0o644)
	CaffeineRestore(dir)
	if len(d.calls()) != 0 {
		t.Fatal("no debería tocar el estado")
	}
}
