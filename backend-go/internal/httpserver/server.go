// Package httpserver es el port de http_server.py: REST + SSE de
// apppanda-backend.
//
// Mismas rutas, mismos códigos de estado, mismos cuerpos JSON (byte a byte,
// vía pyjson) y el mismo formato de eventos SSE. El SSE sale con HTTP/1.1,
// Transfer-Encoding: chunked y TCP_NODELAY, que es lo que necesita el cliente
// Ktor/OkHttp de la app Android.
package httpserver

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"apppanda/internal/config"
	"apppanda/internal/core"
	"apppanda/internal/enlace"
	"apppanda/internal/metrics"
	"apppanda/internal/py"
	"apppanda/internal/pyjson"
	"apppanda/internal/sudobroker"
)

// Version es la versión que reportan /health y /version.
const Version = "0.4.0"

// MaxJSONBodyBytes es el techo para cuerpos JSON (todo salvo la subida de
// archivos, que tiene su propio límite configurable).
const MaxJSONBodyBytes = 2 * 1024 * 1024

// SSEHeartbeat es cada cuánto se manda un comentario ": heartbeat".
var SSEHeartbeat = 25 * time.Second

// mouseStreamIdle: sin tráfico en este lapso se asume que el cliente murió.
const mouseStreamIdle = 35 * time.Second

// ─── EventBroker ─────────────────────────────────────────────────────────────

// QueueMax es el tamaño de la cola por suscriptor SSE.
const QueueMax = 256

// EventBroker reparte eventos a los suscriptores SSE. Si la cola de un
// cliente lento se llena, descarta el evento más viejo y sigue.
type EventBroker struct {
	mu   sync.Mutex
	subs map[chan *pyjson.Obj]struct{}
}

// NewEventBroker crea un broker vacío.
func NewEventBroker() *EventBroker {
	return &EventBroker{subs: map[chan *pyjson.Obj]struct{}{}}
}

// Subscribe registra un suscriptor nuevo.
func (b *EventBroker) Subscribe() chan *pyjson.Obj {
	q := make(chan *pyjson.Obj, QueueMax)
	b.mu.Lock()
	b.subs[q] = struct{}{}
	b.mu.Unlock()
	return q
}

// Unsubscribe lo quita.
func (b *EventBroker) Unsubscribe(q chan *pyjson.Obj) {
	b.mu.Lock()
	delete(b.subs, q)
	b.mu.Unlock()
}

// Publish encola {"type", "ts", **payload} en todos los suscriptores.
func (b *EventBroker) Publish(eventType string, payload *pyjson.Obj) {
	msg := pyjson.New("type", eventType, "ts", time.Now().Unix())
	msg.Update(payload)
	b.mu.Lock()
	subs := make([]chan *pyjson.Obj, 0, len(b.subs))
	for q := range b.subs {
		subs = append(subs, q)
	}
	b.mu.Unlock()
	for _, q := range subs {
		select {
		case q <- msg:
		default:
			select {
			case <-q:
			default:
			}
			select {
			case q <- msg:
			default:
			}
		}
	}
}

// SubscriberCount es la cantidad de suscriptores conectados.
func (b *EventBroker) SubscriberCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.subs)
}

// ─── Contexto y API ──────────────────────────────────────────────────────────

// Context es el ctx compartido del daemon.
type Context struct {
	Cfg      *config.Map
	Metrics  *metrics.Metrics
	History  *metrics.History
	Audit    *core.Audit
	Broker   *EventBroker
	Alerts   *metrics.Alerts
	Sudo     *sudobroker.Broker
	Calendar *metrics.Calendar
	Enlace   *enlace.Enlace
}

