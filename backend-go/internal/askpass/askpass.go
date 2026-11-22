// Package askpass es el port de sudo-app-askpass.py: el SUDO_ASKPASS que pide
// aprobación a la app Panda Control con un popup a pantalla completa.
//
// Protocolo con el broker del backend (idéntico al de Python, así cualquiera
// de las dos piezas se puede cambiar por separado):
//
//	POST {base}/api/v1/sudo/request      X-Internal-Token: <token>
//	     {"prompt": "...", "command": "..."}  →  {"rid": "...", "status": "pending"}
//	GET  {base}/api/v1/sudo/{rid}/wait?timeout=N   X-Internal-Token: <token>
//	     →  {"rid": "...", "status": "approved|denied|expired", "decided_at": ...}
//
// approved → imprime la contraseña de [sudo_app].password_file y sale con 0;
// denied → sale con 1; expired o error → exec del fallback_askpass.
package askpass

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"

	"apppanda/internal/config"
	"apppanda/internal/pyjson"
)

// DefaultConfigPath es la config que lee el askpass (APPPANDA_CONFIG la
// reemplaza, útil para pruebas).
const DefaultConfigPath = "/etc/apppanda-backend/config.toml"

// sudoOptsWithArg son las opciones de sudo que llevan un argumento aparte.
var sudoOptsWithArg = map[string]bool{
	"-u": true, "-g": true, "-p": true, "-C": true, "-h": true, "-R": true, "-T": true,
	"-U": true, "-D": true, "-r": true, "-t": true, "-c": true,
	"--user": true, "--group": true, "--prompt": true, "--close-from": true, "--host": true,
	"--chroot": true, "--command-timeout": true, "--other-user": true, "--chdir": true,
	"--role": true, "--type": true,
}

// CommandFromArgv quita `sudo` y sus opciones de argv y devuelve el comando.
func CommandFromArgv(argv []string) string {
	if len(argv) == 0 {
		return ""
	}
	i := 1
	for i < len(argv) {
		tok := argv[i]
		if tok == "--" {
			i++
			break
		}
		if strings.HasPrefix(tok, "-") {
			if sudoOptsWithArg[tok] {
				i += 2
			} else {
				i++
			}
			continue
		}
		break
	}
	if i > len(argv) {
		i = len(argv)
	}
	return strings.TrimSpace(strings.Join(argv[i:], " "))
}

// CommandFromParent lee /proc/$PPID/cmdline (el padre es el propio sudo).
func CommandFromParent() string {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", os.Getppid()))
	if err != nil {
		return ""
	}
	var argv []string
	for _, p := range bytes.Split(data, []byte{0}) {
		if len(p) > 0 {
			argv = append(argv, strings.ToValidUTF8(string(p), "�"))
		}
	}
	return CommandFromArgv(argv)
}

// BackendBase arma http://host:port a partir de [http] (0.0.0.0 → loopback).
func BackendBase(cfg *config.Map) string {
	h := cfg.Sub("http")
	host, _ := h.Value("host").(string)
	if host == "" {
		host = "127.0.0.1"
	}
	port := h.Int("port", 8890)
	if port == 0 {
		port = 8890
	}
	if host == "0.0.0.0" {
		host = "127.0.0.1"
	}
	return "http://" + host + ":" + strconv.Itoa(port)
}

// asciiJSON escapa lo no ASCII como \uXXXX (json.dumps por defecto).
func asciiJSON(b []byte) []byte {
	var out bytes.Buffer
	for _, r := range string(b) {
		if r < 0x80 {
			out.WriteRune(r)
			continue
		}
		if r > 0xFFFF {
			a, c := utf16.EncodeRune(r)
			fmt.Fprintf(&out, `\u%04x\u%04x`, a, c)
			continue
		}
		fmt.Fprintf(&out, `\u%04x`, r)
	}
	return out.Bytes()
}

func client(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: &http.Transport{Proxy: http.ProxyFromEnvironment}}
}

func doJSON(req *http.Request, timeout time.Duration) (*pyjson.Obj, error) {
	req.Header.Set("User-Agent", "sudo-app-askpass")
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := client(timeout).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP Error %d: %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	v, err := pyjson.Decode(data)
	if err != nil {
		return nil, err
	}
	obj, ok := v.(*pyjson.Obj)
	if !ok {
		return nil, errors.New("respuesta JSON inesperada")
	}
	return obj, nil
}

