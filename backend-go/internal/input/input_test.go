package input

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
)

func TestQuantize(t *testing.T) {
	// Esperado generado con input_control._quantize de Python.
	casos := []struct {
		step, total float64
		want        int
	}{
		{1.7, 3, 1}, {-1.2, -5, -1}, {0.4, 2.0, 1}, {0.4, 0.6, 0},
		{-0.3, -1.0, -1}, {-0.3, -0.9, 0}, {0, 0, 0}, {39.9, 80, 39},
	}
	for _, c := range casos {
		if got := quantize(c.step, c.total); got != c.want {
			t.Errorf("quantize(%v, %v) = %d, quiero %d", c.step, c.total, got, c.want)
		}
	}
}

func TestPayloads(t *testing.T) {
	// Bytes generados con _move_payload/_combo_payload de Python.
	casos := []struct {
		got  []byte
		want string
	}{
		{movePayload(5, -3), "0000000000000000000000000000000002000000050000000000000000000000000000000000000002000100fdffffff000000000000000000000000000000000000000000000000"},
		{movePayload(0, 7), "000000000000000000000000000000000200010007000000000000000000000000000000000000000000000000000000"},
		{comboPayload(30, []int{42, 100}), "0000000000000000000000000000000001002a00010000000000000000000000000000000000000000000000000000000000000000000000000000000000000001006400010000000000000000000000000000000000000000000000000000000000000000000000000000000000000001001e00010000000000000000000000000000000000000000000000000000000000000000000000000000000000000001001e00000000000000000000000000000000000000000000000000000000000000000000000000000000000000000001006400000000000000000000000000000000000000000000000000000000000000000000000000000000000000000001002a0000000000000000000000000000000000000000000000000000000000"},
	}
	for i, c := range casos {
		if got := hex.EncodeToString(c.got); got != c.want {
			t.Errorf("caso %d:\n got %s\nwant %s", i, got, c.want)
		}
	}
}

func TestValidacionesSinEfectos(t *testing.T) {
	if got := MouseClick("cuarto"); got != "botón desconocido: cuarto" {
		t.Errorf("MouseClick: %q", got)
	}
	if got := MouseScroll("izquierda"); got != "dirección desconocida: izquierda" {
		t.Errorf("MouseScroll: %q", got)
	}
	if got := KeyPress("ctrl+alt+supr"); got != "tecla no permitida: ctrl+alt+supr" {
		t.Errorf("KeyPress: %q", got)
	}
	if got := TypeText(""); got != "texto vacío" {
		t.Errorf("TypeText vacío: %q", got)
	}
	largo := make([]rune, 2001)
	for i := range largo {
		largo[i] = 'ñ'
	}
	if got := TypeText(string(largo)); got != "texto demasiado largo (max 2000 chars)" {
		t.Errorf("TypeText largo: %q", got)
	}
	if got := MouseMove(0, 0); got != "ok" {
		t.Errorf("MouseMove(0,0): %q", got)
	}
}

func TestGlobRecursiveOmiteOcultos(t *testing.T) {
	dir := t.TempDir()
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(dir, "sub", ".oculto"), 0o755))
	must(os.WriteFile(filepath.Join(dir, "b.kdl"), []byte("x"), 0o644))
	must(os.WriteFile(filepath.Join(dir, "sub", "a.kdl"), []byte("x"), 0o644))
	must(os.WriteFile(filepath.Join(dir, "sub", ".oculto", "c.kdl"), []byte("x"), 0o644))
	must(os.WriteFile(filepath.Join(dir, ".d.kdl"), []byte("x"), 0o644))
	got := globRecursive(dir, func(n string) bool { return filepath.Ext(n) == ".kdl" })
	want := []string{filepath.Join(dir, "b.kdl"), filepath.Join(dir, "sub", "a.kdl")}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("globRecursive = %v, quiero %v", got, want)
	}
}

func TestSetCursorSize(t *testing.T) {
	p := filepath.Join(t.TempDir(), "cursor.kdl")
	os.WriteFile(p, []byte("cursor {\n    xcursor-size 24\n    xcursor-size 30\n}\n"), 0o644)
	if !setCursorSize(p, 72) {
		t.Fatal("setCursorSize devolvió false")
	}
	data, _ := os.ReadFile(p)
	if string(data) != "cursor {\n    xcursor-size 72\n    xcursor-size 30\n}\n" {
		t.Errorf("contenido: %q", data)
	}
	if setCursorSize(p, 72) {
		t.Error("sin cambios debería devolver false (como Python)")
	}
}

