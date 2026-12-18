package enlace

import (
	"bufio"
	"context"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"

	"apppanda/internal/core"
	"apppanda/internal/pyjson"
)

// clipMax es el tope de texto que viaja (como el de KDE Connect, de sobra
// para texto y sin mover blobs).
const clipMax = 1 << 20

// tipoSecreto lo publican KeePassXC y KDE al copiar una contraseña: ese
// contenido nunca sale del PC.
const tipoSecreto = "x-kde-passwordManagerHint"

// leerPortapapeles devuelve el texto del portapapeles y si es publicable.
func leerPortapapeles() (string, bool) {
	env := sessionEnv()
	r := core.Exec([]string{"wl-paste", "--list-types"}, 3*time.Second, core.Opts{Env: env})
	if !r.Started() || r.RC != 0 {
		return "", false
	}
	tipos := r.Stdout
	if strings.Contains(tipos, tipoSecreto) {
		h := core.Exec([]string{"wl-paste", "--no-newline", "--type", tipoSecreto}, 3*time.Second,
			core.Opts{Env: env})
		if strings.TrimSpace(h.Stdout) == "secret" {
			return "", false
		}
	}
	if !strings.Contains(tipos, "text/plain") && !strings.Contains(tipos, "UTF8_STRING") &&
		!strings.Contains(tipos, "TEXT") {
		return "", false
	}
	t := core.Exec([]string{"wl-paste", "--no-newline", "--type", "text"}, 3*time.Second,
		core.Opts{Env: env, Binary: true})
	if !t.Started() || t.RC != 0 {
		return "", false
	}
	txt := t.Stdout
	// Solo espacios o saltos: no vale la pena pisar el portapapeles ajeno.
	if strings.TrimSpace(txt) == "" || len(txt) > clipMax || !utf8.ValidString(txt) {
		return "", false
	}
	return txt, true
}

// EscribirPortapapeles pone en el PC un texto que llegó del celu.
func (e *Enlace) EscribirPortapapeles(texto string) string {
	if strings.TrimSpace(texto) == "" {
		return "texto vacío"
	}
	if len(texto) > clipMax {
		return "texto demasiado largo"
	}
	if !haySesion() {
		return "sin sesión gráfica"
	}
	e.mu.Lock()
	e.clipRemoto = texto
	e.mu.Unlock()
	r := core.Exec([]string{"wl-copy"}, 5*time.Second,
		core.Opts{Env: sessionEnv(), Stdin: []byte(texto), Binary: true, Discard: true})
	switch {
	case r.NotFound, r.Err != nil:
		return "wl-copy no instalado (wl-clipboard)"
	case r.Timeout:
		return "timeout"
	case r.RC != 0:
		return "wl-copy falló"
	}
	return "ok"
}

// MandarPortapapeles publica el texto al celu (lo usa el vigía y `panda`).
func (e *Enlace) MandarPortapapeles(texto string) {
	e.mu.Lock()
	e.clipEnviado = texto
	e.mu.Unlock()
	e.pub.Publish("portapapeles", pyjson.New("text", texto, "hostname", e.host))
}

// cambioPortapapeles decide si un cambio local debe viajar al celu.
func (e *Enlace) cambioPortapapeles(txt string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if txt == e.clipRemoto || txt == e.clipEnviado {
		return false
	}
	return true
}

// vigiaPortapapeles corre `wl-paste --watch` mientras haya sesión Wayland y
// manda al celu cada texto nuevo que se copie en el PC.
func (e *Enlace) vigiaPortapapeles() {
	for {
		if !haySesion() || e.pub.SubscriberCount() == 0 {
			time.Sleep(5 * time.Second)
			continue
		}
		e.correrVigia()
		time.Sleep(3 * time.Second)
	}
}

func (e *Enlace) correrVigia() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, "wl-paste", "--watch", "sh", "-c", "cat >/dev/null; echo x")
	cmd.Env = sessionEnv()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	if err := cmd.Start(); err != nil {
		logf("wl-paste --watch: %v", err)
		return
	}
	// El primer disparo es el contenido actual: no se manda, solo se anota.
	primero := true
	// Si se cae el SSE por mucho rato, se suelta el vigía (lo retoma el bucle).
	go func() {
		for ctx.Err() == nil {
			time.Sleep(30 * time.Second)
			if e.pub.SubscriberCount() == 0 {
				cancel()
			}
		}
	}()
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		txt, ok := leerPortapapeles()
		if primero {
			primero = false
			if ok {
				e.mu.Lock()
				e.clipEnviado = txt
				e.mu.Unlock()
			}
			continue
		}
		if !ok || !e.cambioPortapapeles(txt) {
			continue
		}
		e.MandarPortapapeles(txt)
		e.log("enlace_portapapeles", "dir", "pc->celu", "bytes", len(txt))
	}
	_ = cmd.Wait()
}
