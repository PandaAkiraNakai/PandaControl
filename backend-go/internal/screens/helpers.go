// Package screens es el port de panda_screens.py: compositores (niri, KDE
// Plasma, COSMIC, Hyprland), pantallas, DPMS, comandos de ventana, escenas y
// otras acciones de escritorio (Wake-on-LAN, Steam, MPRIS, sink de audio).
package screens

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"apppanda/internal/core"
	"apppanda/internal/py"
	"apppanda/internal/pyjson"
)

// orExit replica `(a or b or f"exit {rc}")`.
func orExit(a, b string, rc int) string {
	if a != "" {
		return a
	}
	if b != "" {
		return b
	}
	return fmt.Sprintf("exit %d", rc)
}

// runTriple ejecuta argv y devuelve (rc, stdout, stderr recortado) con los
// mensajes de timeout / binario ausente de cada helper de Python.
func runTriple(argv []string, timeout time.Duration, env core.Env, timeoutMsg, notFoundMsg string) (int, string, string) {
	r := core.Exec(argv, timeout, core.Opts{Env: env})
	switch {
	case r.Timeout:
		return -1, "", timeoutMsg
	case r.NotFound, r.Err != nil:
		return -1, "", notFoundMsg
	}
	return r.RC, r.Stdout, py.Strip(r.Stderr)
}

// decodeJSON parsea como json.loads; el error imita el texto de
// json.JSONDecodeError lo mejor posible.
func decodeJSON(s string) (any, string) {
	v, err := pyjson.Decode([]byte(s))
	if err == nil {
		return v, ""
	}
	return nil, pyJSONError(s, err)
}

func pyJSONError(doc string, err error) string {
	if strings.TrimSpace(doc) == "" {
		return "Expecting value: line 1 column 1 (char 0)"
	}
	if se, ok := err.(*json.SyntaxError); ok {
		off := int(se.Offset) - 1
		if off < 0 {
			off = 0
		}
		if off > len(doc) {
			off = len(doc)
		}
		line, col := 1, 1
		for _, c := range doc[:off] {
			if c == '\n' {
				line++
				col = 1
			} else {
				col++
			}
		}
		return fmt.Sprintf("%s: line %d column %d (char %d)", se.Error(), line, col, off)
	}
	return err.Error()
}

// strOr replica `(d.get(k) or "")` para valores decodificados de JSON.
func strOr(o *pyjson.Obj, k string) string {
	v, _ := o.Get(k)
	if !py.Truthy(v) {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return py.Str(v)
}

// joinNonEmpty replica " ".join(p for p in (a, b) if p).
func joinNonEmpty(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, " ")
}

// floatOr replica `float(v or 1) or 1.0`.
func floatOr1(v any) float64 {
	if !py.Truthy(v) {
		return 1.0
	}
	f, ok := py.ToFloat(v)
	if !ok || f == 0 {
		return 1.0
	}
	return f
}

// intOf replica int(v) (0 si no se puede convertir).
func intOf(v any) int {
	n, _ := py.ToInt(v)
	return n
}

// numOf convierte a float para comparar/dividir (como haría Python con un
// int o float de JSON).
func numOf(v any) float64 {
	f, _ := py.ToFloat(v)
	return f
}

func sleep(seconds float64) { time.Sleep(time.Duration(seconds * float64(time.Second))) }

// ─── Procesos en segundo plano (subprocess.Popen) ────────────────────────────

// bgProc es un proceso lanzado sin esperarlo, con poll() equivalente.
type bgProc struct {
	cmd  *exec.Cmd
	done chan struct{}
}

func startBg(argv []string, env core.Env, newSession bool) (*bgProc, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	if env != nil {
		cmd.Env = env
	}
	if newSession {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &bgProc{cmd: cmd, done: make(chan struct{})}
	go func() {
		cmd.Wait()
		close(p.done)
	}()
	return p, nil
}

// running es `proc.poll() is None`.
func (p *bgProc) running() bool {
	if p == nil {
		return false
	}
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

// terminate manda SIGTERM sin esperar, como Popen.terminate().
func (p *bgProc) terminate() {
	if p != nil && p.cmd.Process != nil {
		p.cmd.Process.Signal(syscall.SIGTERM)
	}
}

var bgMu sync.Mutex

func stderrf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
}
