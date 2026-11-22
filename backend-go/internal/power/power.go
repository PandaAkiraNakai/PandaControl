// Package power es el port de panda_power.py: inhibir la suspensión y
// caffeine (inhibidor de idle con temporizador persistente).
package power

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"apppanda/internal/core"
	"apppanda/internal/py"
	"apppanda/internal/pyjson"
	"apppanda/internal/screens"
)

// ─── Procesos en segundo plano ───────────────────────────────────────────────

// bgProc es un hijo de larga vida (como subprocess.Popen) con poll().
type bgProc struct {
	cmd  *exec.Cmd
	done chan struct{}
}

// startBG lanza argv con stdout/stderr a /dev/null. errNotFound si falta.
func startBG(argv []string, env core.Env, newSession bool) (*bgProc, error) {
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
		_ = cmd.Wait()
		close(p.done)
	}()
	return p, nil
}

// Running es `proc.poll() is None`.
func (p *bgProc) Running() bool {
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

// Terminate manda SIGTERM.
func (p *bgProc) Terminate() {
	if p != nil && p.cmd.Process != nil {
		_ = p.cmd.Process.Signal(syscall.SIGTERM)
	}
}

func isNotFound(err error) bool {
	return errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist)
}

// ─── Inhibir suspensión ──────────────────────────────────────────────────────

var (
	inhibitMu sync.Mutex
	inhibitor *bgProc
)

// Inhibit activa/desactiva un bloqueo de suspensión/idle con
// `systemd-inhibit ... sleep infinity`.
func Inhibit(on bool) string {
	inhibitMu.Lock()
	defer inhibitMu.Unlock()
	running := inhibitor.Running()
	if on {
		if running {
			return "ok"
		}
		p, err := startBG([]string{"systemd-inhibit", "--what=sleep:idle",
			"--who=Panda Control", "--why=Pedido desde la app",
			"--mode=block", "sleep", "infinity"}, nil, false)
		if err != nil {
			if isNotFound(err) {
				return "systemd-inhibit no encontrado"
			}
			py.Raise("%v", err)
		}
		inhibitor = p
		return "ok"
	}
	if running {
		inhibitor.Terminate()
	}
	inhibitor = nil
	return "ok"
}

// InhibitState indica si el bloqueo está activo.
func InhibitState() bool {
	inhibitMu.Lock()
	defer inhibitMu.Unlock()
	return inhibitor.Running()
}

// ─── Caffeine ────────────────────────────────────────────────────────────────

// MaxMinutes es el tope del temporizador (24 h).
const MaxMinutes = 24 * 60

var (
	caffeineMu    sync.Mutex
	caffeineUntil *float64 // apagado automático (epoch)
	caffeineTimer *time.Timer
	caffeineProc  *bgProc // solo sin Noctalia
	caffeineState string  // ruta de caffeine.json (lo fija Restore)
)

func noctaliaMsg(args ...string) (int, string) {
	if !core.Which("noctalia") {
		return 127, "noctalia no instalado"
	}
	r := core.Exec(append([]string{"noctalia", "msg"}, args...), 5*time.Second, core.Opts{Env: screens.KDESessionEnv()})
	if r.Timeout {
		return 1, "timeout hablando con noctalia"
	}
	if r.NotFound || r.Err != nil {
		return 127, "noctalia no instalado"
	}
	out := r.Stdout
	if out == "" {
		out = r.Stderr
	}
	return r.RC, py.Strip(out)
}

// Las tres funciones siguientes son variables para que los tests las
// reemplacen por dobles, igual que hacía el test de Python.
var (
	caffeineBackend = func() string {
		if rc, _ := noctaliaMsg("status"); rc == 0 {
			return "noctalia"
		}
		return "systemd"
	}
	caffeineActive = func(backend string) bool {
		if backend == "noctalia" {
			for _, in := range idleInhibitors() {
				if in[0] == "noctalia" && in[1] == "Caffeine" {
					return true
				}
			}
			return false
		}
		return caffeineProc.Running()
	}
	caffeineApply = func(on bool, backend string) string {
		if backend == "noctalia" {
			cmd := "caffeine-disable"
			if on {
				cmd = "caffeine-enable"
			}
			rc, out := noctaliaMsg(cmd)
			if rc == 0 {
				return "ok"
			}
			if out == "" {
				out = fmt.Sprintf("exit %d", rc)
			}
			return py.Trunc(out, 300)
		}
		running := caffeineProc.Running()
		if on && !running {
			p, err := startBG([]string{"systemd-inhibit", "--what=idle", "--who=Panda Control",
				"--why=Caffeine", "--mode=block", "sleep", "infinity"}, nil, false)
			if err != nil {
				if isNotFound(err) {
					return "systemd-inhibit no encontrado"
				}
				py.Raise("%v", err)
			}
			caffeineProc = p
		} else if !on && running {
			caffeineProc.Terminate()
			caffeineProc = nil
		}
		return "ok"
	}
)