// TestMapaXKBContraPython compara el mapa inverso de libxkbcommon con el que
// arma input_control._mapa_teclas (función pura). Se salta si no hay Python,
// el backend Python o libxkbcommon.
func TestMapaXKBContraPython(t *testing.T) {
	bin, _ := filepath.Abs("../../../backend/bin")
	if _, err := os.Stat(filepath.Join(bin, "input_control.py")); err != nil {
		t.Skip("no está backend/bin/input_control.py")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("sin python3")
	}
	const texto = "Hola ñandú ^ ü ~ ¿qué? \r\n€ ǘ"
	script := `
import sys, json
sys.path.insert(0, sys.argv[1])
import input_control as ic
out = {}
for lay in ("es", "us"):
    c, m = ic._mapa_teclas(lay, "")
    out[lay] = {
        "chars": {str(ord(k)): (None if v is None else [v[0], v[1]]) for k, v in c.items()},
        "muertas": {str(k): [v[0], v[1]] for k, v in m.items()},
    }
km = ic._mapa_teclas("es", "")
out["texto"] = [[c[0], c[1]] for c in ic._combos_para_texto(sys.argv[2])[0]] if ic._layout_actual() == ("es", "") else None
print(json.dumps(out))
`
	outb, err := exec.Command("python3", "-I", "-c", script, bin, texto).Output()
	if err != nil {
		t.Skipf("python3 falló: %v", err)
	}
	type mapa struct {
		Chars   map[string]*[2]json.RawMessage `json:"chars"`
		Muertas map[string][2]json.RawMessage  `json:"muertas"`
	}
	var esperado struct {
		Es    mapa                 `json:"es"`
		Us    mapa                 `json:"us"`
		Texto [][2]json.RawMessage `json:"texto"`
	}
	if err := json.Unmarshal(outb, &esperado); err != nil {
		t.Fatal(err)
	}
	parse := func(raw [2]json.RawMessage) combo {
		var c combo
		json.Unmarshal(raw[0], &c.code)
		json.Unmarshal(raw[1], &c.mods)
		if c.mods == nil {
			c.mods = []int{}
		}
		return c
	}
	for lay, exp := range map[string]mapa{"es": esperado.Es, "us": esperado.Us} {
		km, err := mapaTeclas(lay, "")
		if err != nil {
			t.Skipf("sin libxkbcommon: %v", err)
		}
		if len(km.chars) != len(exp.Chars) {
			t.Errorf("%s: %d caracteres, Python tiene %d", lay, len(km.chars), len(exp.Chars))
		}
		for k, v := range exp.Chars {
			cp, _ := strconv.Atoi(k)
			got, ok := km.chars[rune(cp)]
			if !ok {
				t.Errorf("%s: falta %q", lay, rune(cp))
				continue
			}
			if v == nil {
				if got != nil {
					t.Errorf("%s: %q debería ser None (muerta + espacio)", lay, rune(cp))
				}
				continue
			}
			want := parse(*v)
			if got == nil || got.code != want.code || !reflect.DeepEqual(append([]int{}, got.mods...), append([]int{}, want.mods...)) {
				t.Errorf("%s: %q = %+v, Python %+v", lay, rune(cp), got, want)
			}
		}
		if len(km.muertas) != len(exp.Muertas) {
			t.Errorf("%s: %d muertas, Python %d", lay, len(km.muertas), len(exp.Muertas))
		}
		for k, v := range exp.Muertas {
			sym, _ := strconv.Atoi(k)
			want := parse(v)
			got, ok := km.muertas[uint32(sym)]
			if !ok || got.code != want.code || !reflect.DeepEqual(append([]int{}, got.mods...), want.mods) {
				t.Errorf("%s: muerta %#x = %+v, Python %+v", lay, sym, got, want)
			}
		}
	}
	if esperado.Texto != nil {
		km, _ := mapaTeclas("es", "")
		combos, _ := combosConMapa(km, texto)
		if len(combos) != len(esperado.Texto) {
			t.Fatalf("texto: %d combos, Python %d", len(combos), len(esperado.Texto))
		}
		for i, raw := range esperado.Texto {
			want := parse(raw)
			if combos[i].code != want.code || !reflect.DeepEqual(append([]int{}, combos[i].mods...), want.mods) {
				t.Errorf("texto[%d] = %+v, Python %+v", i, combos[i], want)
			}
		}
	}
}
