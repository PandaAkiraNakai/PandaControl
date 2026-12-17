package enlace

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
)

// NotifCelu es una notificación que llegó del celu.
type NotifCelu struct {
	Clave   string // StatusBarNotification.key (identifica la notificación)
	App     string // nombre visible de la app ("WhatsApp")
	Paquete string // com.whatsapp
	Titulo  string
	Texto   string
	Icono   string // PNG en base64 (opcional)
}

var paqueteRe = regexp.MustCompile(`^[A-Za-z0-9_.]{1,150}$`)

// iconoPNG guarda el ícono de la app en la caché y devuelve la ruta. El
// nombre sale del hash del contenido: el mismo ícono no se reescribe.
func (e *Enlace) iconoPNG(paquete, b64 string) string {
	if b64 == "" || len(b64) > 512*1024 {
		return ""
	}
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(data) < 8 || string(data[1:4]) != "PNG" {
		return ""
	}
	if !paqueteRe.MatchString(paquete) {
		paquete = "app"
	}
	sum := sha256.Sum256(data)
	dir := filepath.Join(e.CacheDir(), "iconos")
	_ = os.MkdirAll(dir, 0o700)
	p := filepath.Join(dir, paquete+"-"+hex.EncodeToString(sum[:6])+".png")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		return ""
	}
	return p
}

// MostrarNotifCelu dibuja (o actualiza) una notificación del celu en el
// escritorio. Devuelve false si está desactivado o no hay sesión.
func (e *Enlace) MostrarNotifCelu(n NotifCelu) bool {
	if !e.sub().Bool("notificaciones", true) || !haySesion() {
		return false
	}
	app := truncRunes(n.App, 60)
	if app == "" {
		app = "Celu"
	}
	titulo := truncRunes(n.Titulo, 200)
	texto := truncRunes(n.Texto, 1000)
	if titulo == "" {
		titulo = app
	}
	icono := e.iconoPNG(n.Paquete, n.Icono)
	if icono == "" {
		icono = "phone"
	}
	clave := truncRunes(n.Clave, 300)
	e.mu.Lock()
	prev := e.notifIDs[clave]
	e.mu.Unlock()
	id := Notificar(app, icono, titulo, texto, prev, false)
	if id != 0 && clave != "" {
		e.mu.Lock()
		e.notifIDs[clave] = id
		// Tope: si el celu nunca avisa que se quitaron, no crecer sin fin.
		if len(e.notifIDs) > 500 {
			for k := range e.notifIDs {
				delete(e.notifIDs, k)
				if len(e.notifIDs) <= 400 {
					break
				}
			}
		}
		e.mu.Unlock()
	}
	return id != 0
}

// QuitarNotifCelu cierra en el escritorio la notificación que se descartó en
// el celu.
func (e *Enlace) QuitarNotifCelu(clave string) bool {
	e.mu.Lock()
	id, ok := e.notifIDs[clave]
	delete(e.notifIDs, clave)
	e.mu.Unlock()
	if ok {
		CerrarNotificacion(id)
	}
	return ok
}