// idleInhibitors devuelve (who, why, mode) de los inhibidores de idle del
// usuario según logind.
func idleInhibitors() [][3]string {
	r := core.Exec([]string{"busctl", "--json=short", "call", "org.freedesktop.login1",
		"/org/freedesktop/login1", "org.freedesktop.login1.Manager", "ListInhibitors"},
		5*time.Second, core.Opts{})
	if !r.Started() {
		return nil
	}
	var parsed struct {
		Data [][][]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.Stdout), &parsed); err != nil || len(parsed.Data) == 0 {
		return nil
	}
	uid := float64(os.Getuid())
	var out [][3]string
	for _, row := range parsed.Data[0] {
		if len(row) != 6 {
			return nil // en Python el desempaquetado fallaría
		}
		what, _ := row[0].(string)
		who, _ := row[1].(string)
		why, _ := row[2].(string)
		mode, _ := row[3].(string)
		rUID, _ := row[4].(float64)
		isIdle := false
		for _, w := range strings.Split(what, ":") {
			if w == "idle" {
				isIdle = true
			}
		}
		if isIdle && rUID == uid {
			out = append(out, [3]string{who, why, mode})
		}
	}
	return out
}

func nowEpoch() float64 { return float64(time.Now().UnixNano()) / 1e9 }

func caffeineSave(until *float64) {
	if caffeineState == "" {
		return
	}
	if until == nil {
		if err := os.Remove(caffeineState); err != nil && !errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintf(os.Stderr, "caffeine: no pude guardar %s: %v\n", caffeineState, err)
		}
		return
	}
	tmp := strings.TrimSuffix(caffeineState, filepath.Ext(caffeineState)) + ".tmp"
	data := pyjson.Marshal(pyjson.New("until", *until))
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "caffeine: no pude guardar %s: %v\n", caffeineState, err)
		return
	}
	if err := os.Rename(tmp, caffeineState); err != nil {
		fmt.Fprintf(os.Stderr, "caffeine: no pude guardar %s: %v\n", caffeineState, err)
	}
}

func caffeineSchedule(until float64) {
	d := time.Duration((until - nowEpoch()) * float64(time.Second))
	if d < 0 {
		d = 0
	}
	u := until
	caffeineTimer = time.AfterFunc(d, func() { caffeineExpire(u) })
	caffeineUntil = &u
	caffeineSave(&u)
}

func caffeineCancelTimer() {
	if caffeineTimer != nil {
		caffeineTimer.Stop()
	}
	caffeineTimer = nil
	caffeineUntil = nil
	caffeineSave(nil)
}

func caffeineExpire(until float64) {
	caffeineMu.Lock()
	defer caffeineMu.Unlock()
	if caffeineUntil == nil || *caffeineUntil != until {
		return // se reprogramó o se apagó a mano
	}
	caffeineCancelTimer()
	caffeineApply(false, caffeineBackend())
}

// CaffeineSet enciende (opcionalmente por minutes; 0 = sin límite) o apaga
// caffeine. minutes < 0 no se usa.
func CaffeineSet(on bool, minutes *int) string {
	if minutes != nil && (*minutes < 1 || *minutes > MaxMinutes) {
		return fmt.Sprintf("minutes fuera de rango (1-%d)", MaxMinutes)
	}
	caffeineMu.Lock()
	defer caffeineMu.Unlock()
	caffeineCancelTimer()
	result := caffeineApply(on, caffeineBackend())
	if result == "ok" && on && minutes != nil && *minutes != 0 {
		caffeineSchedule(nowEpoch() + float64(*minutes)*60)
	}
	return result
}

// CaffeineRestore retoma el temporizador guardado al arrancar el daemon o,
// si venció mientras estaba abajo, apaga caffeine.
func CaffeineRestore(stateDir string) {
	caffeineState = filepath.Join(stateDir, "caffeine.json")
	data, err := os.ReadFile(caffeineState)
	if err != nil {
		return
	}
	v, err := pyjson.Decode(data)
	if err != nil {
		return
	}
	obj, ok := v.(*pyjson.Obj)
	if !ok {
		return
	}
	raw, ok := obj.Get("until")
	if !ok {
		return
	}
	until, ok := py.ToFloat(raw)
	if !ok {
		return
	}
	caffeineMu.Lock()
	defer caffeineMu.Unlock()
	if until > nowEpoch() {
		caffeineSchedule(until)
	} else {
		caffeineSave(nil)
		caffeineApply(false, caffeineBackend())
	}
}

// CaffeineState devuelve {active, backend, until, remaining_s}.
func CaffeineState() *pyjson.Obj {
	backend := caffeineBackend()
	caffeineMu.Lock()
	active := caffeineActive(backend)
	if !active && caffeineUntil != nil {
		caffeineCancelTimer() // lo apagaron desde el PC
	}
	var until any
	var remaining any
	if caffeineUntil != nil && *caffeineUntil != 0 {
		u := *caffeineUntil
		until = int64(u)
		rem := int64(u - nowEpoch())
		if rem < 0 {
			rem = 0
		}
		remaining = rem
	}
	caffeineMu.Unlock()
	return pyjson.New("active", active, "backend", backend, "until", until, "remaining_s", remaining)
}
