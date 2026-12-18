// Package enlace es el reemplazo de KDE Connect dentro de Panda Control: une
// el celu con el PC en ambas direcciones.
//
//   - Avisos PC → celu (panda avisar), con cola y reenvío hasta el ack.
//   - Notificaciones del celu → escritorio (notify-send / org.freedesktop.Notifications).
//   - Portapapeles en ambos sentidos (wl-paste --watch / wl-copy).
//   - Archivos PC → celu (panda enviar) y celu → PC (subida a ~/Descargas).
//   - Buscar el celu (panda sonar) y buscar el PC (sonido desde la app).
//   - Estado del celu: batería, IPs privadas y proximidad (cerca/lejos).
//   - Llamadas: pausa la música del PC mientras suena o se habla.
//   - Música del PC: estado MPRIS para la MediaSession de la app.
//
// La app siempre inicia la conexión (SSE + POST por Tailscale); las
// herramientas locales hablan con el daemon por un socket unix (ver socket.go).
package enlace

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"apppanda/internal/config"
	"apppanda/internal/core"
	"apppanda/internal/pyjson"
)

// Publisher es lo que el Enlace necesita del broker SSE (evita importar
// httpserver, que importa este paquete).
type Publisher interface {
	Publish(eventType string, payload *pyjson.Obj)
	SubscriberCount() int
}

// Enlace es el estado compartido del módulo.
type Enlace struct {
	Cfg   *config.Map
	pub   Publisher
	audit *core.Audit
	host  string

	mu sync.Mutex
	// Avisos sin ack, del más viejo al más nuevo.
	avisos []*Aviso
	// Notificaciones del celu mostradas en el escritorio: clave del celu → id.
	notifIDs map[string]uint32
	// Archivos ofrecidos al celu: id → archivo.
	salida map[string]*Saliente
	celu   EstadoCelu
	// Portapapeles: último texto que llegó del celu (para no devolverlo) y
	// último que se mandó.
	clipRemoto, clipEnviado string
	// Reproductores pausados por una llamada.
	pausadosLlamada []string
	// Estado MPRIS conocido por reproductor (para el replay y el arte).
	media map[string]*pyjson.Obj
	// ble es la última detección de la baliza Bluetooth del celu.
	ble bleEstado
	// ritmo limita acciones que se pueden disparar en ráfaga desde la red.
	ritmo limitador
	// llamadaMu serializa Llamada (comprobar + pausar era no atómico).
	llamadaMu sync.Mutex
	// llamadaTimer reanuda solo si el "libre" nunca llega.
	llamadaTimer *time.Timer
}

// limitador es un tope simple de eventos por ventana, por clave.
type limitador struct {
	mu sync.Mutex
	m  map[string][]time.Time
}

func (l *limitador) permite(clave string, max int, ventana time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string][]time.Time{}
	}
	now := time.Now()
	keep := l.m[clave][:0]
	for _, t := range l.m[clave] {
		if now.Sub(t) < ventana {
			keep = append(keep, t)
		}
	}
	if len(keep) >= max {
		l.m[clave] = keep
		return false
	}
	l.m[clave] = append(keep, now)
	return true
}

// New arma el Enlace. No arranca nada: ver Start.
func New(cfg *config.Map, pub Publisher, audit *core.Audit) *Enlace {
	h, _ := os.Hostname()
	if i := strings.IndexByte(h, '.'); i > 0 {
		h = h[:i]
	}
	if h == "" {
		h = "PC"
	}
	return &Enlace{
		Cfg: cfg, pub: pub, audit: audit, host: h,
		notifIDs: map[string]uint32{},
		salida:   map[string]*Saliente{},
		media:    map[string]*pyjson.Obj{},
		celu:     EstadoCelu{Bateria: -1},
	}
}

// Hostname es el nombre corto con que el PC firma sus eventos.
func (e *Enlace) Hostname() string { return e.host }

func (e *Enlace) sub() *config.Map { return e.Cfg.Sub("enlace") }

