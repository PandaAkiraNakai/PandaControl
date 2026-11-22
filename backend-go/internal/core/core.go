// Package core reúne los helpers comunes del backend (panda_core.py): ejecutar
// comandos, armar entornos de la sesión gráfica, el audit log y utilidades de
// rutas con la misma semántica que pathlib/os.path de Python.
package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"apppanda/internal/py"
	"apppanda/internal/pyjson"
)

// ─── Ejecutar comandos ───────────────────────────────────────────────────────

// Env es un entorno como lista KEY=VALUE.
type Env []string

// BaseEnv copia os.Environ() y aplica los pares extra (como {**os.environ, ...}).
func BaseEnv(extra ...string) Env {
	env := Env(os.Environ())
	for i := 0; i+1 < len(extra); i += 2 {
		env = env.Set(extra[i], extra[i+1])
	}
	return env
}

// Set devuelve una copia con KEY=VALUE (reemplazando si existía).
func (e Env) Set(key, value string) Env {
	out := make(Env, 0, len(e)+1)
	prefix := key + "="
	found := false
	for _, kv := range e {
		if strings.HasPrefix(kv, prefix) {
			if !found {
				out = append(out, prefix+value)
				found = true
			}
			continue
		}
		out = append(out, kv)
	}
	if !found {
		out = append(out, prefix+value)
	}
	return out
}

// Has indica si la variable está definida.
func (e Env) Has(key string) bool {
	_, ok := e.Get(key)
	return ok
}

// Get devuelve el valor de una variable.
func (e Env) Get(key string) (string, bool) {
	prefix := key + "="
	for _, kv := range e {
		if strings.HasPrefix(kv, prefix) {
			return kv[len(prefix):], true
		}
	}
	return "", false
}

// Result es el resultado de subprocess.run(capture_output=True, text=True).
type Result struct {
	RC       int
	Stdout   string
	Stderr   string
	Timeout  bool  // subprocess.TimeoutExpired
	NotFound bool  // FileNotFoundError
	Err      error // otro error al lanzar el proceso
}

// Started indica si el proceso llegó a correr y terminó por sí mismo.
func (r Result) Started() bool { return !r.Timeout && !r.NotFound && r.Err == nil }

// Opts ajusta una ejecución.
type Opts struct {
	Env    Env    // nil = entorno del proceso
	Stdin  []byte // datos para stdin (nil = /dev/null)
	Binary bool   // no aplicar el modo texto (saltos universales)
	Merge  bool   // stderr junto con stdout (stderr=STDOUT)
	// Discard manda stdout y stderr a /dev/null (stdout=DEVNULL).
	Discard bool
}

// Exec ejecuta argv con timeout, capturando stdout y stderr.
func Exec(argv []string, timeout time.Duration, o Opts) Result {
	if len(argv) == 0 {
		return Result{RC: -1, NotFound: true}
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	if o.Env != nil {
		cmd.Env = o.Env
	}
	if o.Stdin != nil {
		cmd.Stdin = bytes.NewReader(o.Stdin)
	}
	var stdout, stderr bytes.Buffer
	switch {
	case o.Discard:
		// stdout/stderr quedan en /dev/null.
	case o.Merge:
		cmd.Stdout = &stdout
		cmd.Stderr = &stdout
	default:
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
	}
	// Si un nieto se queda con el pipe abierto, no colgarse esperando EOF.
	cmd.WaitDelay = 2 * time.Second
	err := cmd.Run()
	res := Result{Stdout: stdout.String(), Stderr: stderr.String()}
	if !o.Binary {
		res.Stdout = py.UniversalNewlines(res.Stdout)
		res.Stderr = py.UniversalNewlines(res.Stderr)
	}
	if err != nil {
		var ee *exec.ExitError
		switch {
		case ctx.Err() == context.DeadlineExceeded:
			res.Timeout = true
			res.RC = -1
		case errors.As(err, &ee):
			res.RC = ee.ExitCode()
			if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
				res.RC = -int(ws.Signal())
			}
		case errors.Is(err, exec.ErrNotFound), errors.Is(err, fs.ErrNotExist):
			res.NotFound = true
			res.RC = -1
		case errors.Is(err, exec.ErrWaitDelay):
			res.RC = cmd.ProcessState.ExitCode()
		default:
			res.Err = err
			res.RC = -1
		}
	}
	return res
}

// Run replica panda_core.run(): stdout+stderr juntos, LC_ALL=C por defecto y
// marcadores "<timeout>", "<no encontrado: X>" o "<exit N>" ante fallos.
func Run(argv []string, timeout time.Duration, env Env) string {
	if env == nil {
		env = BaseEnv("LC_ALL", "C")
	}
	r := Exec(argv, timeout, Opts{Env: env, Merge: true})
	switch {
	case r.Timeout:
		return "<timeout>"
	case r.NotFound:
		return "<no encontrado: " + argv[0] + ">"
	case r.Err != nil:
		return "<no encontrado: " + argv[0] + ">"
	case r.RC != 0:
		if r.Stdout != "" {
			return r.Stdout
		}
		return fmt.Sprintf("<exit %d>", r.RC)
	}
	return r.Stdout
}

