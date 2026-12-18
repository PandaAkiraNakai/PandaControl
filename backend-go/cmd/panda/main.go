// Comando panda: herramientas locales del Enlace de Panda Control (el
// reemplazo de kdeconnect-cli). Habla con apppanda-backend por su socket unix.
//
//	panda avisar [-t título] mensaje     (o el mensaje por stdin)
//	panda celu [--json]                  batería, red y si está cerca
//	panda sonar                          hace sonar el celu
//	panda enviar archivo...              manda archivos al celu
//	panda portapapeles [texto]           manda texto al portapapeles del celu
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"apppanda/internal/enlace"
)

const ayuda = `panda — Enlace de Panda Control con el celu

  panda avisar [-t título] mensaje   manda un aviso al celu (o el mensaje por stdin)
  panda celu [--json]                estado del celu: batería, red, cerca/lejos
  panda sonar                        hace sonar el celu para encontrarlo
  panda enviar archivo...            manda archivos al celu (Descargas/PandaControl)
  panda portapapeles [texto]         pone texto en el portapapeles del celu (o stdin)

Variable PANDA_SOCKET: ruta del socket (si no, se busca sola).
Salida: 0 bien, 1 error, 2 uso incorrecto.`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, ayuda)
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "avisar":
		err = avisar(args)
	case "celu", "estado":
		err = celu(args)
	case "sonar":
		err = simple(enlace.Peticion{Cmd: "sonar"}, "Sonando en el celu.")
	case "enviar":
		err = enviar(args)
	case "portapapeles", "clip":
		err = portapapeles(args)
	case "-h", "--help", "ayuda", "help":
		fmt.Println(ayuda)
		return
	default:
		fmt.Fprintf(os.Stderr, "panda: comando desconocido %q\n\n%s\n", cmd, ayuda)
		os.Exit(2)
	}
	if err != nil {
		var u usoError
		if errors.As(err, &u) {
			fmt.Fprintf(os.Stderr, "panda %s: %v\n", cmd, err)
			os.Exit(2)
		}
		fmt.Fprintf(os.Stderr, "panda %s: %v\n", cmd, err)
		os.Exit(1)
	}
}

type usoError struct{ msg string }

func (u usoError) Error() string { return u.msg }

// ─── Socket ──────────────────────────────────────────────────────────────────

func candidatos() []string {
	if p := os.Getenv("PANDA_SOCKET"); p != "" {
		return []string{p}
	}
	// Solo el socket del sistema y el del propio usuario (no se buscan los de
	// otros usuarios). Root, en un PC con el agente de usuario, usa
	// PANDA_SOCKET o el /run/user/<uid> del dueño de la sesión.
	c := []string{"/run/apppanda/enlace.sock"}
	rt := os.Getenv("XDG_RUNTIME_DIR")
	if rt == "" {
		rt = fmt.Sprintf("/run/user/%d", os.Getuid())
	}
	return append(c, filepath.Join(rt, "apppanda", "enlace.sock"))
}

func conectar() (*net.UnixConn, error) {
	var ultimo error = errors.New("no se encontró el socket del Enlace (¿corre apppanda-backend?)")
	for _, p := range candidatos() {
		if _, err := os.Stat(p); err != nil {
			continue
		}
		c, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: p, Net: "unix"})
		if err == nil {
			_ = c.SetDeadline(time.Now().Add(30 * time.Second))
			return c, nil
		}
		ultimo = fmt.Errorf("%s: %w", p, err)
	}
	return nil, ultimo
}

func pedir(p enlace.Peticion, fds []int) (*enlace.Respuesta, error) {
	c, err := conectar()
	if err != nil {
		return nil, err
	}
	defer c.Close()
	b, _ := json.Marshal(p)
	b = append(b, '\n')
	var oob []byte
	if len(fds) > 0 {
		oob = syscall.UnixRights(fds...)
	}
	// Un socket stream puede aceptar solo parte del mensaje: los descriptores
	// van con el primer tramo y el resto se manda con Write (antes, un texto
	// de más de ~200 KB quedaba a medias y el daemon esperaba 30 s).
	n, _, err := c.WriteMsgUnix(b, oob, nil)
	if err != nil {
		return nil, err
	}
	for n < len(b) {
		m, err := c.Write(b[n:])
		if err != nil {
			return nil, err
		}
		n += m
	}
	var r enlace.Respuesta
	if err := json.NewDecoder(c).Decode(&r); err != nil {
		return nil, fmt.Errorf("respuesta inválida del daemon: %w", err)
	}
	if !r.OK {
		return &r, errors.New(r.Error)
	}
	return &r, nil
}

func simple(p enlace.Peticion, ok string) error {
	if _, err := pedir(p, nil); err != nil {
		return err
	}
	fmt.Println(ok)
	return nil
}