// Enabled indica si [enlace].enabled está activo.
func (e *Enlace) Enabled() bool { return e.sub().Bool("enabled", true) }

func (e *Enlace) log(event string, fields ...any) {
	if e.audit != nil {
		e.audit.Log(event, fields...)
	}
}

func logf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "[enlace] "+format+"\n", args...)
}

// Start arranca los vigías (portapapeles, música, limpieza) y el socket local.
func (e *Enlace) Start() error {
	if !e.Enabled() {
		return nil
	}
	if e.sub().Bool("portapapeles", true) {
		go e.vigiaPortapapeles()
	}
	go e.vigiaMedia()
	go e.vigiaBLE()
	go e.limpieza()
	return e.startSocket()
}

// ─── Utilidades ──────────────────────────────────────────────────────────────

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// CacheDir es donde se guardan íconos y temporales.
func (e *Enlace) CacheDir() string {
	d := core.ExpandUser(e.sub().String("cache_dir", "/var/lib/apppanda-backend/enlace"))
	_ = os.MkdirAll(d, 0o700)
	return d
}

// sessionEnv es el entorno de la sesión gráfica del usuario: D-Bus de sesión,
// PipeWire y el socket Wayland más reciente (el servicio no los hereda).
func sessionEnv() core.Env {
	rt := core.RuntimeDir()
	env := core.BaseEnv("XDG_RUNTIME_DIR", rt,
		"DBUS_SESSION_BUS_ADDRESS", "unix:path="+filepath.Join(rt, "bus"),
		"LC_ALL", "C.UTF-8")
	if socks := core.WaylandDisplays(); len(socks) > 0 {
		env = env.Set("WAYLAND_DISPLAY", filepath.Base(socks[0]))
	}
	return env
}

func haySesion() bool { return len(core.WaylandDisplays()) > 0 }

// truncRunes corta s a n caracteres.
func truncRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// ─── Notificaciones del escritorio ───────────────────────────────────────────

// Notificar muestra una notificación local. replaces != 0 reemplaza esa.
// Devuelve el id que asignó el servidor de notificaciones (0 si falló).
func Notificar(app, icono, titulo, texto string, replaces uint32, urgente bool) uint32 {
	args := []string{"notify-send", "-p", "-a", app}
	if icono != "" {
		args = append(args, "-i", icono)
	}
	if replaces != 0 {
		args = append(args, "-r", strconv.FormatUint(uint64(replaces), 10))
	}
	if urgente {
		args = append(args, "-u", "critical")
	}
	args = append(args, "--", titulo, texto)
	r := core.Exec(args, 5*time.Second, core.Opts{Env: sessionEnv()})
	if !r.Started() || r.RC != 0 {
		logf("notify-send falló (rc=%d): %s", r.RC, strings.TrimSpace(r.Stderr))
		return 0
	}
	id, err := strconv.ParseUint(strings.TrimSpace(r.Stdout), 10, 32)
	if err != nil {
		return 0
	}
	return uint32(id)
}

// CerrarNotificacion cierra una notificación local por id.
func CerrarNotificacion(id uint32) {
	if id == 0 {
		return
	}
	core.Exec([]string{"gdbus", "call", "--session",
		"--dest", "org.freedesktop.Notifications",
		"--object-path", "/org/freedesktop/Notifications",
		"--method", "org.freedesktop.Notifications.CloseNotification",
		strconv.FormatUint(uint64(id), 10)}, 5*time.Second, core.Opts{Env: sessionEnv(), Discard: true})
}

// limpieza vence avisos y archivos viejos cada minuto.
func (e *Enlace) limpieza() {
	for {
		time.Sleep(time.Minute)
		e.vencer(time.Now())
	}
}

func (e *Enlace) vencer(now time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	keep := e.avisos[:0]
	for _, a := range e.avisos {
		if now.Sub(a.Creado) < avisoTTL {
			keep = append(keep, a)
		}
	}
	e.avisos = keep
	for id, s := range e.salida {
		if now.After(s.Expira) {
			s.cerrar()
			delete(e.salida, id)
		}
	}
}