// Which es shutil.which().
func Which(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// ─── Entorno de la sesión del usuario ────────────────────────────────────────

// RuntimeDir es /run/user/<uid>.
func RuntimeDir() string { return fmt.Sprintf("/run/user/%d", os.Getuid()) }

// Home es Path.home(): $HOME o, si falta, el home de passwd.
func Home() string {
	if h := os.Getenv("HOME"); h != "" {
		return h
	}
	if u, err := user.Current(); err == nil {
		return u.HomeDir
	}
	return "/"
}

// ExpandUser es os.path.expanduser().
func ExpandUser(p string) string {
	if !strings.HasPrefix(p, "~") {
		return p
	}
	rest := p[1:]
	name, tail := rest, ""
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		name, tail = rest[:i], rest[i:]
	}
	var home string
	if name == "" {
		home = Home()
	} else {
		u, err := user.Lookup(name)
		if err != nil {
			return p
		}
		home = u.HomeDir
	}
	home = strings.TrimRight(home, "/")
	if home == "" {
		home = "/"
		if tail != "" {
			return tail
		}
	}
	return home + tail
}

// NewestByMtime devuelve las rutas ordenadas por mtime descendente (las que
// fallan al hacer stat se descartan).
func NewestByMtime(paths []string) []string {
	type pm struct {
		p string
		t time.Time
	}
	var list []pm
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		list = append(list, pm{p, st.ModTime()})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].t.After(list[j].t) })
	out := make([]string, len(list))
	for i, e := range list {
		out[i] = e.p
	}
	return out
}

// WaylandDisplays lista los sockets wayland-* (sin .lock) del runtime dir,
// del más reciente al más viejo.
func WaylandDisplays() []string {
	matches, _ := filepath.Glob(filepath.Join(RuntimeDir(), "wayland-*"))
	var socks []string
	for _, m := range matches {
		if !strings.HasSuffix(m, ".lock") {
			socks = append(socks, m)
		}
	}
	return NewestByMtime(socks)
}

// ─── Fechas ──────────────────────────────────────────────────────────────────

// NowISO es now_iso(): UTC con formato 2006-01-02T15:04:05Z.
func NowISO() string { return time.Now().UTC().Format("2006-01-02T15:04:05Z") }

// ─── Audit log (JSONL append-only) ───────────────────────────────────────────

// Audit escribe eventos JSON, uno por línea.
type Audit struct {
	Path string
	mu   sync.Mutex
}

// NewAudit crea el audit log.
func NewAudit(path string) *Audit { return &Audit{Path: path} }

// Log escribe {"ts", "event", **fields}; fields son pares clave, valor.
func (a *Audit) Log(event string, fields ...any) {
	if a == nil {
		return
	}
	entry := pyjson.New("ts", NowISO(), "event", event)
	for i := 0; i+1 < len(fields); i += 2 {
		k, _ := fields[i].(string)
		entry.Set(k, fields[i+1])
	}
	line := append(pyjson.Marshal(entry), '\n')
	a.mu.Lock()
	defer a.mu.Unlock()
	f, err := os.OpenFile(a.Path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		fmt.Fprintf(os.Stderr, "audit: write failed: %v\n", err)
		return
	}
	defer f.Close()
	if _, err := f.Write(line); err != nil {
		fmt.Fprintf(os.Stderr, "audit: write failed: %v\n", err)
	}
}

// ─── Rutas con semántica de Python ───────────────────────────────────────────

// Realpath replica os.path.realpath (strict=false) y Path.resolve(strict=True)
// (strict=true: error si algún componente no existe).
func Realpath(p string, strict bool) (string, error) {
	if !filepath.IsAbs(p) {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		p = wd + "/" + p
	}
	seen := map[string]*string{}
	res, _, err := joinRealpath("", p, strict, seen)
	if err != nil {
		return "", err
	}
	if res == "" {
		res = "/"
	}
	return res, nil
}

func joinRealpath(path, rest string, strict bool, seen map[string]*string) (string, bool, error) {
	if strings.HasPrefix(rest, "/") {
		rest = strings.TrimLeft(rest, "/")
		path = "/"
	}
	for rest != "" {
		var name string
		name, _, rest = py.Partition(rest, "/")
		if name == "" || name == "." {
			continue
		}
		if name == ".." {
			if path != "" {
				var base string
				path, base = pySplit(path)
				if base == ".." {
					path = joinPath(joinPath(path, ".."), "..")
				}
			} else {
				path = ".."
			}
			continue
		}
		newpath := joinPath(path, name)
		st, err := os.Lstat(newpath)
		if err != nil {
			if strict {
				return "", false, err
			}
			path = newpath
			continue
		}
		if st.Mode()&os.ModeSymlink == 0 {
			path = newpath
			continue
		}
		if v, ok := seen[newpath]; ok {
			if v != nil {
				path = *v
				continue
			}
			if strict {
				return "", false, &os.PathError{Op: "stat", Path: newpath, Err: syscall.ELOOP}
			}
			return joinPath(newpath, rest), false, nil
		}
		seen[newpath] = nil
		target, err := os.Readlink(newpath)
		if err != nil {
			return "", false, err
		}
		var ok bool
		path, ok, err = joinRealpath(path, target, strict, seen)
		if err != nil {
			return "", false, err
		}
		if !ok {
			return joinPath(path, rest), false, nil
		}
		cp := path
		seen[newpath] = &cp
	}
	return path, true, nil
}

