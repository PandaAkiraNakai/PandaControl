// Package stream deja el PC listo para que Moonlight se conecte a su Sunshine:
// informa si Sunshine corre, con qué identidad y qué apps ofrece, y lo prepara
// (desbloquea la sesión gráfica y arranca el servicio de usuario si hace falta).
//
// La transmisión la hacen Sunshine y Moonlight; aquí solo se evitan los pasos
// a mano previos. Configuración opcional en [stream]:
//
//	unidad     = "app-dev.lizardbyte.app.Sunshine.service"  (servicio de usuario)
//	config_dir = "~/.config/sunshine"
//	assets_dir = "/usr/share/sunshine"                      (SUNSHINE_ASSETS_DIR)
//	puerto     = 47989                                      (HTTP de Sunshine)
package stream

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"apppanda/internal/config"
	"apppanda/internal/core"
	"apppanda/internal/pyjson"
)

const (
	unidadDef = "app-dev.lizardbyte.app.Sunshine.service"
	dirDef    = "~/.config/sunshine"
	assetsDef = "/usr/share/sunshine"
	puertoDef = 47989
)

// Hooks reemplazables en tests.
var (
	SessionState  func() *pyjson.Obj
	ExecuteUnlock func() string
	// Escuchando dice si Sunshine acepta conexiones en el puerto dado.
	Escuchando = escuchando
	// IniciarUnidad arranca el servicio de usuario de Sunshine.
	IniciarUnidad = iniciarUnidad
	espera        = 500 * time.Millisecond
	intentos      = 40 // 20 s para que Sunshine abra su puerto
)

type ajustes struct {
	unidad string
	dir    string
	assets string
	puerto int
}

func leerAjustes(cfg *config.Map) ajustes {
	s := cfg.Sub("stream")
	return ajustes{
		unidad: s.String("unidad", unidadDef),
		dir:    core.ExpandUser(s.String("config_dir", dirDef)),
		assets: s.String("assets_dir", assetsDef),
		puerto: s.Int("puerto", puertoDef),
	}
}

func escuchando(puerto int) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(puerto)), 500*time.Millisecond)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

func iniciarUnidad(unidad string) string {
	env := core.BaseEnv("XDG_RUNTIME_DIR", core.RuntimeDir(), "LC_ALL", "C")
	r := core.Exec([]string{"systemctl", "--user", "start", unidad}, 20*time.Second, core.Opts{Env: env})
	switch {
	case r.Timeout:
		return "timeout arrancando " + unidad
	case r.NotFound, r.Err != nil:
		return "systemctl no encontrado"
	case r.RC != 0:
		if msg := firstLine(r.Stderr); msg != "" {
			return msg
		}
		return fmt.Sprintf("systemctl --user start %s: exit %d", unidad, r.RC)
	}
	return "ok"
}

func firstLine(s string) string {
	for i, ch := range s {
		if ch == '\n' {
			return s[:i]
		}
	}
	return s
}

// uniqueID lee la identidad del host (Moonlight la guarda como UUID del PC).
func uniqueID(dir string) string {
	raw, err := os.ReadFile(filepath.Join(dir, "sunshine_state.json"))
	if err != nil {
		return ""
	}
	var st struct {
		Root struct {
			UniqueID string `json:"uniqueid"`
		} `json:"root"`
	}
	if json.Unmarshal(raw, &st) != nil {
		return ""
	}
	return st.Root.UniqueID
}

// imagenValida replica validate_app_image_path de Sunshine: devuelve la ruta
// del PNG que Sunshine usaría, o "" si cae en la imagen por defecto.
func imagenValida(img, assets string) string {
	if img == "" || strings.ToLower(filepath.Ext(img)) != ".png" {
		return ""
	}
	esPNG := func(p string) bool {
		f, err := os.Open(p)
		if err != nil {
			return false
		}
		defer f.Close()
		head := make([]byte, 8)
		n, _ := f.Read(head)
		return n == 8 && bytes.Equal(head, []byte("\x89PNG\r\n\x1a\n"))
	}
	if p := filepath.Join(assets, img); core.Exists(p) {
		if esPNG(p) {
			return p
		}
		return ""
	}
	if img == "./assets/steam.png" {
		return filepath.Join(assets, "steam.png")
	}
	if core.Exists(img) && esPNG(img) {
		return img
	}
	return ""
}

