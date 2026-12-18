package enlace

import (
	"time"

	"apppanda/internal/pyjson"
)

const (
	avisoTTL      = 24 * time.Hour
	avisosMax     = 50
	avisoTituloMx = 120
	avisoTextoMx  = 2000
)

// Aviso es un mensaje del PC para el celu (lo que antes era el ping de
// KDE Connect que mandaba `avisar`).
type Aviso struct {
	ID     string
	Titulo string
	Texto  string
	Creado time.Time
}

func (a *Aviso) obj(host string) *pyjson.Obj {
	return pyjson.New("id", a.ID, "title", a.Titulo, "body", a.Texto,
		"hostname", host, "created", a.Creado.Unix())
}

// objReplay lleva además "ts" con la hora real del aviso (si no, el celu
// mostraba la hora de la reconexión).
func (a *Aviso) objReplay(host string) *pyjson.Obj {
	return pyjson.New("type", "aviso", "ts", a.Creado.Unix(), "id", a.ID, "title", a.Titulo,
		"body", a.Texto, "hostname", host, "created", a.Creado.Unix())
}

// Avisar encola un aviso y lo publica. Devuelve el aviso y si había alguien
// conectado para recibirlo en el momento (si no, sale al reconectar).
func (e *Enlace) Avisar(titulo, texto string) (*Aviso, bool) {
	if titulo == "" {
		titulo = e.host
	}
	a := &Aviso{ID: newID(), Titulo: truncRunes(titulo, avisoTituloMx),
		Texto: truncRunes(texto, avisoTextoMx), Creado: time.Now()}
	e.mu.Lock()
	e.avisos = append(e.avisos, a)
	if len(e.avisos) > avisosMax {
		e.avisos = e.avisos[len(e.avisos)-avisosMax:]
	}
	e.mu.Unlock()
	conectado := e.pub.SubscriberCount() > 0
	e.pub.Publish("aviso", a.obj(e.host))
	e.log("enlace_aviso", "id", a.ID, "title", a.Titulo, "entregado", conectado)
	return a, conectado
}

// AckAviso quita un aviso de la cola. Devuelve si existía.
func (e *Enlace) AckAviso(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i, a := range e.avisos {
		if a.ID == id {
			e.avisos = append(e.avisos[:i], e.avisos[i+1:]...)
			return true
		}
	}
	return false
}

// Evento es un evento SSE listo para escribir.
type Evento struct {
	Tipo string
	Data *pyjson.Obj
}

// Replay devuelve los eventos que hay que reenviar a un cliente SSE que
// recién se conecta: avisos sin ack y archivos sin bajar.
func (e *Enlace) Replay() []Evento {
	e.vencer(time.Now())
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []Evento
	for _, a := range e.avisos {
		out = append(out, Evento{"aviso", a.objReplay(e.host)})
	}
	for _, s := range e.ordenSalida() {
		if !s.Bajado {
			p := s.obj(e.host)
			p.Set("type", "archivo")
			out = append(out, Evento{"archivo", p})
		}
	}
	return out
}