// API son las funciones que usa el servidor (el SimpleNamespace `api` de
// Python). Un campo nil equivale a un atributo faltante: la petición que lo
// necesite termina en 500, como en Python.
type API struct {
	Ctx *Context

	Run                   func(argv []string, timeout time.Duration) string
	TopProcesses          func(by string, n int) [][]string
	ListFailedServices    func() []string
	ScreenOutputs         func() ([]*pyjson.Obj, any)
	ScreenSetOutput       func(name string, on bool) string
	ScreenDPMS            func(on bool) string
	ActiveCompositor      func() string
	WMCmd                 func(cmd, output string) string
	WMCmds                func() []string
	AudioSinks            func() ([]*pyjson.Obj, any)
	AudioDefaultSink      func() (string, any)
	AudioSetSink          func(sink string) string
	AudioMaster           func() *pyjson.Obj
	AudioSetVolume        func(pct any) string
	AudioSetMute          func(state string) string
	AudioAppInputs        func() ([]*pyjson.Obj, any)
	AudioSetAppVolume     func(id string, pct any) string
	AudioSetAppMute       func(id, state string) string
	AudioSource           func() *pyjson.Obj
	AudioSetMicMute       func(state string) string
	AudioSetMicVolume     func(pct any) string
	ClipboardGet          func() *pyjson.Obj
	ClipboardSet          func(text string) string
	ScenesList            func(cfg *config.Map) []*pyjson.Obj
	SceneApply            func(cfg *config.Map, name string) string
	TerminalRun           func(cfg *config.Map, cmd string) *pyjson.Obj
	MemoriasList          func(cfg *config.Map, includeInactive bool) *pyjson.Obj
	PedidosList           func(cfg *config.Map, includeDone bool) *pyjson.Obj
	DockerList            func(cfg *config.Map) *pyjson.Obj
	DockerLogs            func(cfg *config.Map, name string, n int) *pyjson.Obj
	DockerAction          func(cfg *config.Map, name, action string) string
	SteamRunning          func(cfg *config.Map) *pyjson.Obj
	SteamClose            func(cfg *config.Map) string
	ConsolaEstado         func() *pyjson.Obj
	ConsolaActivar        func(cfg *config.Map, output string) string
	PowerInhibit          func(on bool) string
	PowerInhibitState     func() bool
	CaffeineSet           func(on bool, minutes *int) string
	CaffeineState         func() *pyjson.Obj
	AppIconPNG            func(name string, cfg *config.Map) []byte
	MprisPlayers          func(cfg *config.Map) []string
	MprisStatus           func(player string) *pyjson.Obj
	MprisAction           func(action, player string) string
	PlayerVideoFullscreen func(player string) string
	LanNeighbors          func() []*pyjson.Obj
	DefaultGateway        func() string
	VPSStatus             func(cfg *config.Map, alias string) (string, any)
	VPSSummary            func(cfg *config.Map, alias string) *pyjson.Obj
	SteamGames            func(cfg *config.Map) []*pyjson.Obj
	SteamLaunch           func(appid string, cfg *config.Map) string
	SteamCoverPath        func(appid string) string
	WolSend               func(target string, cfg *config.Map, broadcast string) string
	WolInfo               func() *pyjson.Obj
	ExecutePower          func(action string) string
	SessionState          func() *pyjson.Obj
	StreamEstado          func(cfg *config.Map) *pyjson.Obj
	StreamPreparar        func(cfg *config.Map) *pyjson.Obj
	ExecuteKill           func(pid string) string
	ExecuteSvc            func(unit, action string, cfg *config.Map) string
	ExecuteApp            func(name string, cfg *config.Map) string
	ExecuteApplyUpdates   func() string
	InputMouseMove        func(dx, dy int) string
	InputMouseClick       func(button string) string
	InputMouseScroll      func(direction string) string
	InputCursorHighlight  func() string
	InputKeyPress         func(key string) string
	InputTypeText         func(text string) string
}

func (a *API) cfg() *config.Map {
	if a == nil || a.Ctx == nil || a.Ctx.Cfg == nil {
		return config.NewMap()
	}
	return a.Ctx.Cfg
}

// ─── Identidad Tailscale ─────────────────────────────────────────────────────

var (
	tsRangeV4 = netip.MustParsePrefix("100.64.0.0/10")
	tsRangeV6 = netip.MustParsePrefix("fd7a:115c:a1e0::/48")
)

// IsTailscaleIP indica si addr está en los rangos de Tailscale.
func IsTailscaleIP(addr string) bool {
	ip, err := netip.ParseAddr(addr)
	if err != nil {
		return false
	}
	if ip.Is4() {
		return tsRangeV4.Contains(ip)
	}
	if ip.Is4In6() {
		return false // Python: IPv6Address nunca está en el rango v6
	}
	return tsRangeV6.Contains(ip)
}

type whoisEntry struct {
	at    time.Time
	login string
	ok    bool
}

// TailscaleAuth resuelve el login del peer con `tailscale whois --json`.
type TailscaleAuth struct {
	allowed map[string]bool
	cacheS  time.Duration
	mu      sync.Mutex
	cache   map[string]whoisEntry
	// Whois se puede reemplazar en tests.
	Whois func(addr string) (string, bool)
}

