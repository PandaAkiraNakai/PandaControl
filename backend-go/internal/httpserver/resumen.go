package httpserver

import (
	"apppanda/internal/colmena"
	"apppanda/internal/pyjson"
)

var cacheColmena colmena.Cache

// resumen responde GET /api/v1/resumen: lo que el launcher del celu muestra de
// un vistazo (equipo, sesión, cafeína, sudo esperando, pedidos y agentes de
// PandaColmena). Es solo lectura y barato: el celu lo consulta cada ~20 s.
func (q *req) resumen() *pyjson.Obj {
	api := q.s.api
	r := pyjson.New("hostname", hostname(), "uptime_s", uptimeS())
	if m := api.Ctx.Metrics; m != nil {
		r.Set("cpu_pct", m.CPUPct())
		if mem := m.Memory(); mem != nil {
			if pct, ok := mem.Get("pct"); ok {
				r.Set("ram_pct", pct)
			}
		}
	}
	if api.SessionState != nil {
		if s := api.SessionState(); s != nil {
			if st, ok := s.Get("state"); ok {
				r.Set("sesion", st)
			}
		}
	}
	if api.CaffeineState != nil {
		if c := api.CaffeineState(); c != nil {
			if a, ok := c.Get("active"); ok {
				r.Set("cafeina", a)
			}
		}
	}
	sudo := 0
	if api.Ctx != nil && api.Ctx.Sudo != nil {
		sudo = len(api.Ctx.Sudo.PendingList())
	}
	r.Set("sudo_pendientes", sudo)
	r.Set("modo_enlace", q.modoEnlace())

	// Los pedidos son los de la torre: el agente liviano no los publica.
	if !q.modoEnlace() && api.PedidosList != nil {
		if p := api.PedidosList(api.cfg(), false); p != nil {
			if total, ok := p.Get("total"); ok {
				r.Set("pedidos_total", total)
			}
			r.Set("pedidos", pedidosCortos(p))
		}
	}

	if c, err := cacheColmena.Obtener(colmena.RutaSocket()); err == nil && c != nil {
		r.Set("colmena", pyjson.New(
			"agentes", c.Agentes, "trabajando", c.Trabajando, "permiso", c.Permiso,
			"pregunta", c.Pregunta, "listo", c.Listo, "dormido", c.Dormido,
			"atencion", c.Atencion,
		))
	}
	return r
}

// pedidosCortos deja solo id, título, prioridad y vencimiento de los 5 primeros.
func pedidosCortos(p *pyjson.Obj) []*pyjson.Obj {
	out := []*pyjson.Obj{}
	lista, ok := p.Get("pedidos")
	if !ok {
		return out
	}
	items, ok := lista.([]*pyjson.Obj)
	if !ok {
		if anys, isAny := lista.([]any); isAny {
			for _, a := range anys {
				if o, isObj := a.(*pyjson.Obj); isObj {
					items = append(items, o)
				}
			}
		}
	}
	for _, it := range items {
		if len(out) == 5 {
			break
		}
		c := pyjson.New()
		for _, k := range []string{"id", "titulo", "prioridad", "vence"} {
			if v, ok := it.Get(k); ok {
				c.Set(k, v)
			}
		}
		out = append(out, c)
	}
	return out
}
