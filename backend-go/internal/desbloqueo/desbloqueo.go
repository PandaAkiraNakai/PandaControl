// Package desbloqueo es el port de apppanda-desbloqueo.py: inicia la sesión
// gráfica desde la pantalla de login de Plasma Login.
//
// Lo arranca apppanda-desbloqueo.service (como root) cuando la app pide
// "Desbloquear" y el PC está en la pantalla de inicio de sesión. Se conecta
// al socket del greeter del daemon plasmalogin y le manda el mismo mensaje
// Login que la pantalla de login al escribir la contraseña, así PAM abre
// KWallet y el llavero. La contraseña sale de [sudo_app].password_file.
// Nunca se reintenta: cada rechazo suma a faillock.
//
// Protocolo (plasma-login-manager 6.7), QDataStream big-endian:
//
//	greeter -> daemon   quint32 1 (Login), QString usuario, QString contraseña,
//	                    quint32 tipo de sesión (0 X11, 1 Wayland), QString archivo
//	daemon -> greeter   quint32 0 (LoginSucceeded) | 1 (LoginFailed) |
//	                    2 (InformationMessage) + QString
//
// Códigos de salida (el backend los traduce para la app):
//
//	 0 login aceptado              10 ya hay una sesión gráfica activa
//	11 no hay pantalla de login    12 contraseña rechazada
//	13 plasmalogin no respondió    14 falta el archivo de contraseña
//	15 configuración inválida
//
// `--probar` manda un Login de un usuario inexistente sin mirar si hay
// sesión: plasmalogin lo descarta sin autenticar pero lo deja en su journal.
package desbloqueo

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"

	"apppanda/internal/config"
	"apppanda/internal/core"
)

// Constantes del protocolo.
const (
	GreeterLogin       = 1
	LoginSucceeded     = 0
	LoginFailed        = 1
	InformationMessage = 2
	DefaultConfigPath  = "/etc/apppanda-backend/config.toml"
	DefaultPassword    = "/etc/apppanda-backend/sudo-password"
	replyTimeout       = 20 * time.Second
)

// SessionTypes mapea [desbloqueo].tipo al quint32 del protocolo.
var SessionTypes = map[string]uint32{"x11": 0, "wayland": 1}

// QString codifica un QString de QDataStream (largo en bytes + UTF-16 BE).
func QString(text string) []byte {
	units := utf16.Encode([]rune(text))
	out := make([]byte, 4+2*len(units))
	binary.BigEndian.PutUint32(out, uint32(2*len(units)))
	for i, u := range units {
		binary.BigEndian.PutUint16(out[4+2*i:], u)
	}
	return out
}

// LoginMessage arma el mensaje Login del greeter.
func LoginMessage(user, password string, sessionType uint32, session string) []byte {
	var b []byte
	b = binary.BigEndian.AppendUint32(b, GreeterLogin)
	b = append(b, QString(user)...)
	b = append(b, QString(password)...)
	b = binary.BigEndian.AppendUint32(b, sessionType)
	b = append(b, QString(session)...)
	return b
}

func decodeUTF16BE(b []byte) string {
	units := make([]uint16, len(b)/2)
	for i := range units {
		units[i] = binary.BigEndian.Uint16(b[2*i:])
	}
	return strings.ToValidUTF8(string(utf16.Decode(units)), "�")
}

// ReadReply lee la respuesta del daemon: LoginSucceeded/LoginFailed, o -1 si
// no respondió a tiempo o mandó algo desconocido. Los InformationMessage se
// imprimen en out.
func ReadReply(conn net.Conn, timeout time.Duration, out io.Writer) int {
	var buf []byte
	deadline := time.Now().Add(timeout)
	chunk := make([]byte, 4096)
	for {
		if time.Until(deadline) <= 0 {
			return -1
		}
		_ = conn.SetReadDeadline(deadline)
		n, err := conn.Read(chunk)
		if n == 0 && err != nil {
			return -1
		}
		buf = append(buf, chunk[:n]...)
		for len(buf) >= 4 {
			msg := binary.BigEndian.Uint32(buf[:4])
			if msg == LoginSucceeded || msg == LoginFailed {
				return int(msg)
			}
			if msg != InformationMessage {
				fmt.Fprintf(out, "mensaje desconocido de plasmalogin: %d\n", msg)
				return -1
			}
			if len(buf) < 8 {
				break
			}
			size := binary.BigEndian.Uint32(buf[4:8])
			if size == 0xFFFFFFFF {
				size = 0
			}
			if uint32(len(buf)) < 8+size {
				break
			}
			fmt.Fprintln(out, "plasmalogin:", decodeUTF16BE(buf[8:8+size]))
			buf = buf[8+size:]
		}
	}
}