// NewTailscaleAuth crea el autenticador.
func NewTailscaleAuth(allowedLogins []string, cacheS int) *TailscaleAuth {
	t := &TailscaleAuth{allowed: map[string]bool{}, cacheS: time.Duration(cacheS) * time.Second,
		cache: map[string]whoisEntry{}}
	for _, l := range allowedLogins {
		t.allowed[strings.ToLower(l)] = true
	}
	t.Whois = whois
	return t
}

func whois(addr string) (string, bool) {
	r := core.Exec([]string{"tailscale", "whois", "--json", addr}, 3*time.Second, core.Opts{})
	if !r.Started() || r.RC != 0 {
		return "", false
	}
	v, err := pyjson.Decode([]byte(r.Stdout))
	if err != nil {
		return "", false
	}
	obj, ok := v.(*pyjson.Obj)
	if !ok {
		return "", false
	}
	up, _ := obj.Get("UserProfile")
	upo, ok := up.(*pyjson.Obj)
	if !ok {
		return "", false
	}
	login, _ := upo.Get("LoginName")
	s, ok := login.(string)
	return s, ok && s != ""
}

func (t *TailscaleAuth) loginFor(addr string) (string, bool) {
	now := time.Now()
	t.mu.Lock()
	if e, ok := t.cache[addr]; ok && now.Sub(e.at) < t.cacheS {
		t.mu.Unlock()
		return e.login, e.ok
	}
	t.mu.Unlock()
	login, ok := t.Whois(addr)
	t.mu.Lock()
	t.cache[addr] = whoisEntry{now, login, ok}
	t.mu.Unlock()
	return login, ok
}

// IsAllowed devuelve si el peer está autorizado y su login.
func (t *TailscaleAuth) IsAllowed(addr string) (bool, string) {
	if len(t.allowed) == 0 || !IsTailscaleIP(addr) {
		return false, ""
	}
	login, ok := t.loginFor(addr)
	if !ok || login == "" {
		return false, ""
	}
	return t.allowed[strings.ToLower(login)], login
}

// ─── Servidor ────────────────────────────────────────────────────────────────

// Options configura el servidor (los kwargs de start_http_server).
type Options struct {
	Host          string
	Port          int
	Tokens        []string
	Audit         *core.Audit
	TailscaleAuth *config.Map // [auth.tailscale]
	// RequireToken ([auth].require_token): el token Bearer es obligatorio y
	// la identidad de Tailscale pasa a ser un SEGUNDO factor, no una
	// alternativa. Sin esto, cualquier app del celu (sale con la misma IP de
	// Tailscale) quedaba autorizada.
	RequireToken bool
	// Limitados son tokens con alcance acotado ([auth.limitados.<nombre>]):
	// solo sirven para las rutas que listan (p. ej. el launcher del celu).
	Limitados []TokenLimitado
}

// TokenLimitado es un token que solo autoriza ciertas rutas. Cada entrada de
// Rutas es "METODO /prefijo" (p. ej. "GET /api/v1/resumen").
type TokenLimitado struct {
	Nombre string
	Token  string
	Rutas  []string
}

func (t TokenLimitado) permite(method, path string) bool {
	for _, r := range t.Rutas {
		m, pref, ok := strings.Cut(r, " ")
		if ok && strings.EqualFold(m, method) && pref != "" && strings.HasPrefix(path, pref) {
			return true
		}
	}
	return false
}

// Server es el servidor HTTP en marcha.
type Server struct {
	api    *API
	broker *EventBroker
	tokens []string
	audit  *core.Audit
	ts     *TailscaleAuth
	// requireToken: ver Options.RequireToken.
	requireToken bool
	limitados    []TokenLimitado
	local        *ipsLocales
	srv          *http.Server
	ln           net.Listener
	// uploadMu serializa solo el paso "elegir nombre final + rename" de las
	// subidas de archivos.
	uploadMu sync.Mutex
}

func logf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
}

