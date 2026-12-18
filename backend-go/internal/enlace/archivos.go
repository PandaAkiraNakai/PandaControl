package enlace

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"apppanda/internal/core"
	"apppanda/internal/pyjson"
)

const salidaTTL = time.Hour

// Saliente es un archivo que el PC ofrece al celu. Se guarda el descriptor
// abierto (llega por SCM_RIGHTS desde `panda enviar`), así el daemon no
// necesita permisos sobre la ruta ni ver el /tmp del usuario.
type Saliente struct {
	ID     string
	Nombre string
	Tamano int64
	Mime   string
	F      *os.File
	Creado time.Time
	Expira time.Time
	Bajado bool
}

func (s *Saliente) obj(host string) *pyjson.Obj {
	return pyjson.New("id", s.ID, "name", s.Nombre, "size", s.Tamano, "mime", s.Mime,
		"hostname", host)
}

func (s *Saliente) cerrar() {
	if s.F != nil {
		_ = s.F.Close()
	}
}

func (e *Enlace) ordenSalida() []*Saliente {
	out := make([]*Saliente, 0, len(e.salida))
	for _, s := range e.salida {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Creado.Before(out[j].Creado) })
	return out
}

// nombreSeguro deja solo el nombre base, sin separadores ni controles.
func nombreSeguro(n string) string {
	n = filepath.Base(strings.ReplaceAll(n, "\\", "/"))
	n = strings.Map(func(r rune) rune {
		// Controles, '/' y marcas de dirección (RLO y compañía disfrazaban
		// "foto‮gpj.exe" como "fotoexe.jpg").
		if r < 0x20 || r == 0x7f || r == '/' || (r >= 0x202A && r <= 0x202E) ||
			(r >= 0x2066 && r <= 0x2069) || r == 0x200E || r == 0x200F || r == 0x061C {
			return -1
		}
		return r
	}, n)
	n = strings.TrimSpace(n)
	if n == "" || n == "." || n == ".." || !utf8.ValidString(n) {
		return ""
	}
	if len(n) > 200 {
		ext := filepath.Ext(n)
		if len(ext) > 20 {
			ext = ""
		}
		n = truncRunes(strings.TrimSuffix(n, ext), 180) + ext
	}
	return n
}

// Ofrecer registra un archivo abierto para el celu y lo anuncia.
func (e *Enlace) Ofrecer(f *os.File, nombre string) (*Saliente, error) {
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s no es un archivo normal", nombre)
	}
	nombre = nombreSeguro(nombre)
	if nombre == "" {
		nombre = "archivo"
	}
	now := time.Now()
	s := &Saliente{ID: newID(), Nombre: nombre, Tamano: st.Size(), Mime: core.GuessType(nombre),
		F: f, Creado: now, Expira: now.Add(salidaTTL)}
	if s.Mime == "" {
		s.Mime = "application/octet-stream"
	}
	e.mu.Lock()
	e.salida[s.ID] = s
	e.mu.Unlock()
	e.pub.Publish("archivo", s.obj(e.host))
	e.log("enlace_archivo_ofrecido", "id", s.ID, "name", s.Nombre, "size", s.Tamano)
	return s, nil
}

// Saliente busca un archivo ofrecido vigente.
func (e *Enlace) Saliente(id string) *Saliente {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.salida[id]
	if s == nil || time.Now().After(s.Expira) {
		return nil
	}
	// Una descarga en curso no debe quedarse sin archivo porque venció justo.
	if min := time.Now().Add(30 * time.Minute); s.Expira.Before(min) {
		s.Expira = min
	}
	return s
}

// MarcarBajado anota que el celu terminó de bajar el archivo (deja de
// reenviarse al reconectar; sigue disponible hasta que vence).
func (e *Enlace) MarcarBajado(id string) {
	e.mu.Lock()
	if s := e.salida[id]; s != nil {
		s.Bajado = true
	}
	e.mu.Unlock()
	e.log("enlace_archivo_bajado", "id", id)
}