// idsApp replica calculate_app_id de Sunshine: CRC32 del nombre más el
// SHA-256 (hex) de su imagen, llevado a int32 positivo. El segundo valor suma
// el índice y se usa solo si el primero ya lo tomó otra app.
func idsApp(nombre, img string, indice int, assets string) (string, string) {
	base := nombre
	if p := imagenValida(img, assets); p != "" {
		if raw, err := os.ReadFile(p); err == nil {
			sum := sha256.Sum256(raw)
			base += hex.EncodeToString(sum[:])
		} else {
			base += p
		}
	}
	id := func(s string) string {
		v := int64(int32(crc32.ChecksumIEEE([]byte(s))))
		if v < 0 {
			v = -v
		}
		return strconv.FormatInt(v, 10)
	}
	return id(base), id(base + strconv.Itoa(indice))
}

// apps lista las apps de apps.json, en el orden de Sunshine y con el mismo ID
// que Sunshine les da: así Moonlight abre la app exacta aunque su caché de la
// lista de apps esté vieja (con el nombre podía abrir otra).
func apps(dir, assets string) []*pyjson.Obj {
	out := []*pyjson.Obj{}
	raw, err := os.ReadFile(filepath.Join(dir, "apps.json"))
	if err != nil {
		return out
	}
	var a struct {
		Apps []struct {
			Name  string `json:"name"`
			Image string `json:"image-path"`
		} `json:"apps"`
	}
	if json.Unmarshal(raw, &a) != nil {
		return out
	}
	usados := map[string]bool{}
	for i, x := range a.Apps {
		sinIndice, conIndice := idsApp(x.Name, x.Image, i, assets)
		id := sinIndice
		if usados[id] {
			id = conIndice
		}
		usados[id] = true
		if x.Name != "" {
			out = append(out, pyjson.New("nombre", x.Name, "id", id))
		}
	}
	return out
}

func sesion() any {
	if SessionState == nil {
		return nil
	}
	if s := SessionState(); s != nil {
		return s.GetOr("state", nil)
	}
	return nil
}

// Estado: {instalado, activo, uniqueid, host, puerto, sesion, apps}.
func Estado(cfg *config.Map) *pyjson.Obj {
	a := leerAjustes(cfg)
	host, _ := os.Hostname()
	return pyjson.New(
		"instalado", core.Which("sunshine") || core.IsDir(a.dir),
		"activo", Escuchando(a.puerto),
		"uniqueid", uniqueID(a.dir),
		"host", host,
		"puerto", a.puerto,
		"sesion", sesion(),
		"apps", apps(a.dir, a.assets),
	)
}

// Preparar desbloquea la sesión (sin sesión gráfica Sunshine no arranca) y
// levanta Sunshine si no está escuchando. result = "ok" o el motivo del fallo.
func Preparar(cfg *config.Map) *pyjson.Obj {
	a := leerAjustes(cfg)
	pasos := []string{}
	fallo := func(msg string) *pyjson.Obj {
		return Estado(cfg).Set("result", msg).Set("pasos", pasos)
	}

	if st := sesion(); st != "unlocked" {
		if ExecuteUnlock == nil {
			return fallo("no se puede desbloquear la sesión desde aquí")
		}
		if r := ExecuteUnlock(); r != "ok" {
			return fallo("desbloquear: " + r)
		}
		pasos = append(pasos, "sesión desbloqueada")
	}

	if !Escuchando(a.puerto) {
		if r := IniciarUnidad(a.unidad); r != "ok" {
			return fallo("Sunshine: " + r)
		}
		listo := false
		for i := 0; i < intentos; i++ {
			if Escuchando(a.puerto) {
				listo = true
				break
			}
			time.Sleep(espera)
		}
		if !listo {
			return fallo("Sunshine arrancó pero no abrió el puerto " + strconv.Itoa(a.puerto))
		}
		pasos = append(pasos, "Sunshine iniciado")
	}
	return Estado(cfg).Set("result", "ok").Set("pasos", pasos)
}