// Start arranca el servidor (como start_http_server): reintenta el bind
// durante 30 s porque la IP de tailscale0 puede aparecer tarde.
func Start(api *API, broker *EventBroker, o Options) (*Server, error) {
	var ts *TailscaleAuth
	if o.TailscaleAuth != nil && o.TailscaleAuth.Bool("enabled", false) {
		logins := o.TailscaleAuth.Strings("allowed_logins", nil)
		if len(logins) > 0 {
			ts = NewTailscaleAuth(logins, o.TailscaleAuth.Int("whois_cache_s", 60))
			logf("[http] Tailscale identity auth enabled (allowed_logins=%s)", py.Repr(toAny(logins)))
		} else {
			logf("[http] WARNING: auth.tailscale.enabled=true but allowed_logins is empty — Tailscale auth disabled")
		}
	}
	if len(o.Tokens) == 0 && ts == nil {
		logf("[http] WARNING: no tokens and no Tailscale auth configured — all authed endpoints will return 401 (only /health and /version respond)")
	}
	s := &Server{api: api, broker: broker, tokens: append([]string(nil), o.Tokens...), audit: o.Audit, ts: ts,
		requireToken: o.RequireToken, limitados: o.Limitados, local: &ipsLocales{}}
	if o.RequireToken && len(o.Tokens) == 0 {
		logf("[http] WARNING: auth.require_token=true pero no hay tokens: solo responderán /health y /version")
	}
	addr := net.JoinHostPort(o.Host, strconv.Itoa(o.Port))
	deadline := time.Now().Add(30 * time.Second)
	for {
		ln, err := net.Listen("tcp", addr)
		if err == nil {
			s.ln = ln
			break
		}
		if time.Now().After(deadline) {
			return nil, err
		}
		logf("[http] bind a %s:%d falló (%v), reintentando…", o.Host, o.Port, err)
		time.Sleep(2 * time.Second)
	}
	s.srv = &http.Server{
		Handler:           s,
		ReadHeaderTimeout: 60 * time.Second,
		ErrorLog:          nil,
	}
	go func() {
		if err := s.srv.Serve(tcpVivo{s.ln}); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logf("[http] serve: %v", err)
		}
	}()
	logf("[http] listening on http://%s:%d (tokens=%d, ts_auth=%s, version=%s)",
		o.Host, s.Port(), len(o.Tokens), pyBool(ts != nil), Version)
	return s, nil
}

func toAny(list []string) []any {
	out := make([]any, len(list))
	for i, s := range list {
		out[i] = s
	}
	return out
}

func pyBool(b bool) string {
	if b {
		return "True"
	}
	return "False"
}

// tcpVivo pone keepalive y TCP_USER_TIMEOUT a cada conexión: un cliente que
// desaparece sin cerrar (celu sin red, PC suspendido del otro lado) se
// detecta en ~1 min en vez de los 15-30 min de las retransmisiones. Sin esto
// el SSE muerto seguía contando como "celu conectado" (proximidad, avisos).
type tcpVivo struct{ net.Listener }

func (l tcpVivo) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return c, err
	}
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.SetKeepAliveConfig(net.KeepAliveConfig{Enable: true, Idle: 30 * time.Second,
			Interval: 10 * time.Second, Count: 3})
		if raw, err := tc.SyscallConn(); err == nil {
			_ = raw.Control(func(fd uintptr) {
				_ = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_TCP, 0x12 /* TCP_USER_TIMEOUT */, 60_000)
			})
		}
	}
	return c, nil
}

// Port es el puerto real (útil con port 0 en tests).
func (s *Server) Port() int {
	return s.ln.Addr().(*net.TCPAddr).Port
}

// Close cierra el servidor.
func (s *Server) Close() error { return s.srv.Close() }

// ─── Respuesta con log ───────────────────────────────────────────────────────

type respWriter struct {
	http.ResponseWriter
	r       *http.Request
	peer    string
	status  int
	written bool
	// authVia es cómo se autenticó la petición (para el log).
	authVia string
}

