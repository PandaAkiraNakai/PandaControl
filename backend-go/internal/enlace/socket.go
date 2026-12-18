package enlace

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"apppanda/internal/pyjson"
)

// Petición y respuesta del socket local (una línea JSON cada una). Los
// archivos de `enviar` viajan como descriptores (SCM_RIGHTS) en el mismo
// mensaje que la petición.
type Peticion struct {
	Cmd     string   `json:"cmd"`
	Titulo  string   `json:"titulo,omitempty"`
	Texto   string   `json:"texto,omitempty"`
	Nombres []string `json:"nombres,omitempty"`
}

type Respuesta struct {
	OK        bool           `json:"ok"`
	Error     string         `json:"error,omitempty"`
	Entregado *bool          `json:"entregado,omitempty"`
	IDs       []string       `json:"ids,omitempty"`
	Celu      map[string]any `json:"celu,omitempty"`
}

// SocketPath es la ruta del socket: $RUNTIME_DIRECTORY (systemd) o
// $XDG_RUNTIME_DIR/apppanda, salvo que [enlace].socket diga otra.
func (e *Enlace) SocketPath() string {
	if p := e.sub().String("socket", ""); p != "" {
		return p
	}
	if d := os.Getenv("RUNTIME_DIRECTORY"); d != "" {
		return filepath.Join(filepath.SplitList(d)[0], "enlace.sock")
	}
	rt := os.Getenv("XDG_RUNTIME_DIR")
	if rt == "" {
		rt = "/run/user/" + itoa(os.Getuid())
	}
	return filepath.Join(rt, "apppanda", "enlace.sock")
}

// maxFDs es cuántos archivos acepta una sola petición de `enviar` (el CLI
// manda de a lotes de este tamaño).
const maxFDs = 64

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func (e *Enlace) startSocket() error {
	p := e.SocketPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	_ = os.Remove(p)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: p, Net: "unix"})
	if err != nil {
		return err
	}
	// 0660: solo el usuario del servicio (y root, que no mira permisos).
	_ = os.Chmod(p, 0o660)
	logf("socket local en %s", p)
	go func() {
		for {
			c, err := ln.AcceptUnix()
			if err != nil {
				if errors.Is(err, net.ErrClosed) {
					return
				}
				time.Sleep(100 * time.Millisecond)
				continue
			}
			go e.atender(c)
		}
	}()
	return nil
}

// peerUID devuelve el uid del proceso del otro lado.
func peerUID(c *net.UnixConn) (int, bool) {
	raw, err := c.SyscallConn()
	if err != nil {
		return 0, false
	}
	var cred *syscall.Ucred
	var cerr error
	_ = raw.Control(func(fd uintptr) {
		cred, cerr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	})
	if cerr != nil || cred == nil {
		return 0, false
	}
	return int(cred.Uid), true
}

func (e *Enlace) atender(c *net.UnixConn) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	responder := func(r Respuesta) {
		b, _ := json.Marshal(r)
		_, _ = c.Write(append(b, '\n'))
	}
	uid, ok := peerUID(c)
	if !ok || (uid != os.Getuid() && uid != 0) {
		responder(Respuesta{Error: "usuario no autorizado"})
		return
	}
	// Lee la línea JSON junto con los descriptores que vengan adjuntos.
	buf := make([]byte, 256*1024)
	oob := make([]byte, syscall.CmsgSpace(maxFDs*4))
	var linea []byte
	var fds []int
	for {
		n, oobn, _, _, err := c.ReadMsgUnix(buf, oob)
		if oobn > 0 {
			if msgs, err := syscall.ParseSocketControlMessage(oob[:oobn]); err == nil {
				for _, m := range msgs {
					if got, err := syscall.ParseUnixRights(&m); err == nil {
						fds = append(fds, got...)
					}
				}
			}
		}
		linea = append(linea, buf[:n]...)
		if n == 0 || err != nil || (len(linea) > 0 && linea[len(linea)-1] == '\n') || len(linea) > 4<<20 {
			break
		}
	}
	archivos := make([]*os.File, 0, len(fds))
	for i, fd := range fds {
		archivos = append(archivos, os.NewFile(uintptr(fd), "fd"+itoa(i)))
	}
	usados := 0
	defer func() {
		for _, f := range archivos[usados:] {
			_ = f.Close()
		}
	}()
	var p Peticion
	if err := json.Unmarshal(linea, &p); err != nil {
		responder(Respuesta{Error: "petición inválida"})
		return
	}
	switch p.Cmd {
	case "avisar":
		if p.Texto == "" {
			responder(Respuesta{Error: "falta el mensaje"})
			return
		}
		a, entregado := e.Avisar(p.Titulo, p.Texto)
		responder(Respuesta{OK: true, Entregado: &entregado, IDs: []string{a.ID}})
	case "celu":
		var m map[string]any
		_ = json.Unmarshal(pyjson.Marshal(e.EstadoObj()), &m)
		responder(Respuesta{OK: true, Celu: m})
	case "sonar":
		if !e.SonarCelu() {
			responder(Respuesta{Error: "el celu no está conectado"})
			return
		}
		responder(Respuesta{OK: true})
	case "portapapeles":
		if p.Texto == "" || len(p.Texto) > clipMax {
			responder(Respuesta{Error: "texto vacío o demasiado largo"})
			return
		}
		entregado := e.pub.SubscriberCount() > 0
		e.MandarPortapapeles(p.Texto)
		responder(Respuesta{OK: true, Entregado: &entregado})
	case "enviar":
		if len(archivos) == 0 || len(archivos) != len(p.Nombres) {
			responder(Respuesta{Error: "no llegaron los archivos"})
			return
		}
		var ids []string
		for i, f := range archivos {
			s, err := e.Ofrecer(f, p.Nombres[i])
			if err != nil {
				// Este se cierra aquí; los que siguen, en el defer.
				_ = f.Close()
				usados = i + 1
				responder(Respuesta{Error: err.Error(), IDs: ids})
				return
			}
			ids = append(ids, s.ID)
			usados = i + 1
		}
		entregado := e.pub.SubscriberCount() > 0
		responder(Respuesta{OK: true, IDs: ids, Entregado: &entregado})
	default:
		responder(Respuesta{Error: "comando desconocido: " + p.Cmd})
	}
}