func stdinTexto() string {
	st, err := os.Stdin.Stat()
	if err != nil || st.Mode()&os.ModeCharDevice != 0 {
		return ""
	}
	b, _ := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
	return strings.TrimRight(string(b), "\n")
}

// ─── Comandos ────────────────────────────────────────────────────────────────

func avisar(args []string) error {
	fs := flag.NewFlagSet("avisar", flag.ContinueOnError)
	titulo := fs.String("t", "", "título (por defecto el nombre del PC)")
	// -p y -g se aceptan por compatibilidad con el viejo avisar (ntfy).
	fs.String("p", "", "")
	fs.String("g", "", "")
	fs.SetOutput(io.Discard)
	if err := fs.Parse(args); err != nil {
		return usoError{"uso: panda avisar [-t título] mensaje"}
	}
	msg := strings.Join(fs.Args(), " ")
	if msg == "" {
		msg = stdinTexto()
	}
	if strings.TrimSpace(msg) == "" {
		return usoError{"falta el mensaje"}
	}
	r, err := pedir(enlace.Peticion{Cmd: "avisar", Titulo: *titulo, Texto: msg}, nil)
	if err != nil {
		return err
	}
	if r.Entregado != nil && !*r.Entregado {
		fmt.Fprintln(os.Stderr, "panda avisar: el celu no está conectado; el aviso queda en cola (24 h) y llega al reconectar")
	}
	return nil
}

func celu(args []string) error {
	asJSON := len(args) > 0 && (args[0] == "--json" || args[0] == "-j")
	r, err := pedir(enlace.Peticion{Cmd: "celu"}, nil)
	if err != nil {
		return err
	}
	c := r.Celu
	if asJSON {
		b, _ := json.MarshalIndent(c, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	nombre, _ := c["nombre"].(string)
	if nombre == "" {
		nombre = "Celu"
	}
	conectado, _ := c["conectado"].(bool)
	fmt.Printf("%s: %s\n", nombre, map[bool]string{true: "conectado", false: "desconectado"}[conectado])
	if b, ok := c["bateria"].(float64); ok {
		estado := ""
		if carg, _ := c["cargando"].(bool); carg {
			estado = " (cargando)"
		}
		fmt.Printf("Batería: %.0f %%%s\n", b, estado)
	}
	cerca, _ := c["cerca"].(bool)
	motivo, _ := c["motivo"].(string)
	fmt.Printf("Proximidad: %s — %s\n", map[bool]string{true: "CERCA", false: "LEJOS"}[cerca], motivo)
	return nil
}

func enviar(args []string) error {
	if len(args) == 0 {
		return usoError{"uso: panda enviar archivo..."}
	}
	var fds []int
	var nombres []string
	var files []*os.File
	defer func() {
		for _, f := range files {
			_ = f.Close()
		}
	}()
	for _, a := range args {
		f, err := os.Open(a)
		if err != nil {
			return err
		}
		files = append(files, f)
		st, err := f.Stat()
		if err != nil {
			return err
		}
		if st.IsDir() {
			return fmt.Errorf("%s es una carpeta (las carpetas no se mandan)", a)
		}
		if !st.Mode().IsRegular() {
			return fmt.Errorf("%s no es un archivo normal", a)
		}
		fds = append(fds, int(f.Fd()))
		nombres = append(nombres, filepath.Base(a))
	}
	// De a lotes: el daemon acepta hasta 64 descriptores por petición.
	const lote = 50
	total, conectado := 0, true
	for i := 0; i < len(fds); i += lote {
		j := min(i+lote, len(fds))
		r, err := pedir(enlace.Peticion{Cmd: "enviar", Nombres: nombres[i:j]}, fds[i:j])
		if err != nil {
			if total > 0 {
				return fmt.Errorf("%w (ya se habían ofrecido %d)", err, total)
			}
			return err
		}
		total += len(r.IDs)
		if r.Entregado != nil && !*r.Entregado {
			conectado = false
		}
	}
	fmt.Printf("%d archivo(s) ofrecido(s) al celu (disponibles 1 h).\n", total)
	if !conectado {
		fmt.Fprintln(os.Stderr, "El celu no está conectado: los bajará al reconectar.")
	}
	return nil
}

func portapapeles(args []string) error {
	txt := strings.Join(args, " ")
	if txt == "" {
		txt = stdinTexto()
	}
	if txt == "" {
		return usoError{"uso: panda portapapeles texto (o por stdin)"}
	}
	r, err := pedir(enlace.Peticion{Cmd: "portapapeles", Texto: txt}, nil)
	if err != nil {
		return err
	}
	if r.Entregado != nil && !*r.Entregado {
		return errors.New("el celu no está conectado")
	}
	return nil
}