func (w *respWriter) WriteHeader(code int) {
	if w.written {
		return
	}
	w.written = true
	w.status = code
	// Igual que log_request de Python: se registra al mandar el estado.
	if w.authVia != "" {
		logf("[http] %s %s %s -> %d (%s)", w.peer, w.r.Method, w.r.RequestURI, code, w.authVia)
	} else {
		logf("[http] %s %s %s -> %d", w.peer, w.r.Method, w.r.RequestURI, code)
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *respWriter) Write(b []byte) (int, error) {
	if !w.written {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

func (w *respWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *respWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// req agrupa lo que el handler de Python tenía en self.
type req struct {
	s    *Server
	w    *respWriter
	r    *http.Request
	path string
	peer string
}

func peerOf(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ServeHTTP despacha GET y POST como do_GET/do_POST.
func (s *Server) ServeHTTP(hw http.ResponseWriter, r *http.Request) {
	peer := peerOf(r)
	w := &respWriter{ResponseWriter: hw, r: r, peer: peer}
	w.Header().Set("Server", "apppanda/"+Version)
	q := &req{s: s, w: w, r: r, path: r.URL.Path, peer: peer}
	// Un navegador siempre manda Origin en peticiones entre sitios (y en todo
	// POST/fetch); la app y las herramientas locales nunca. Rechazarlo corta
	// CSRF y DNS rebinding sin depender de cómo trate el navegador 100.64/10.
	if r.Header.Get("Origin") != "" {
		q.errResp(403, "origin not allowed")
		q.audit(q.path, 403)
		return
	}
	switch r.Method {
	case http.MethodGet:
		q.guard(false, q.dispatchGet)
	case http.MethodPost:
		q.guard(true, q.dispatchPost)
	default:
		w.Header().Set("Content-Type", "text/html;charset=utf-8")
		w.Header().Set("Connection", "close")
		body := fmt.Sprintf(errorPage, 501, htmlEscapeNoQuote("Unsupported method ('"+r.Method+"')"),
			501, "Server does not support this operation")
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.WriteHeader(501)
		_, _ = io.WriteString(w, body)
	}
}

// errorPage es http.server.DEFAULT_ERROR_MESSAGE de Python 3.14.
const errorPage = "<!DOCTYPE HTML>\n<html lang=\"en\">\n    <head>\n        <meta charset=\"utf-8\">\n" +
	"        <style type=\"text/css\">\n            :root {\n                color-scheme: light dark;\n" +
	"            }\n        </style>\n        <title>Error response</title>\n    </head>\n    <body>\n" +
	"        <h1>Error response</h1>\n        <p>Error code: %d</p>\n        <p>Message: %s.</p>\n" +
	"        <p>Error code explanation: %d - %s.</p>\n    </body>\n</html>\n"

// guard replica los try/except de do_GET/do_POST.
func (q *req) guard(post bool, fn func()) {
	defer func() {
		rec := recover()
		if rec == nil {
			return
		}
		if rec == http.ErrAbortHandler {
			panic(rec)
		}
		msg := fmt.Sprint(rec)
		if pe, ok := rec.(*py.Error); ok {
			msg = pe.Msg
		} else if e, ok := rec.(error); ok {
			msg = e.Error()
		}
		if _, isPy := rec.(*py.Error); !isPy {
			fmt.Fprintf(os.Stderr, "Traceback (Go):\n%s\n%s\n", msg, debug.Stack())
		}
		if q.w.written {
			return
		}
		if post {
			q.sendJSON(500, pyjson.New("error", py.Trunc(msg, 300)))
			q.audit(q.path, 500)
		} else {
			q.errResp(500, "internal error")
		}
	}()
	fn()
}

func (q *req) sendJSON(status int, body any) {
	data := pyjson.Marshal(body)
	h := q.w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Content-Length", strconv.Itoa(len(data)))
	h.Set("Cache-Control", "no-store")
	q.w.WriteHeader(status)
	_, _ = q.w.Write(data)
}

func (q *req) errResp(status int, msg string) {
	q.sendJSON(status, pyjson.New("error", msg))
}

func (q *req) audit(path string, status int) {
	if q.s.audit == nil {
		return
	}
	q.s.audit.Log("http_req", "method", q.r.Method, "path", path, "status", status, "peer", q.peer)
}

func (q *req) qs() map[string]string { return py.ParseQS(q.r.URL.RawQuery) }

func (q *req) authedViaTailscale() bool {
	if q.s.ts == nil {
		return false
	}
	ok, _ := q.s.ts.IsAllowed(q.peer)
	return ok
}

func (q *req) authedViaToken() bool {
	ok, _ := q.tokenValido()
	return ok
}

// tokenValido revisa el Bearer: un token completo de [http].tokens, o uno
// limitado que permita este método y ruta. Devuelve también el nombre del
// limitado ("" si fue uno completo).
func (q *req) tokenValido() (bool, string) {
	h := q.r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return false, ""
	}
	offered := []byte(py.Strip(h[len("Bearer "):]))
	if len(offered) == 0 {
		return false, ""
	}
	ok := false
	for _, t := range q.s.tokens {
		if subtle.ConstantTimeCompare(offered, []byte(t)) == 1 {
			ok = true
		}
	}
	if ok {
		return true, ""
	}
	for _, l := range q.s.limitados {
		if l.Token != "" && subtle.ConstantTimeCompare(offered, []byte(l.Token)) == 1 {
			return l.permite(q.r.Method, q.path), l.Nombre
		}
	}
	return false, ""
}

// authed decide si la petición está autorizada:
//   - desde una IP del propio equipo, solo con token (whois de la IP propia
//     devuelve el login del dueño para CUALQUIER proceso o contenedor local);
//   - con require_token, token Y (si está activa) identidad de Tailscale;
//   - sin require_token (compatibilidad), cualquiera de los dos.
func (q *req) authed() bool {
	tok, limitado := q.tokenValido()
	via := ""
	ok := false
	switch {
	case q.s.local.contiene(q.peer):
		ok, via = tok, "token-local"
	case q.s.requireToken:
		ok = tok && (q.s.ts == nil || q.authedViaTailscale())
		via = "token+tailscale"
	default:
		ts := q.authedViaTailscale()
		ok = ts || tok
		if tok {
			via = "token"
		} else {
			via = "tailscale"
		}
	}
	if ok {
		if limitado != "" {
			via += ":" + limitado
		}
		q.w.authVia = via
	}
	return ok
}

// ipsLocales: direcciones de las interfaces del propio equipo (incluida la
// de Tailscale), refrescadas cada minuto.
type ipsLocales struct {
	mu  sync.Mutex
	at  time.Time
	set map[string]bool
}

func (l *ipsLocales) contiene(ip string) bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.set == nil || time.Since(l.at) > time.Minute {
		l.set = map[string]bool{}
		if addrs, err := net.InterfaceAddrs(); err == nil {
			for _, a := range addrs {
				if ipn, ok := a.(*net.IPNet); ok {
					l.set[ipn.IP.String()] = true
				}
			}
		}
		l.at = time.Now()
	}
	if p, err := netip.ParseAddr(ip); err == nil {
		ip = p.Unmap().String()
	}
	return l.set[ip]
}

// authedSudoInternal: token interno de [sudo_app] (lo usa sudo-app-askpass).
func (q *req) authedSudoInternal() bool {
	expected := q.s.api.cfg().Sub("sudo_app").String("internal_token", "")
	if expected == "" {
		return false
	}
	h := q.r.Header.Get("X-Internal-Token")
	return h != "" && subtle.ConstantTimeCompare([]byte(h), []byte(expected)) == 1
}

func (q *req) confirmed() bool {
	return strings.ToLower(q.r.Header.Get("X-Confirm")) == "true"
}

// readJSONBody replica _read_json_body: {} si no hay cuerpo o no es JSON.
func (q *req) readJSONBody() any {
	n := q.r.ContentLength
	if n <= 0 {
		return pyjson.New()
	}
	raw := make([]byte, n)
	got, _ := io.ReadFull(q.r.Body, raw)
	raw = raw[:got]
	if !utf8Valid(raw) {
		return pyjson.New()
	}
	v, err := pyjson.Decode(raw)
	if err != nil {
		return pyjson.New()
	}
	return v
}

// body devuelve el cuerpo como dict o lanza el AttributeError de Python.
func (q *req) body() *pyjson.Obj {
	v := q.readJSONBody()
	o, ok := v.(*pyjson.Obj)
	if !ok {
		py.Raise("'%s' object has no attribute 'get'", py.TypeName(v))
	}
	return o
}

// htmlEscapeNoQuote es html.escape(s, quote=False).
func htmlEscapeNoQuote(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

func utf8Valid(b []byte) bool { return utf8.Valid(b) }

func hostname() string {
	h, err := os.Hostname()
	if err != nil {
		return "?"
	}
	return h
}

func readTrimmed(p, def string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return def
	}
	return py.Strip(string(b))
}

func kernel() string { return readTrimmed("/proc/sys/kernel/osrelease", "?") }

func bootID() string { return readTrimmed("/proc/sys/kernel/random/boot_id", "") }

func uptimeS() float64 {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0.0
	}
	f := py.Split(string(b))
	if len(f) == 0 {
		return 0.0
	}
	v, ok := py.ParseFloat(f[0])
	if !ok {
		return 0.0
	}
	return v
}
