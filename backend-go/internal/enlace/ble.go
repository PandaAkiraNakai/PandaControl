package enlace

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

// Proximidad por Bluetooth: el celu emite una baliza BLE con service data
// bajo BleUUID; el contenido son 8 bytes de HMAC-SHA256(clave, minuto Unix)
// y cambia cada minuto, así nadie puede imitarla sin la clave. El PC escucha
// a ratos con BlueZ (D-Bus, sin root) y anota la mejor señal reciente.
// Sirve cuando el celu está en casa sin Wi-Fi: la regla de "misma red local"
// lo daba por lejos.

// BleUUID identifica la baliza de Panda Control.
const BleUUID = "8a1f0f3c-5d6e-4b2a-9c7d-50616e646121"

// Tiempos del escaneo y de la ventana: [enlace] ble_escaneo_s, ble_pausa_s y
// ble_ventana_s. Una detección vale "ventana" segundos; debe ser bastante
// mayor que el hueco máximo entre detecciones o el PC parpadea a "lejos".
func (e *Enlace) bleTiempos() (escaneo, pausa, ventana time.Duration) {
	s := e.sub()
	return time.Duration(s.Int("ble_escaneo_s", 12)) * time.Second,
		time.Duration(s.Int("ble_pausa_s", 3)) * time.Second,
		time.Duration(s.Int("ble_ventana_s", 25)) * time.Second
}

type bleEstado struct {
	mu    sync.Mutex
	rssi  int16
	visto time.Time
}

// ClaveBLE es la clave compartida ([enlace].ble_clave, hex); nil si no hay.
func (e *Enlace) ClaveBLE() []byte {
	k, err := hex.DecodeString(strings.TrimSpace(e.sub().String("ble_clave", "")))
	if err != nil || len(k) < 16 {
		return nil
	}
	return k
}

// CodigoBLE es el contenido de la baliza para un minuto dado.
func CodigoBLE(clave []byte, minuto int64) []byte {
	m := hmac.New(sha256.New, clave)
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(minuto))
	m.Write(b[:])
	return m.Sum(nil)[:8]
}

// codigoValido acepta el minuto actual y los vecinos (relojes desfasados).
func codigoValido(clave, dato []byte, ahora time.Time) bool {
	if len(dato) != 8 {
		return false
	}
	min := ahora.Unix() / 60
	for d := int64(-2); d <= 1; d++ {
		if hmac.Equal(dato, CodigoBLE(clave, min+d)) {
			return true
		}
	}
	return false
}

func (e *Enlace) anotarBLE(rssi int16) {
	e.ble.mu.Lock()
	defer e.ble.mu.Unlock()
	// Dentro de la ventana se queda con la mejor señal.
	_, _, ventana := e.bleTiempos()
	// La última señal manda si la anterior ya tiene más de 5 s: así el RSSI
	// sigue al celu cuando se acerca o se aleja (sirve para desbloquear).
	if time.Since(e.ble.visto) > 5*time.Second || rssi > e.ble.rssi || time.Since(e.ble.visto) > ventana {
		e.ble.rssi = rssi
	}
	e.ble.visto = time.Now()
}

// BleCerca dice si la baliza se vio hace poco con señal suficiente.
func (e *Enlace) BleCerca() (bool, int16, time.Time) {
	e.ble.mu.Lock()
	rssi, visto := e.ble.rssi, e.ble.visto
	e.ble.mu.Unlock()
	_, _, ventana := e.bleTiempos()
	if visto.IsZero() || time.Since(visto) > ventana {
		return false, rssi, visto
	}
	min := int16(e.sub().Int("ble_rssi_min", -90))
	return rssi >= min, rssi, visto
}

// vigiaBLE escanea por la baliza mientras haya clave y adaptador.
func (e *Enlace) vigiaBLE() {
	for {
		if e.ClaveBLE() == nil || !e.sub().Bool("ble", true) {
			time.Sleep(time.Minute)
			continue
		}
		// Tras suspender, el adaptador se reinicia y puede tardar en volver:
		// reintentar pronto para no dejar al PC sin baliza (y bloqueándose).
		if err := e.escanearBLE(); err != nil {
			logf("ble: %v (reintento en 10 s)", err)
		}
		time.Sleep(10 * time.Second)
	}
}

