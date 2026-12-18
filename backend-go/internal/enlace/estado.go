package enlace

import (
	"fmt"
	"net"
	"strings"
	"time"

	"apppanda/internal/core"
	"apppanda/internal/media"
	"apppanda/internal/pyjson"
)

// EstadoCelu es lo último que reportó el celu.
type EstadoCelu struct {
	Nombre     string
	Bateria    int // -1 = desconocida
	Cargando   bool
	IPs        []string
	Visto      time.Time
	avisoBajo  bool // ya se avisó la batería baja en esta descarga
	avisoLleno bool
}

const bateriaBaja = 15

// ActualizarCelu guarda el estado que manda el celu y avisa en el escritorio
// si la batería cruza el umbral bajo o termina de cargar.
func (e *Enlace) ActualizarCelu(nombre string, bateria int, cargando bool, ips []string) {
	limpias := make([]string, 0, len(ips))
	for _, ip := range ips {
		if p := net.ParseIP(strings.TrimSpace(ip)); p != nil && p.To4() != nil && len(limpias) < 16 {
			limpias = append(limpias, p.String())
		}
	}
	e.mu.Lock()
	c := &e.celu
	if nombre != "" {
		c.Nombre = truncRunes(nombre, 60)
	}
	avisarBajo, avisarLleno := false, false
	if bateria >= 0 && bateria <= 100 {
		if cargando || bateria > bateriaBaja+5 {
			c.avisoBajo = false
		}
		if !cargando || bateria < 95 {
			c.avisoLleno = false
		}
		if !cargando && bateria <= bateriaBaja && !c.avisoBajo && c.Bateria != -1 {
			c.avisoBajo, avisarBajo = true, true
		}
		if cargando && bateria >= 100 && !c.avisoLleno && c.Bateria >= 0 && c.Bateria < 100 {
			c.avisoLleno, avisarLleno = true, true
		}
		c.Bateria = bateria
		c.Cargando = cargando
	}
	// Sin batería en el reporte (el celu aún no la conocía): se conserva la
	// última conocida. Los reportes llegan en paralelo y uno sin dato podía
	// pisar al bueno.
	if ips != nil {
		c.IPs = limpias
	}
	c.Visto = time.Now()
	nom := c.Nombre
	e.mu.Unlock()
	if nom == "" {
		nom = "Celu"
	}
	if avisarBajo && haySesion() {
		Notificar("Panda Control", "battery-caution", nom+": batería baja",
			fmt.Sprintf("Queda %d %%", bateria), 0, true)
	}
	if avisarLleno && haySesion() {
		Notificar("Panda Control", "battery-full-charged", nom+": carga completa", "100 %", 0, false)
	}
}

// subredesLocales son las redes IPv4 de las interfaces del PC que cuentan
// para la proximidad (sin loopback, Tailscale, Docker ni puentes virtuales).
func subredesLocales() []*net.IPNet {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []*net.IPNet
	for _, it := range ifs {
		n := it.Name
		if it.Flags&net.FlagUp == 0 || it.Flags&net.FlagLoopback != 0 ||
			strings.HasPrefix(n, "tailscale") || strings.HasPrefix(n, "docker") ||
			strings.HasPrefix(n, "br-") || strings.HasPrefix(n, "veth") ||
			strings.HasPrefix(n, "virbr") || strings.HasPrefix(n, "vnet") {
			continue
		}
		addrs, _ := it.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil {
				out = append(out, ipn)
			}
		}
	}
	return out
}

// Cerca dice si el celu está en la misma red local que el PC (y conectado
// al daemon ahora mismo), con el motivo.
func (e *Enlace) Cerca() (bool, string) {
	ok, motivo := e.cerca(subredesLocales())
	if ok {
		return ok, motivo
	}
	// Bluetooth: cubre el celu en casa sin Wi-Fi (o con la red caída).
	if b, rssi, _ := e.BleCerca(); b {
		return true, fmt.Sprintf("baliza Bluetooth a %d dBm", rssi)
	}
	return false, motivo
}

func (e *Enlace) cerca(redes []*net.IPNet) (bool, string) {
	e.mu.Lock()
	ips := append([]string(nil), e.celu.IPs...)
	visto := e.celu.Visto
	e.mu.Unlock()
	if e.pub.SubscriberCount() == 0 {
		return false, "el celu no está conectado a Panda Control"
	}
	if visto.IsZero() {
		return false, "el celu aún no reportó su red"
	}
	for _, s := range ips {
		ip := net.ParseIP(s)
		for _, r := range redes {
			if ip != nil && r.Contains(ip) {
				return true, "misma red local (" + s + ")"
			}
		}
	}
	if len(ips) == 0 {
		return false, "conectado solo por datos móviles/Tailscale"
	}
	return false, "en otra red (" + strings.Join(ips, ", ") + ")"
}

