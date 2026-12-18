package colmena

import (
	"encoding/binary"
	"encoding/json"
	"net"
	"path/filepath"
	"testing"
	"time"
)

func armar(tipo byte, cuerpo []byte) []byte {
	b := make([]byte, 5+len(cuerpo))
	binary.BigEndian.PutUint32(b, uint32(len(cuerpo)+1))
	b[4] = tipo
	copy(b[5:], cuerpo)
	return b
}

// daemonFalso responde como pandacolmenad: bienvenida, un trozo de salida de
// terminal (tipo 1, debe ignorarse) y la lista de agentes.
func daemonFalso(t *testing.T, agentes string) string {
	t.Helper()
	ruta := filepath.Join(t.TempDir(), "c.sock")
	l, err := net.Listen("unix", ruta)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		var cab [4]byte
		if _, err := readFull(c, cab[:]); err != nil {
			return
		}
		hola := make([]byte, binary.BigEndian.Uint32(cab[:]))
		_, _ = readFull(c, hola)
		var m map[string]any
		if json.Unmarshal(hola[1:], &m) != nil || m["m"] != "hola" {
			return
		}
		_, _ = c.Write(armar(0, []byte(`{"m":"bienvenida","maquina":"sergiotorre","version":2}`)))
		_, _ = c.Write(armar(1, []byte("salida de terminal")))
		_, _ = c.Write(armar(0, []byte(agentes)))
	}()
	return ruta
}

func TestLeerCuentaEstados(t *testing.T) {
	ruta := daemonFalso(t, `{"m":"agentes","lista":[
		{"id":1,"nombre":"Web","estado":{"e":"trabajando"}},
		{"id":2,"nombre":"Correo","estado":{"e":"listo"}},
		{"id":3,"nombre":"SGSI","estado":{"e":"permiso"}},
		{"id":4,"nombre":"Honor","estado":{"e":"pregunta"}},
		{"id":5,"nombre":"Viejo","estado":{"e":"dormido"}},
		{"id":6,"nombre":"X","estado":{"e":"desconocido"}}]}`)
	r, err := Leer(ruta, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if r.Maquina != "sergiotorre" || r.Agentes != 6 || r.Trabajando != 1 || r.Listo != 1 ||
		r.Permiso != 1 || r.Pregunta != 1 || r.Dormido != 1 {
		t.Fatalf("resumen inesperado: %+v", r)
	}
	if len(r.Atencion) != 2 || r.Atencion[0] != "SGSI" || r.Atencion[1] != "Honor" {
		t.Fatalf("atención inesperada: %v", r.Atencion)
	}
}

func TestAtencionTopeTres(t *testing.T) {
	r := &Resumen{Atencion: []string{}}
	var l []agente
	for i := 0; i < 5; i++ {
		var a agente
		a.Nombre = "a"
		a.Estado.E = "permiso"
		l = append(l, a)
	}
	r.contar(l)
	if len(r.Atencion) != 3 || r.Permiso != 5 {
		t.Fatalf("%+v", r)
	}
}

func TestSinDaemon(t *testing.T) {
	if _, err := Leer(filepath.Join(t.TempDir(), "no.sock"), time.Second); err != ErrNoDisponible {
		t.Fatalf("esperaba ErrNoDisponible, hubo %v", err)
	}
}

func TestTramaGigante(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "g.sock")
	l, _ := net.Listen("unix", ruta)
	defer l.Close()
	go func() {
		c, _ := l.Accept()
		defer c.Close()
		var cab [4]byte
		_, _ = readFull(c, cab[:])
		hola := make([]byte, binary.BigEndian.Uint32(cab[:]))
		_, _ = readFull(c, hola)
		_, _ = c.Write([]byte{0xff, 0xff, 0xff, 0xff})
	}()
	if _, err := Leer(ruta, time.Second); err == nil {
		t.Fatal("una trama gigante debía fallar")
	}
}
