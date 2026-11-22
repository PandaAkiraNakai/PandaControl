package daemon

// Equivalente de backend/tests/test_modulos.py: en Go la compilación ya
// garantiza que los paquetes importan; acá se verifica que la tabla de
// funciones que recibe el servidor HTTP esté completa (ningún campo nil).

import (
	"reflect"
	"testing"

	"apppanda/internal/httpserver"
)

func TestAPICompleta(t *testing.T) {
	api := NewAPI(&httpserver.Context{})
	v := reflect.ValueOf(api).Elem()
	n := 0
	for i := 0; i < v.NumField(); i++ {
		f := v.Field(i)
		if f.Kind() != reflect.Func {
			continue
		}
		n++
		if f.IsNil() {
			t.Errorf("API.%s no está conectada", v.Type().Field(i).Name)
		}
	}
	if n < 50 {
		t.Fatalf("solo %d funciones en la API", n)
	}
}

func TestAlertLabel(t *testing.T) {
	cases := []struct {
		key, mount, title, val string
		v                      float64
	}{
		{"cpu_pct", "", "⚠️ CPU alta", "92 %", 91.6},
		{"disk_pct", "/home", "⚠️ Disco lleno", "93 % (/home)", 93.0},
		{"cpu_temp_c", "", "🔥 CPU caliente", "86 °C", 85.5},
		{"load1_per_core", "", "⚠️ Load alta", "2.12/core", 2.125},
		{"otra", "", "otra", "1.5", 1.5},
	}
	for _, c := range cases {
		title, val := AlertLabel(c.key, c.v, c.mount)
		if title != c.title || val != c.val {
			t.Errorf("%s: %q %q", c.key, title, val)
		}
	}
}