func joinPath(a, b string) string {
	if b == "" {
		return a
	}
	if a == "" {
		return b
	}
	if strings.HasSuffix(a, "/") {
		return a + b
	}
	return a + "/" + b
}

// RelativeTo replica Path.relative_to() como prueba de contención: true si
// target es base o cuelga de base (comparación por componentes).
func RelativeTo(target, base string) bool {
	if target == base {
		return true
	}
	b := strings.TrimRight(base, "/")
	return strings.HasPrefix(target, b+"/")
}

// IsDir es Path.is_dir() (sigue symlinks; false ante cualquier error).
func IsDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// IsFile es Path.is_file().
func IsFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

// Exists es Path.exists().
func Exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// IsSymlink es Path.is_symlink().
func IsSymlink(p string) bool {
	st, err := os.Lstat(p)
	return err == nil && st.Mode()&os.ModeSymlink != 0
}

// Splitext es os.path.splitext().
func Splitext(p string) (string, string) {
	sep := strings.LastIndexByte(p, '/')
	dot := strings.LastIndexByte(p, '.')
	if dot > sep {
		// Saltar puntos iniciales del nombre base.
		i := sep + 1
		for i < dot {
			if p[i] != '.' {
				return p[:dot], p[dot:]
			}
			i++
		}
	}
	return p, ""
}

// pySplit es posixpath.split().
func pySplit(p string) (string, string) {
	i := strings.LastIndexByte(p, '/') + 1
	head, tail := p[:i], p[i:]
	if head != "" && strings.Trim(head, "/") != "" {
		head = strings.TrimRight(head, "/")
	}
	return head, tail
}

// Stem es Path.stem para nombres con extensión ("a.tar.gz" → "a.tar").
func Stem(name string) string {
	base := filepath.Base(name)
	if i := strings.LastIndexByte(base, '.'); i > 0 && i < len(base)-1 {
		return base[:i]
	}
	return base
}

// ─── mimetypes.guess_type ────────────────────────────────────────────────────

var (
	mimeOnce sync.Once
	mimeMap  map[string]string
)

var mimeKnownFiles = []string{
	"/etc/mime.types", "/etc/httpd/mime.types", "/etc/httpd/conf/mime.types",
	"/etc/apache/mime.types", "/etc/apache2/mime.types",
	"/usr/local/etc/httpd/conf/mime.types", "/usr/local/lib/netscape/mime.types",
	"/usr/local/etc/httpd/conf/mime.types", "/usr/local/etc/mime.types",
}

func loadMime() {
	mimeMap = make(map[string]string, len(pyMimeDefaults)+1024)
	for k, v := range pyMimeDefaults {
		mimeMap[k] = v
	}
	for _, f := range mimeKnownFiles {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			words := py.Split(line)
			for i, w := range words {
				if strings.HasPrefix(w, "#") {
					words = words[:i]
					break
				}
			}
			if len(words) == 0 {
				continue
			}
			for _, suff := range words[1:] {
				mimeMap["."+suff] = words[0]
			}
		}
	}
}

var mimeSuffixMap = map[string]string{
	".svgz": ".svg.gz", ".tgz": ".tar.gz", ".taz": ".tar.gz", ".tz": ".tar.gz",
	".tbz2": ".tar.bz2", ".txz": ".tar.xz",
}

var mimeEncodings = map[string]bool{".gz": true, ".Z": true, ".bz2": true, ".xz": true, ".br": true}

// GuessType replica mimetypes.guess_type(name)[0] ("" = None).
func GuessType(name string) string {
	mimeOnce.Do(loadMime)
	base, ext := Splitext(name)
	for {
		repl, ok := mimeSuffixMap[strings.ToLower(ext)]
		if !ok {
			break
		}
		base, ext = Splitext(base + repl)
	}
	if mimeEncodings[ext] {
		base, ext = Splitext(base)
	}
	return mimeMap[strings.ToLower(ext)]
}

// PurePath normaliza una ruta como pathlib.PurePosixPath: colapsa barras
// repetidas y componentes "." y quita la barra final (sin tocar "..").
func PurePath(p string) string {
	if p == "" {
		return "."
	}
	abs := strings.HasPrefix(p, "/")
	var parts []string
	for _, c := range strings.Split(p, "/") {
		if c == "" || c == "." {
			continue
		}
		parts = append(parts, c)
	}
	out := strings.Join(parts, "/")
	if abs {
		// pathlib conserva exactamente dos barras iniciales ("//x").
		if strings.HasPrefix(p, "//") && !strings.HasPrefix(p, "///") {
			return "//" + out
		}
		return "/" + out
	}
	if out == "" {
		return "."
	}
	return out
}