// ─── Celu → PC ───────────────────────────────────────────────────────────────

// Descargas es la carpeta donde caen los archivos del celu.
func (e *Enlace) Descargas() string {
	return core.ExpandUser(e.sub().String("descargas", "~/Descargas"))
}

// MaxSubida es el tope de una subida desde el celu.
func (e *Enlace) MaxSubida() int64 {
	return int64(e.sub().Int("max_subida_mb", 2048)) * 1024 * 1024
}

// Recibir guarda en Descargas un archivo que manda el celu, sin pisar nada:
// si el nombre existe agrega " (2)", " (3)"... Devuelve la ruta final.
func (e *Enlace) Recibir(nombre string, r io.Reader, largo int64) (string, error) {
	nombre = nombreSeguro(nombre)
	if nombre == "" {
		return "", fmt.Errorf("nombre inválido")
	}
	if largo <= 0 || largo > e.MaxSubida() {
		return "", fmt.Errorf("tamaño inválido (máx %d MB)", e.MaxSubida()/(1024*1024))
	}
	dir := e.Descargas()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	// Deja siempre al menos 2 GiB libres en el disco.
	var fs syscall.Statfs_t
	if err := syscall.Statfs(dir, &fs); err == nil {
		libre := int64(fs.Bavail) * int64(fs.Bsize)
		if largo > libre-(2<<30) {
			return "", fmt.Errorf("no hay espacio suficiente en %s", dir)
		}
	}
	tmp, err := os.CreateTemp(dir, ".panda-*.part")
	if err != nil {
		return "", err
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()
	n, err := io.Copy(tmp, io.LimitReader(r, largo))
	if err != nil {
		return "", err
	}
	if n != largo {
		return "", fmt.Errorf("subida incompleta (%d de %d bytes)", n, largo)
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	base, ext := core.Splitext(nombre)
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := 1; i < 1000; i++ {
		cand := nombre
		if i > 1 {
			cand = fmt.Sprintf("%s (%d)%s", base, i, ext)
		}
		dst := filepath.Join(dir, cand)
		// Link + remove: falla si el destino ya existe (no pisa nada).
		if err := os.Link(tmp.Name(), dst); err == nil {
			_ = os.Chmod(dst, 0o644)
			return dst, nil
		} else if !os.IsExist(err) {
			return "", err
		}
	}
	return "", fmt.Errorf("demasiados archivos con ese nombre")
}

// AvisarRecibidos muestra en el escritorio qué llegó del celu.
func (e *Enlace) AvisarRecibidos(rutas []string) {
	if len(rutas) == 0 || !haySesion() {
		return
	}
	nombres := make([]string, 0, len(rutas))
	for _, r := range rutas {
		nombres = append(nombres, filepath.Base(r))
	}
	titulo := "Recibido del celu"
	if len(rutas) > 1 {
		titulo = fmt.Sprintf("%d archivos del celu", len(rutas))
	}
	Notificar("Panda Control", "document-save", titulo,
		strings.Join(nombres, "\n")+"\n→ "+e.Descargas(), 0, false)
}

// AbrirURL abre un enlace compartido desde el celu en el navegador del PC.
func (e *Enlace) AbrirURL(u string) string {
	u = strings.TrimSpace(u)
	if len(u) > 4096 || !(strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://")) ||
		strings.ContainsAny(u, " \n\r\t") {
		return "solo enlaces http(s)"
	}
	if !haySesion() {
		return "sin sesión gráfica"
	}
	// systemd-run --user: el navegador queda fuera del cgroup del daemon y no
	// muere si el servicio se reinicia.
	r := core.Exec([]string{"systemd-run", "--user", "--quiet", "--collect", "--", "xdg-open", u},
		10*time.Second, core.Opts{Env: sessionEnv(), Discard: true})
	if !r.Started() || r.RC != 0 {
		return "xdg-open falló"
	}
	e.log("enlace_abrir", "url", truncRunes(u, 200))
	return "ok"
}
