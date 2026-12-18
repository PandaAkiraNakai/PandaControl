// Package colmena lee, solo en lectura, el estado de los agentes de PandaColmena
// hablando con el socket del daemon (pandacolmenad) igual que lo hace su app.
package colmena

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"sync"
	"time"
)

// versionProto es la del protocolo del daemon al que sabemos hablar.
const versionProto = 2

// maxTrama protege contra basura en el flujo (igual que el daemon).
const maxTrama = 8 * 1024 * 1024

// Resumen es lo que importa de un vistazo.
type Resumen struct {
	Maquina    string `json:"maquina"`
	Agentes    int    `json:"agentes"`
	Trabajando int    `json:"trabajando"`
	Permiso    int    `json:"permiso"`
	Pregunta   int    `json:"pregunta"`
	Listo      int    `json:"listo"`
	Dormido    int    `json:"dormido"`
	Terminado  int    `json:"terminado"`
	// Atencion son los nombres de hasta 3 agentes que esperan una respuesta tuya.
	Atencion []string `json:"atencion"`
}

type agente struct {
	Nombre string `json:"nombre"`
	Estado struct {
		E string `json:"e"`
	} `json:"estado"`
}

type trama struct {
	M       string   `json:"m"`
	Maquina string   `json:"maquina"`
	Lista   []agente `json:"lista"`
}

// RutaSocket es donde escucha el daemon: $XDG_RUNTIME_DIR o /run/user/<uid>.
func RutaSocket() string {
	base := os.Getenv("XDG_RUNTIME_DIR")
	if base == "" {
		base = fmt.Sprintf("/run/user/%d", os.Getuid())
	}
	return base + "/pandacolmena.sock"
}

// ErrNoDisponible: el daemon no corre (o no hay socket) en este equipo.
var ErrNoDisponible = errors.New("pandacolmenad no disponible")

// Leer conecta, saluda y espera la primera lista de agentes.
func Leer(socket string, plazo time.Duration) (*Resumen, error) {
	c, err := net.DialTimeout("unix", socket, plazo)
	if err != nil {
		return nil, ErrNoDisponible
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(plazo))

	hola, _ := json.Marshal(map[string]any{"m": "hola", "version": versionProto})
	buf := make([]byte, 5+len(hola))
	binary.BigEndian.PutUint32(buf, uint32(len(hola)+1))
	buf[4] = 0 // tipo de trama: JSON
	copy(buf[5:], hola)
	if _, err := c.Write(buf); err != nil {
		return nil, err
	}

	r := &Resumen{Atencion: []string{}}
	for {
		var cab [4]byte
		if _, err := readFull(c, cab[:]); err != nil {
			return nil, err
		}
		n := binary.BigEndian.Uint32(cab[:])
		if n == 0 || n > maxTrama {
			return nil, errors.New("trama inválida")
		}
		cuerpo := make([]byte, n)
		if _, err := readFull(c, cuerpo); err != nil {
			return nil, err
		}
		if cuerpo[0] != 0 { // salida de una terminal: no nos interesa
			continue
		}
		var t trama
		if json.Unmarshal(cuerpo[1:], &t) != nil {
			continue
		}
		switch t.M {
		case "bienvenida":
			r.Maquina = t.Maquina
		case "agentes":
			r.contar(t.Lista)
			return r, nil
		}
	}
}

func (r *Resumen) contar(lista []agente) {
	r.Agentes = len(lista)
	for _, a := range lista {
		switch a.Estado.E {
		case "trabajando":
			r.Trabajando++
		case "permiso":
			r.Permiso++
		case "pregunta":
			r.Pregunta++
		case "listo":
			r.Listo++
		case "dormido":
			r.Dormido++
		case "terminado":
			r.Terminado++
		}
		if (a.Estado.E == "permiso" || a.Estado.E == "pregunta") && len(r.Atencion) < 3 {
			r.Atencion = append(r.Atencion, a.Nombre)
		}
	}
}

func readFull(c net.Conn, b []byte) (int, error) {
	total := 0
	for total < len(b) {
		n, err := c.Read(b[total:])
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// Cache evita abrir una conexión al daemon por cada petición del celu.
type Cache struct {
	mu     sync.Mutex
	hasta  time.Time
	valor  *Resumen
	errVal error
	Vida   time.Duration
}

// Obtener devuelve el último resumen si es reciente, o lo vuelve a leer.
func (k *Cache) Obtener(socket string) (*Resumen, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if time.Now().Before(k.hasta) {
		return k.valor, k.errVal
	}
	k.valor, k.errVal = Leer(socket, 2*time.Second)
	vida := k.Vida
	if vida == 0 {
		vida = 5 * time.Second
	}
	k.hasta = time.Now().Add(vida)
	return k.valor, k.errVal
}