// EstadoObj es el estado del celu para `panda celu` y la API.
func (e *Enlace) EstadoObj() *pyjson.Obj {
	cerca, motivo := e.Cerca()
	e.mu.Lock()
	c := e.celu
	e.mu.Unlock()
	ips := make([]any, 0, len(c.IPs))
	for _, ip := range c.IPs {
		ips = append(ips, ip)
	}
	var visto any
	if !c.Visto.IsZero() {
		visto = c.Visto.Unix()
	}
	var bat any
	if c.Bateria >= 0 && !c.Visto.IsZero() {
		bat = c.Bateria
	}
	bleOk, bleRSSI, bleVisto := e.BleCerca()
	var bleR, bleV any
	if !bleVisto.IsZero() {
		bleR, bleV = int(bleRSSI), bleVisto.Unix()
	}
	return pyjson.New(
		"ble_cerca", bleOk,
		"ble_rssi", bleR,
		"ble_visto", bleV,
		"nombre", c.Nombre,
		"conectado", e.pub.SubscriberCount() > 0,
		"bateria", bat,
		"cargando", c.Cargando,
		"ips", ips,
		"visto", visto,
		"cerca", cerca,
		"motivo", motivo,
	)
}

// ─── Buscar ──────────────────────────────────────────────────────────────────

// SonarCelu hace sonar el celu. Devuelve false si no está conectado.
func (e *Enlace) SonarCelu() bool {
	if !e.ritmo.permite("sonar-celu", 3, time.Minute) {
		return false
	}
	if e.pub.SubscriberCount() == 0 {
		return false
	}
	e.pub.Publish("sonar", pyjson.New("hostname", e.host))
	e.log("enlace_sonar_celu")
	return true
}

// SonarPC hace sonar el PC unos segundos (el celu lo está buscando).
func (e *Enlace) SonarPC() string {
	if !e.ritmo.permite("sonar-pc", 1, 15*time.Second) {
		return "espera unos segundos antes de volver a hacerlo sonar"
	}
	if !haySesion() {
		return "sin sesión gráfica"
	}
	sonido := "/usr/share/sounds/freedesktop/stereo/alarm-clock-elapsed.oga"
	if !core.Exists(sonido) {
		sonido = "/usr/share/sounds/freedesktop/stereo/complete.oga"
	}
	go func() {
		Notificar("Panda Control", "phone", "Te están buscando", "El celu hizo sonar este PC", 0, true)
		fin := time.Now().Add(10 * time.Second)
		for time.Now().Before(fin) {
			r := core.Exec([]string{"paplay", sonido}, 8*time.Second, core.Opts{Env: sessionEnv(), Discard: true})
			if !r.Started() || r.RC != 0 {
				break
			}
		}
	}()
	e.log("enlace_sonar_pc")
	return "ok"
}

// ─── Llamadas ────────────────────────────────────────────────────────────────

// Llamada pausa la música que suena cuando entra o empieza una llamada y la
// reanuda al colgar (solo los reproductores que pausó).
func (e *Enlace) Llamada(estado string) string {
	e.llamadaMu.Lock()
	defer e.llamadaMu.Unlock()
	switch estado {
	case "sonando", "en_curso":
		e.mu.Lock()
		ya := len(e.pausadosLlamada) > 0
		e.mu.Unlock()
		if ya {
			return "ok"
		}
		var pausados []string
		for _, p := range media.MprisPlayers(e.Cfg) {
			rc, out, _ := media.PlayerctlRun([]string{"-p", p, "status"}, 3*time.Second)
			if rc == 0 && strings.TrimSpace(out) == "Playing" {
				if rc, _, _ := media.PlayerctlRun([]string{"-p", p, "pause"}, 3*time.Second); rc == 0 {
					pausados = append(pausados, p)
				}
			}
		}
		e.mu.Lock()
		e.pausadosLlamada = pausados
		e.mu.Unlock()
		// Si el "libre" se pierde (celu sin datos al colgar), reanudar igual
		// a las 2 h para que la música no quede pausada para siempre.
		if len(pausados) > 0 {
			if e.llamadaTimer != nil {
				e.llamadaTimer.Stop()
			}
			e.llamadaTimer = time.AfterFunc(2*time.Hour, func() { e.Llamada("libre") })
		}
		e.log("enlace_llamada", "estado", estado, "pausados", len(pausados))
	case "libre":
		if e.llamadaTimer != nil {
			e.llamadaTimer.Stop()
			e.llamadaTimer = nil
		}
		e.mu.Lock()
		pausados := e.pausadosLlamada
		e.pausadosLlamada = nil
		e.mu.Unlock()
		for _, p := range pausados {
			media.PlayerctlRun([]string{"-p", p, "play"}, 3*time.Second)
		}
		e.log("enlace_llamada", "estado", estado, "reanudados", len(pausados))
	default:
		return "estado inválido"
	}
	return "ok"
}