// activeGraphicalSession devuelve el id de la sesión gráfica activa de user.
func activeGraphicalSession(userName string) string {
	r := core.Exec([]string{"loginctl", "list-sessions", "--no-legend", "--no-pager"}, 10*time.Second, core.Opts{})
	for _, line := range strings.Split(r.Stdout, "\n") {
		parts := strings.Fields(line)
		if len(parts) == 0 {
			continue
		}
		pr := core.Exec([]string{"loginctl", "show-session", parts[0], "-p", "Name", "-p", "Type",
			"-p", "Class", "-p", "State", "-p", "Active"}, 10*time.Second, core.Opts{})
		p := map[string]string{}
		for _, l := range strings.Split(pr.Stdout, "\n") {
			if k, v, ok := strings.Cut(l, "="); ok {
				p[k] = v
			}
		}
		_, typeOK := SessionTypes[p["Type"]]
		if p["Name"] == userName && p["Class"] == "user" && typeOK &&
			p["State"] != "closing" && p["Active"] == "yes" {
			return parts[0]
		}
	}
	return ""
}

// GreeterSockets lista /tmp/plasmalogin-* (sockets del usuario plasmalogin,
// sin los plasmalogin-auth-* del helper de PAM), del más nuevo al más viejo.
func GreeterSockets(dir string) []string {
	u, err := user.Lookup("plasmalogin")
	if err != nil {
		return nil
	}
	uid, _ := strconv.Atoi(u.Uid)
	matches, _ := filepath.Glob(filepath.Join(dir, "plasmalogin-*"))
	type cand struct {
		mtime time.Time
		path  string
	}
	var found []cand
	for _, m := range matches {
		if strings.HasPrefix(filepath.Base(m), "plasmalogin-auth-") {
			continue
		}
		st, err := os.Lstat(m)
		if err != nil {
			continue
		}
		sys, ok := st.Sys().(*syscall.Stat_t)
		if st.Mode()&os.ModeSocket != 0 && ok && int(sys.Uid) == uid {
			found = append(found, cand{st.ModTime(), m})
		}
	}
	sort.SliceStable(found, func(i, j int) bool {
		if !found[i].mtime.Equal(found[j].mtime) {
			return found[i].mtime.After(found[j].mtime)
		}
		return found[i].path > found[j].path
	})
	out := make([]string, len(found))
	for i, c := range found {
		out[i] = c.path
	}
	return out
}

// Run ejecuta el desbloqueo y devuelve el código de salida.
func Run(args []string, out io.Writer) int {
	probe := false
	for _, a := range args {
		if a == "--probar" {
			probe = true
		}
	}
	userName := os.Getenv("APPPANDA_USER")
	path := os.Getenv("APPPANDA_CONFIG")
	if path == "" {
		path = DefaultConfigPath
	}
	cfg, err := config.Load(path)
	if err != nil {
		fmt.Fprintf(out, "no se pudo leer %s: %v\n", path, err)
		cfg = config.NewMap()
	}
	unlock := cfg.Sub("desbloqueo")
	session := "plasma"
	if unlock != nil {
		if v, ok := unlock.Get("sesion"); ok {
			session = fmt.Sprint(v)
		}
	}
	tipo := "wayland"
	if unlock != nil {
		if v, ok := unlock.Get("tipo"); ok {
			tipo = fmt.Sprint(v)
		}
	}
	sessionType, ok := SessionTypes[tipo]
	if userName == "" || !ok {
		fmt.Fprintln(out, "falta APPPANDA_USER o [desbloqueo].tipo no es x11/wayland")
		return 15
	}

	var password string
	if probe {
		userName, password = "apppanda-prueba", "prueba"
	} else {
		if activeGraphicalSession(userName) != "" {
			fmt.Fprintf(out, "%s ya tiene una sesión gráfica activa\n", userName)
			return 10
		}
		pwFile := DefaultPassword
		if sa := cfg.Sub("sudo_app"); sa != nil {
			if v, ok := sa.Get("password_file"); ok {
				pwFile = fmt.Sprint(v)
			}
		}
		data, err := os.ReadFile(pwFile)
		if err != nil {
			fmt.Fprintf(out, "no se pudo leer la contraseña (%s): %v\n", pwFile, err)
			return 14
		}
		password = strings.TrimRight(string(data), "\n")
		if password == "" {
			fmt.Fprintf(out, "%s está vacío\n", pwFile)
			return 14
		}
	}

	candidates := GreeterSockets("/tmp")
	if len(candidates) == 0 {
		fmt.Fprintln(out, "no hay socket del greeter de plasmalogin en /tmp")
		return 11
	}
	timeout := replyTimeout
	if probe {
		timeout = 5 * time.Second
	}
	for _, p := range candidates {
		conn, err := net.Dial("unix", p)
		if err != nil {
			fmt.Fprintf(out, "%s: %v\n", p, err)
			continue
		}
		kind := "x11"
		if sessionType != 0 {
			kind = "wayland"
		}
		fmt.Fprintf(out, "login de %s (%s, %s) por %s\n", userName, session, kind, p)
		reply := -1
		if _, err := conn.Write(LoginMessage(userName, password, sessionType, session)); err == nil {
			reply = ReadReply(conn, timeout, out)
		} else if !errors.Is(err, net.ErrClosed) {
			fmt.Fprintf(out, "%s: %v\n", p, err)
		}
		conn.Close()
		switch reply {
		case LoginSucceeded:
			fmt.Fprintln(out, "login aceptado")
			return 0
		case LoginFailed:
			fmt.Fprintln(out, "plasmalogin rechazó el login")
			return 12
		}
		fmt.Fprintln(out, "plasmalogin no respondió")
		return 13
	}
	return 11
}