// PostRequest registra el pedido y devuelve el rid.
func PostRequest(base, prompt, command, token string) (string, error) {
	body := asciiJSON(pyjson.Marshal(pyjson.New("prompt", prompt, "command", command)))
	req, err := http.NewRequest("POST", base+"/api/v1/sudo/request", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Internal-Token", token)
	obj, err := doJSON(req, 5*time.Second)
	if err != nil {
		return "", err
	}
	rid, _ := obj.GetOr("rid", nil).(string)
	if rid == "" {
		return "", errors.New("no rid in response")
	}
	return rid, nil
}

// WaitDecision hace el long-poll y devuelve el estado final.
func WaitDecision(base, rid string, timeoutS int, token string) (string, error) {
	url := fmt.Sprintf("%s/api/v1/sudo/%s/wait?timeout=%d", base, rid, timeoutS)
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("X-Internal-Token", token)
	obj, err := doJSON(req, time.Duration(timeoutS+5)*time.Second)
	if err != nil {
		return "", err
	}
	st, has := obj.Get("status")
	if !has {
		return "expired", nil
	}
	s, _ := st.(string)
	return s, nil
}

// Exiter abstrae os.Exit/execve para poder probar el flujo.
type Exiter struct {
	Exit   func(code int)
	Exec   func(argv0 string, argv []string, env []string) error
	Stdout io.Writer
	Stderr io.Writer
}

func defaultExiter() *Exiter {
	return &Exiter{Exit: os.Exit, Exec: syscall.Exec, Stdout: os.Stdout, Stderr: os.Stderr}
}

type runner struct {
	x    *Exiter
	args []string
}

func (r *runner) errf(format string, a ...any) { fmt.Fprintf(r.x.Stderr, format, a...) }

// fallback reemplaza este proceso con el askpass de respaldo.
func (r *runner) fallback(bin string) {
	if bin != "" {
		if st, err := os.Stat(bin); err == nil && st.Mode().IsRegular() && syscall.Access(bin, 0x1) == nil {
			r.errf("sudo-app-askpass: falling back to %s\n", bin)
			argv := append([]string{bin}, r.args[1:]...)
			err := r.x.Exec(bin, argv, os.Environ())
			r.errf("sudo-app-askpass: exec %s: %v\n", bin, err)
			r.x.Exit(1)
			return
		}
	}
	r.errf("sudo-app-askpass: fallback %s not usable\n", pyQuoteRepr(bin))
	r.x.Exit(1)
}

func pyQuoteRepr(s string) string {
	if strings.Contains(s, "'") && !strings.Contains(s, "\"") {
		return "\"" + s + "\""
	}
	return "'" + strings.ReplaceAll(s, "'", "\\'") + "'"
}

// Main corre el askpass con args = os.Args.
func Main(args []string) {
	run(args, defaultExiter())
}

type exitSignal struct{ code int }

func run(args []string, x *Exiter) {
	// Exit puede no terminar el proceso (tests): se corta el flujo con panic.
	origExit := x.Exit
	x.Exit = func(code int) {
		origExit(code)
		panic(exitSignal{code})
	}
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(exitSignal); ok {
				return
			}
			panic(r)
		}
	}()
	r := &runner{x: x, args: args}

	path := os.Getenv("APPPANDA_CONFIG")
	if path == "" {
		path = DefaultConfigPath
	}
	cfg, err := config.Load(path)
	if err != nil {
		r.errf("sudo-app-askpass: cannot read config: %v\n", err)
		x.Exit(2)
	}
	sudo := cfg.Sub("sudo_app")
	if sudo == nil {
		sudo = config.NewMap()
	}
	fallbackBin := sudo.String("fallback_askpass", "")
	if !sudo.Bool("enabled", false) {
		r.fallback(fallbackBin)
	}
	token := sudo.String("internal_token", "")
	if token == "" {
		r.errf("sudo-app-askpass: internal_token vacío\n")
		r.fallback(fallbackBin)
	}
	pwFile := sudo.String("password_file", "")
	if st, err := os.Stat(pwFile); pwFile == "" || err != nil || !st.Mode().IsRegular() {
		r.errf("sudo-app-askpass: password_file inexistente: %s\n", pwFile)
		r.fallback(fallbackBin)
	}
	timeoutS := sudo.Int("approval_timeout_s", 60)

	prompt := ""
	if len(args) > 1 {
		prompt = args[1]
	}
	command := os.Getenv("SUDO_COMMAND")
	sudoUser := os.Getenv("SUDO_USER")
	// sudo no exporta SUDO_COMMAND al askpass: se recupera de la línea de
	// comandos del padre (el propio sudo), sin sus opciones.
	if command == "" {
		command = CommandFromParent()
	}
	if command == "" && sudoUser != "" {
		command = "(usuario: " + sudoUser + ")"
	}
	base := BackendBase(cfg)

	rid, err := PostRequest(base, prompt, command, token)
	if err != nil {
		r.errf("sudo-app-askpass: request failed: %v\n", err)
		r.fallback(fallbackBin)
	}
	status, err := WaitDecision(base, rid, timeoutS, token)
	if err != nil {
		r.errf("sudo-app-askpass: wait failed: %v\n", err)
		r.fallback(fallbackBin)
	}
	switch status {
	case "approved":
		data, err := os.ReadFile(pwFile)
		if err != nil {
			r.errf("sudo-app-askpass: cannot read password: %v\n", err)
			x.Exit(1)
		}
		pw := strings.TrimRight(string(data), "\n")
		fmt.Fprint(x.Stdout, pw+"\n")
		x.Exit(0)
	case "denied":
		r.errf("sudo-app-askpass: denegado desde la app\n")
		x.Exit(1)
	case "expired":
		r.errf("sudo-app-askpass: timeout sin respuesta — fallback\n")
		r.fallback(fallbackBin)
	default:
		r.errf("sudo-app-askpass: estado inesperado %s\n", pyQuoteRepr(status))
		r.fallback(fallbackBin)
	}
}