func (e *Enlace) escanearBLE() error {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return err
	}
	defer conn.Close()
	adaptador, err := adaptadorBLE(conn)
	if err != nil {
		return err
	}
	ad := conn.Object("org.bluez", adaptador)
	// Sin filtro por UUID: en la torre (MediaTek) BlueZ no reportaba la
	// baliza con el filtro puesto; se filtra aquí por la service data.
	filtro := map[string]dbus.Variant{
		"Transport":     dbus.MakeVariant("le"),
		"DuplicateData": dbus.MakeVariant(true),
	}
	// BlueZ olvida el filtro cuando el adaptador se apaga (suspensión,
	// reinicio USB, rfkill): sin él, el escaneo sigue "activo" pero no
	// entrega la baliza. Por eso se vuelve a poner antes de cada escaneo.
	ponerFiltro := func() error {
		return ad.Call("org.bluez.Adapter1.SetDiscoveryFilter", 0, filtro).Err
	}
	if err := ponerFiltro(); err != nil {
		return err
	}
	if err := conn.AddMatchSignal(dbus.WithMatchSender("org.bluez")); err != nil {
		return err
	}
	señales := make(chan *dbus.Signal, 64)
	conn.Signal(señales)
	defer conn.RemoveSignal(señales)

	clave := e.ClaveBLE()
	// Dispositivos cuya baliza ya se validó: luego BlueZ solo avisa cambios
	// de RSSI (la service data repetida no genera señal).
	validados := map[dbus.ObjectPath]time.Time{}
	rssiDe := map[dbus.ObjectPath]int16{}
	procesar := func(path dbus.ObjectPath, props map[string]dbus.Variant) {
		if r, ok := props["RSSI"]; ok {
			if x, ok := r.Value().(int16); ok {
				rssiDe[path] = x
				if t, ok := validados[path]; ok && time.Since(t) < 2*time.Minute {
					e.anotarBLE(x)
				}
			}
		}
		sd, ok := props["ServiceData"]
		if !ok {
			return
		}
		m, ok := sd.Value().(map[string]dbus.Variant)
		if !ok {
			return
		}
		v, ok := m[BleUUID]
		if !ok {
			return
		}
		dato, ok := v.Value().([]byte)
		if !ok || !codigoValido(clave, dato, time.Now()) {
			return
		}
		validados[path] = time.Now()
		if x, ok := rssiDe[path]; ok {
			e.anotarBLE(x)
		}
	}
	escanear := func() error {
		if err := ponerFiltro(); err != nil {
			return err
		}
		var objs map[dbus.ObjectPath]map[string]map[string]dbus.Variant
		if conn.Object("org.bluez", "/").Call("org.freedesktop.DBus.ObjectManager.GetManagedObjects", 0).Store(&objs) == nil {
			for p, ifs := range objs {
				if d, ok := ifs["org.bluez.Device1"]; ok {
					if _, ok := d["ServiceData"]; ok {
						procesar(p, d)
					}
				}
			}
		}
		if err := ad.Call("org.bluez.Adapter1.StartDiscovery", 0).Err; err != nil &&
			!strings.Contains(err.Error(), "InProgress") {
			return err
		}
		esc, _, _ := e.bleTiempos()
		fin := time.After(esc)
		for {
			select {
			case s, ok := <-señales:
				if !ok {
					return dbusCerrado{}
				}
				switch s.Name {
				case "org.freedesktop.DBus.ObjectManager.InterfacesAdded":
					if len(s.Body) == 2 {
						path, _ := s.Body[0].(dbus.ObjectPath)
						if ifs, ok := s.Body[1].(map[string]map[string]dbus.Variant); ok {
							if d, ok := ifs["org.bluez.Device1"]; ok {
								procesar(path, d)
							}
						}
					}
				case "org.freedesktop.DBus.Properties.PropertiesChanged":
					if len(s.Body) >= 2 && s.Body[0] == "org.bluez.Device1" {
						if ch, ok := s.Body[1].(map[string]dbus.Variant); ok {
							procesar(s.Path, ch)
						}
					}
				}
			case <-fin:
				_ = ad.Call("org.bluez.Adapter1.StopDiscovery", 0).Err
				return nil
			}
		}
	}
	for e.ClaveBLE() != nil && e.sub().Bool("ble", true) {
		if err := escanear(); err != nil {
			// Adaptador apagado o reiniciándose: vigiaBLE reconecta y lo
			// vuelve a buscar.
			return err
		}
		// Vacía lo que llegó durante la pausa sin bloquear el canal.
		_, pausa, _ := e.bleTiempos()
		limite := time.After(pausa)
	pausa:
		for {
			select {
			case <-señales:
			case <-limite:
				break pausa
			}
		}
		if !conn.Connected() {
			return dbusCerrado{}
		}
	}
	return nil
}

type dbusCerrado struct{}

func (dbusCerrado) Error() string { return "se cerró la conexión con D-Bus" }

// adaptadorBLE busca el primer adaptador Bluetooth encendido.
func adaptadorBLE(conn *dbus.Conn) (dbus.ObjectPath, error) {
	var objs map[dbus.ObjectPath]map[string]map[string]dbus.Variant
	err := conn.Object("org.bluez", "/").Call("org.freedesktop.DBus.ObjectManager.GetManagedObjects", 0).Store(&objs)
	if err != nil {
		return "", err
	}
	for p, ifs := range objs {
		if a, ok := ifs["org.bluez.Adapter1"]; ok {
			if on, ok := a["Powered"].Value().(bool); ok && on {
				return p, nil
			}
		}
	}
	return "", sinAdaptador{}
}

type sinAdaptador struct{}

func (sinAdaptador) Error() string { return "no hay adaptador Bluetooth encendido" }
