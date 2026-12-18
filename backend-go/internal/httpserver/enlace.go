package httpserver

import (
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"apppanda/internal/enlace"
	"apppanda/internal/pyjson"
)

// ─── Modo enlace (agente liviano) ────────────────────────────────────────────

// modoEnlace: con [modo].enlace = true el daemon solo atiende el Enlace y el
// control de música (es el agente liviano de la laptop).
func (q *req) modoEnlace() bool {
	return q.s.api.cfg().Sub("modo").Bool("enlace", false)
}

// lecturasModoEnlace son consultas de solo lectura que la pantalla Inicio de
// la app pide a cualquier PC: el agente liviano las contesta para que el
// perfil no aparezca con error (no ejecutan nada).
var lecturasModoEnlace = map[string]bool{
	"/api/v1/status/system": true, "/api/v1/status/disk": true, "/api/v1/status/net": true,
	"/api/v1/status/temps": true, "/api/v1/status/gpu": true, "/api/v1/processes": true,
	"/api/v1/session": true, "/api/v1/net/wol": true, "/api/v1/resumen": true,
}

func rutaModoEnlace(method, path string) bool {
	return path == "/api/v1/events" ||
		strings.HasPrefix(path, "/api/v1/enlace/") ||
		strings.HasPrefix(path, "/api/v1/media/") ||
		(method == http.MethodGet && lecturasModoEnlace[path])
}

// bloqueadaPorModo responde 404 si la ruta no existe en el modo liviano.
func (q *req) bloqueadaPorModo() bool {
	if q.modoEnlace() && !rutaModoEnlace(q.r.Method, q.path) {
		q.errResp(404, "not found (modo enlace)")
		q.audit(q.path, 404)
		return true
	}
	return false
}

// ─── Rutas /api/v1/enlace/* ──────────────────────────────────────────────────

func (q *req) enl() *enlace.Enlace {
	api := q.s.api
	if api == nil || api.Ctx == nil || api.Ctx.Enlace == nil || !api.Ctx.Enlace.Enabled() {
		return nil
	}
	return api.Ctx.Enlace
}

// decodeJSON lee el cuerpo (ya acotado por dispatchPost) en v.
func (q *req) decodeJSON(v any) bool {
	data, err := io.ReadAll(io.LimitReader(q.r.Body, MaxJSONBodyBytes+1))
	if err != nil || len(data) > MaxJSONBodyBytes {
		return false
	}
	if len(data) == 0 {
		data = []byte("{}")
	}
	return json.Unmarshal(data, v) == nil
}

func (q *req) okResult(result string) {
	status := 200
	if result != "ok" {
		status = 422
	}
	q.sendJSON(status, pyjson.New("result", result))
	q.audit(q.path, status)
}

// enlaceGet atiende los GET del Enlace. Devuelve false si la ruta no es suya.
func (q *req) enlaceGet() bool {
	path := q.path
	if !strings.HasPrefix(path, "/api/v1/enlace/") {
		return false
	}
	e := q.enl()
	if e == nil {
		q.errResp(404, "enlace desactivado")
		q.audit(path, 404)
		return true
	}
	switch {
	case path == "/api/v1/enlace/ble":
		// La clave de la baliza: solo para el celu (token completo; los
		// limitados no tienen esta ruta).
		clave := e.ClaveBLE()
		if clave == nil {
			q.errResp(404, "baliza Bluetooth no configurada ([enlace].ble_clave)")
			q.audit(path, 404)
			return true
		}
		q.sendJSON(200, pyjson.New("uuid", enlace.BleUUID, "clave", hex.EncodeToString(clave)))
		q.audit(path, 200)
	case path == "/api/v1/enlace/celu":
		q.sendJSON(200, e.EstadoObj())
		q.audit(path, 200)
	case strings.HasPrefix(path, "/api/v1/enlace/archivo/"):
		q.enlaceArchivo(e, strings.TrimPrefix(path, "/api/v1/enlace/archivo/"))
	case path == "/api/v1/enlace/media/arte":
		p := e.ArteLocal(q.qs()["player"])
		if p == "" {
			q.errResp(404, "sin carátula local")
			q.audit(path, 404)
			return true
		}
		f, err := os.Open(p)
		if err != nil {
			q.errResp(404, "sin carátula local")
			q.audit(path, 404)
			return true
		}
		defer f.Close()
		st, _ := f.Stat()
		q.w.Header().Set("Cache-Control", "no-store")
		http.ServeContent(q.w, q.r, p, st.ModTime(), f)
		q.audit(path, 200)
	default:
		q.errResp(404, "not found")
		q.audit(path, 404)
	}
	return true
}

