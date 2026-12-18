package enlace

import (
	"bufio"
	"context"
	"io"
	"net/url"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"apppanda/internal/media"
	"apppanda/internal/pyjson"
)

// sep separa los campos del --format de playerctl (no aparece en títulos).
const sep = "\x1f"

var formatoMedia = strings.Join([]string{
	"{{playerName}}", "{{status}}", "{{xesam:title}}", "{{xesam:artist}}",
	"{{xesam:album}}", "{{mpris:artUrl}}", "{{mpris:length}}",
}, sep)

// vigiaMedia sigue los cambios de MPRIS con `playerctl --follow` mientras el
// celu esté conectado y los publica como media_estado.
func (e *Enlace) vigiaMedia() {
	for {
		if e.pub.SubscriberCount() == 0 {
			time.Sleep(5 * time.Second)
			continue
		}
		e.seguirMedia()
		time.Sleep(3 * time.Second)
	}
}

func (e *Enlace) ignorados() map[string]bool {
	ig := map[string]bool{}
	for _, p := range e.Cfg.Sub("mpris").Strings("ignore_players", nil) {
		ig[p] = true
	}
	return ig
}

func (e *Enlace) seguirMedia() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, "playerctl", "-a", "metadata", "--follow", "--format", formatoMedia)
	cmd.Env = media.PlayerctlEnv().Set("DBUS_SESSION_BUS_ADDRESS",
		"unix:path="+sessionEnvRuntime()+"/bus")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	if err := cmd.Start(); err != nil {
		logf("playerctl --follow: %v", err)
		return
	}
	go func() {
		for ctx.Err() == nil {
			time.Sleep(30 * time.Second)
			if e.pub.SubscriberCount() == 0 {
				cancel()
			}
		}
	}()
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if strings.TrimSpace(line) == "" {
			e.revisarCerrados()
			continue
		}
		f := strings.Split(line, sep)
		if len(f) < 7 || f[0] == "" || e.ignorados()[f[0]] {
			continue
		}
		var largoMs int64
		if us, err := strconv.ParseInt(strings.TrimSpace(f[6]), 10, 64); err == nil {
			largoMs = us / 1000
		}
		o := pyjson.New("player", f[0], "status", f[1], "title", f[2], "artist", f[3],
			"album", f[4], "art_url", f[5], "length_ms", largoMs, "hostname", e.host)
		e.mu.Lock()
		prev := e.media[f[0]]
		e.media[f[0]] = o
		e.mu.Unlock()
		if prev != nil && pyjson.MarshalString(prev) == pyjson.MarshalString(o) {
			continue
		}
		e.pub.Publish("media_estado", o)
	}
	_ = cmd.Wait()
	// Sin vigía el estado guardado envejece: se vuelve a leer al reconectar.
	e.mu.Lock()
	e.media = map[string]*pyjson.Obj{}
	e.mu.Unlock()
}

func sessionEnvRuntime() string {
	v, _ := sessionEnv().Get("XDG_RUNTIME_DIR")
	return v
}

// revisarCerrados publica status "Closed" para los reproductores que ya no
// existen.
func (e *Enlace) revisarCerrados() {
	vivos := map[string]bool{}
	for _, p := range media.MprisPlayers(e.Cfg) {
		vivos[p] = true
	}
	e.mu.Lock()
	var cerrados []string
	for p := range e.media {
		if !vivos[p] {
			cerrados = append(cerrados, p)
			delete(e.media, p)
		}
	}
	e.mu.Unlock()
	sort.Strings(cerrados)
	for _, p := range cerrados {
		e.pub.Publish("media_estado", pyjson.New("player", p, "status", "Closed", "hostname", e.host))
	}
}

// MediaReplay devuelve el estado conocido de cada reproductor.
func (e *Enlace) MediaReplay() []Evento {
	e.mu.Lock()
	defer e.mu.Unlock()
	keys := make([]string, 0, len(e.media))
	for k := range e.media {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]Evento, 0, len(keys))
	for _, k := range keys {
		p := e.media[k].Copy()
		p.Set("type", "media_estado")
		out = append(out, Evento{"media_estado", p})
	}
	return out
}

// ArteLocal devuelve la ruta de la carátula local (file://) del reproductor,
// solo si es una imagen razonable.
func (e *Enlace) ArteLocal(player string) string {
	e.mu.Lock()
	o := e.media[player]
	e.mu.Unlock()
	if o == nil {
		return ""
	}
	v, _ := o.Get("art_url")
	s, _ := v.(string)
	if !strings.HasPrefix(s, "file://") {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	p := u.Path
	low := strings.ToLower(p)
	if !(strings.HasSuffix(low, ".png") || strings.HasSuffix(low, ".jpg") ||
		strings.HasSuffix(low, ".jpeg") || strings.HasSuffix(low, ".webp")) {
		return ""
	}
	// Lstat: un symlink con nombre .png podía servir cualquier archivo legible.
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 8<<20 || st.Size() < 12 {
		return ""
	}
	if !esImagen(p) {
		return ""
	}
	return p
}

// esImagen revisa los bytes mágicos de PNG, JPEG o WebP.
func esImagen(p string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	var b [12]byte
	if _, err := io.ReadFull(f, b[:]); err != nil {
		return false
	}
	switch {
	case b[0] == 0x89 && string(b[1:4]) == "PNG":
		return true
	case b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return true
	case string(b[0:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return true
	}
	return false
}