func (q *req) enlaceArchivo(e *enlace.Enlace, id string) {
	s := e.Saliente(id)
	if s == nil {
		q.errResp(404, "archivo no disponible (venció o no existe)")
		q.audit(q.path, 404)
		return
	}
	h := q.w.Header()
	h.Set("Content-Type", s.Mime)
	h.Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(s.Nombre))
	h.Set("Cache-Control", "no-store")
	// SectionReader: cada descarga lee con ReadAt y no mueve el offset del
	// descriptor compartido (permite reintentos y Range).
	sr := io.NewSectionReader(s.F, 0, s.Tamano)
	cw := &contador{ResponseWriter: q.w}
	http.ServeContent(cw, q.r, s.Nombre, s.Creado, sr)
	if q.r.Header.Get("Range") == "" && cw.n == s.Tamano {
		e.MarcarBajado(id)
	}
	q.audit(q.path, 200)
}

type contador struct {
	http.ResponseWriter
	n int64
}

func (c *contador) Write(b []byte) (int, error) {
	n, err := c.ResponseWriter.Write(b)
	c.n += int64(n)
	return n, err
}

// enlacePost atiende los POST del Enlace. Devuelve false si la ruta no es suya.
func (q *req) enlacePost() bool {
	path := q.path
	if !strings.HasPrefix(path, "/api/v1/enlace/") {
		return false
	}
	e := q.enl()
	if e == nil {
		q.errResp(404, "enlace desactivado")
		q.audit(path, 404)
		return true
	}
	bad := func(code int, msg string) {
		q.errResp(code, msg)
		q.audit(path, code)
	}
	switch {
	case strings.HasPrefix(path, "/api/v1/enlace/aviso/") && strings.HasSuffix(path, "/ack"):
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/api/v1/enlace/aviso/"), "/ack")
		q.sendJSON(200, pyjson.New("id", id, "removed", e.AckAviso(id)))
		q.audit(path, 200)
	case path == "/api/v1/enlace/notificacion":
		var b struct {
			Key, App, Package, Title, Text, Icon string
		}
		if !q.decodeJSON(&b) {
			bad(400, "JSON inválido")
			return true
		}
		shown := e.MostrarNotifCelu(enlace.NotifCelu{Clave: b.Key, App: b.App, Paquete: b.Package,
			Titulo: b.Title, Texto: b.Text, Icono: b.Icon})
		q.sendJSON(200, pyjson.New("shown", shown))
		q.audit(path, 200)
	case path == "/api/v1/enlace/notificacion/quitar":
		var b struct{ Key string }
		if !q.decodeJSON(&b) {
			bad(400, "JSON inválido")
			return true
		}
		q.sendJSON(200, pyjson.New("closed", e.QuitarNotifCelu(b.Key)))
		q.audit(path, 200)
	case path == "/api/v1/enlace/portapapeles":
		var b struct{ Text string }
		if !q.decodeJSON(&b) || b.Text == "" {
			bad(400, "falta text")
			return true
		}
		q.okResult(e.EscribirPortapapeles(b.Text))
	case path == "/api/v1/enlace/abrir":
		var b struct{ URL string }
		if !q.decodeJSON(&b) {
			bad(400, "JSON inválido")
			return true
		}
		q.okResult(e.AbrirURL(b.URL))
	case path == "/api/v1/enlace/estado":
		var b struct {
			Name     string
			Battery  *int
			Charging bool
			IPs      []string
		}
		if !q.decodeJSON(&b) {
			bad(400, "JSON inválido")
			return true
		}
		bat := -1
		if b.Battery != nil {
			bat = *b.Battery
		}
		e.ActualizarCelu(b.Name, bat, b.Charging, b.IPs)
		q.sendJSON(200, e.EstadoObj())
		q.audit(path, 200)
	case path == "/api/v1/enlace/llamada":
		var b struct{ State string }
		if !q.decodeJSON(&b) {
			bad(400, "JSON inválido")
			return true
		}
		q.okResult(e.Llamada(b.State))
	case path == "/api/v1/enlace/sonar":
		q.okResult(e.SonarPC())
	case path == "/api/v1/enlace/subir":
		q.enlaceSubir(e)
	default:
		bad(404, "not found")
	}
	return true
}

// enlaceSubir recibe un archivo del celu: cuerpo crudo, nombre en
// X-Filename (URL-encoded) y Content-Length obligatorio.
func (q *req) enlaceSubir(e *enlace.Enlace) {
	nombre, err := url.QueryUnescape(q.r.Header.Get("X-Filename"))
	if err != nil || nombre == "" {
		q.errResp(400, "X-Filename inválido")
		q.audit(q.path, 400)
		return
	}
	largo, err := strconv.ParseInt(q.r.Header.Get("Content-Length"), 10, 64)
	if err != nil || largo <= 0 || largo > e.MaxSubida() {
		q.errResp(413, "tamaño inválido")
		q.audit(q.path, 413)
		return
	}
	rc := http.NewResponseController(q.w)
	_ = rc.SetReadDeadline(time.Now().Add(2 * time.Hour))
	ruta, err := e.Recibir(nombre, q.r.Body, largo)
	if err != nil {
		q.sendJSON(422, pyjson.New("result", "error", "error", err.Error()))
		q.audit(q.path, 422)
		return
	}
	if q.r.Header.Get("X-Notify") != "0" {
		e.AvisarRecibidos([]string{ruta})
	}
	q.sendJSON(200, pyjson.New("result", "ok", "path", ruta))
	q.audit(q.path, 200)
}
