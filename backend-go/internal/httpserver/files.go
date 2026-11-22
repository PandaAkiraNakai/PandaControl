package httpserver

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"apppanda/internal/core"
	"apppanda/internal/py"
	"apppanda/internal/pyjson"
)

// ─── Nombres de archivo y rutas ──────────────────────────────────────────────

const maxFilename = 255

// filenameRe replica _FILENAME_RE con re.match(...$): el $ de Python también
// acepta un salto de línea final.
var filenameRe = regexp.MustCompile(`^[A-Za-z0-9._\-+=@\(\) ,'¡!¿?áéíóúñÁÉÍÓÚÑ]+\n?$`)

// safeFilename devuelve el nombre limpio o "" si es inválido.
func safeFilename(name string) string {
	if name == "" || py.Len(name) > maxFilename {
		return ""
	}
	if strings.ContainsAny(name, "/\\") || name == "." || name == ".." || strings.HasPrefix(name, ".") {
		return ""
	}
	if !filenameRe.MatchString(name) {
		return ""
	}
	return name
}

func (q *req) filesEnabled() bool { return q.s.api.cfg().Sub("files").Bool("enabled", true) }

// sharedDirs son los [files].shared_dirs existentes, ya resueltos.
func (q *req) sharedDirs() []string {
	files := q.s.api.cfg().Sub("files")
	out := []string{}
	for _, raw := range files.List("shared_dirs") {
		entry := pyStr(raw)
		p, err := core.Realpath(core.ExpandUser(entry), false)
		if err == nil && core.IsDir(p) {
			out = append(out, p)
		}
	}
	return out
}

// pyStr es str() para valores de la config.
func pyStr(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return pyjson.FloatRepr(x)
	case bool:
		if x {
			return "True"
		}
		return "False"
	}
	return fmt.Sprint(v)
}

func (q *req) resolveDir(idxStr string) (string, bool) {
	idx, ok := py.ParseInt(idxStr)
	if !ok {
		return "", false
	}
	dirs := q.sharedDirs()
	if idx >= 0 && idx < len(dirs) {
		return dirs[idx], true
	}
	return "", false
}

// resolvePath resuelve shared_dir[idx]/rel garantizando que el resultado
// queda dentro del shared_dir (anti path-traversal y anti-symlink).
func (q *req) resolvePath(idxStr, rel string) (string, bool) {
	base, ok := q.resolveDir(idxStr)
	if !ok {
		return "", false
	}
	rel = strings.Trim(py.Strip(rel), "/")
	joined := base
	if rel != "" {
		joined = base + "/" + rel
	}
	target, err := core.Realpath(joined, false)
	if err != nil || !core.RelativeTo(target, base) {
		return "", false
	}
	return target, true
}

func fileName(p string) string {
	if p == "/" {
		return ""
	}
	return filepath.Base(p)
}

// pyOSError da el texto de un OSError de Python: "[Errno N] Mensaje: 'ruta'".
func pyOSError(err error) string {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return err.Error()
	}
	msg := errno.Error()
	if msg != "" {
		msg = strings.ToUpper(msg[:1]) + msg[1:]
	}
	var pe *fs.PathError
	var le *os.LinkError
	switch {
	case errors.As(err, &le):
		return fmt.Sprintf("[Errno %d] %s: %s -> %s", int(errno), msg, py.Repr(le.Old), py.Repr(le.New))
	case errors.As(err, &pe):
		return fmt.Sprintf("[Errno %d] %s: %s", int(errno), msg, py.Repr(pe.Path))
	}
	return fmt.Sprintf("[Errno %d] %s", int(errno), msg)
}

// ─── Listado ─────────────────────────────────────────────────────────────────

func (q *req) filesList() *pyjson.Obj {
	files := q.s.api.cfg().Sub("files")
	if !files.Bool("enabled", true) {
		return pyjson.New("enabled", false, "dirs", []any{})
	}
	qs := q.qs()
	dirs := q.sharedDirs()
	dirParam, hasDir := qs["dir"]
	if !hasDir {
		uploadTo := ""
		if len(dirs) > 0 {
			uploadTo = dirs[0]
		}
		list := []*pyjson.Obj{}
		for i, p := range dirs {
			label := fileName(p)
			if label == "" {
				label = p
			}
			list = append(list, pyjson.New("idx", i, "path", p, "label", label))
		}
		return pyjson.New("enabled", true, "upload_to", uploadTo,
			"max_upload_mb", files.Int("max_upload_mb", 500), "dirs", list)
	}
	rel := qs["rel"]
	target, ok := q.resolvePath(dirParam, rel)
	if !ok {
		return pyjson.New("error", "dir inválido")
	}
	if !core.IsDir(target) {
		return pyjson.New("error", "no es un directorio")
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return pyjson.New("error", "sin permisos")
		}
		panic(err)
	}
	type item struct {
		name  string
		isDir bool
	}
	items := make([]item, 0, len(entries))
	for _, e := range entries {
		items = append(items, item{e.Name(), core.IsDir(filepath.Join(target, e.Name()))})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].isDir != items[j].isDir {
			return items[i].isDir
		}
		return strings.ToLower(items[i].name) < strings.ToLower(items[j].name)
	})
	list := []*pyjson.Obj{}
	for _, it := range items {
		if strings.HasPrefix(it.name, ".") {
			continue
		}
		st, err := os.Stat(filepath.Join(target, it.name))
		if err != nil {
			continue
		}
		list = append(list, pyjson.New(
			"name", it.name,
			"size", st.Size(),
			"mtime", st.ModTime().Unix(),
			"is_dir", st.IsDir(),
		))
	}
	dirIdx, _ := py.ParseInt(dirParam)
	return pyjson.New("enabled", true, "dir_idx", dirIdx, "rel", strings.Trim(py.Strip(rel), "/"),
		"path", target, "files", list)
}

// pyQuote replica urllib.parse.quote(s, safe="").
func pyQuote(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '_' || c == '.' || c == '-' || c == '~' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func (q *req) streamFile(path string, size int64, headers map[string]string) {
	h := q.w.Header()
	for k, v := range headers {
		h.Set(k, v)
	}
	h.Set("Content-Length", strconv.FormatInt(size, 10))
	q.w.WriteHeader(200)
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = io.CopyN(q.w, f, size)
}

func (q *req) filesDownload() {
	const route = "/api/v1/files/download"
	if !q.filesEnabled() {
		q.errResp(403, "files disabled")
		q.audit(route, 403)
		return
	}
	qs := q.qs()
	base, okBase := q.resolveDir(qs["dir"])
	target, okTarget := q.resolvePath(qs["dir"], qs["rel"])
	name := safeFilename(qs["name"])
	if !okBase || !okTarget || name == "" || !core.IsDir(target) {
		q.errResp(400, "dir/rel/name inválidos")
		q.audit(route, 400)
		return
	}
	path := filepath.Join(target, name)
	if !core.IsFile(path) {
		q.errResp(404, "no existe")
		q.audit(route, 404)
		return
	}
	real, err := core.Realpath(path, true)
	if err != nil || !core.RelativeTo(real, base) {
		q.errResp(403, "fuera del shared_dir")
		q.audit(route, 403)
		return
	}
	st, err := os.Stat(path)
	if err != nil {
		panic(err)
	}
	ctype := core.GuessType(name)
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	q.streamFile(path, st.Size(), map[string]string{
		"Content-Type":        ctype,
		"Content-Disposition": "attachment; filename*=UTF-8''" + pyQuote(name),
	})
	q.s.api.Ctx.Audit.Log("files_download", "dir", target, "name", name, "size", st.Size())
}

func uuidHex() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return hex.EncodeToString(b[:])
}

func (q *req) filesUpload() *pyjson.Obj {
	files := q.s.api.cfg().Sub("files")
	if !files.Bool("enabled", true) {
		py.Raise("files disabled")
	}
	if len(q.sharedDirs()) == 0 {
		py.Raise("no hay shared_dirs configurados")
	}
	dirIdx := py.Strip(q.r.Header.Get("X-Dir"))
	if dirIdx == "" {
		dirIdx = "0"
	}
	rel := py.UnquoteLoose(py.Strip(q.r.Header.Get("X-Rel")))
	targetDir, ok := q.resolvePath(dirIdx, rel)
	if !ok || !core.IsDir(targetDir) {
		return pyjson.New("result", "error", "error", "destino inválido")
	}
	name := safeFilename(py.UnquoteLoose(py.Strip(q.r.Header.Get("X-Filename"))))
	if name == "" {
		return pyjson.New("result", "error", "error", "X-Filename inválido")
	}
	length := int64(0)
	if v, ok := py.ParseInt(q.r.Header.Get("Content-Length")); ok {
		length = int64(v)
	}
	maxBytes := int64(files.Int("max_upload_mb", 500)) * 1024 * 1024
	if length <= 0 || length > maxBytes {
		return pyjson.New("result", "error",
			"error", fmt.Sprintf("size inválido (max %d MB)", maxBytes/(1024*1024)))
	}
	// Nombre temporal único por petición: dos subidas simultáneas con el
	// mismo X-Filename nunca comparten el .part.
	tmp := filepath.Join(targetDir, ".upload-"+uuidHex()+".part")
	fail := func(err error) *pyjson.Obj {
		_ = os.Remove(tmp)
		return pyjson.New("result", "error", "error", "escribir: "+pyOSError(err))
	}
	fp, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return fail(err)
	}
	n, copyErr := io.CopyN(fp, q.r.Body, length)
	closeErr := fp.Close()
	if copyErr != nil && !errors.Is(copyErr, io.EOF) && !errors.Is(copyErr, io.ErrUnexpectedEOF) {
		var pe *fs.PathError
		if errors.As(copyErr, &pe) {
			return fail(copyErr)
		}
	}
	if closeErr != nil {
		return fail(closeErr)
	}
	if n < length {
		_ = os.Remove(tmp)
		return pyjson.New("result", "error", "error", "stream incompleto")
	}
	// El nombre final se decide recién acá, con los bytes en disco y bajo
	// lock: cierra la ventana TOCTOU entre dos subidas con el mismo nombre.
	q.s.uploadMu.Lock()
	final := filepath.Join(targetDir, name)
	if core.Exists(final) {
		stem, ext := name, ""
		if i := strings.LastIndexByte(name, '.'); i >= 0 {
			stem, ext = name[:i], name[i+1:]
		}
		for i := 1; i < 1000; i++ {
			cand := fmt.Sprintf("%s (%d)", stem, i)
			if ext != "" {
				cand += "." + ext
			}
			if c := filepath.Join(targetDir, cand); !core.Exists(c) {
				final = c
				break
			}
		}
	}
	err = os.Rename(tmp, final)
	q.s.uploadMu.Unlock()
	if err != nil {
		return fail(err)
	}
	q.s.api.Ctx.Audit.Log("files_upload", "dir", targetDir, "name", filepath.Base(final), "size", length)
	return pyjson.New("result", "ok", "saved_as", filepath.Base(final), "path", final, "size", length)
}

// ─── Gestión (mkdir / rename / delete / open) ────────────────────────────────

func bodyStr(data *pyjson.Obj, key string, def any) string {
	return pyStr(pyValue(data.GetOr(key, def)))
}

// pyValue convierte valores decodificados para str(): None → "None".
func pyValue(v any) any {
	if v == nil {
		return "None"
	}
	if o, ok := v.(*pyjson.Obj); ok {
		return py.Repr(o)
	}
	if l, ok := v.([]any); ok {
		return py.Repr(l)
	}
	return v
}

// relArg es data.get("rel", "") con la semántica de `(rel or "")`.
func relArg(data *pyjson.Obj) string {
	return stripOr(data.GetOr("rel", ""), "")
}

func (q *req) filesMkdir() *pyjson.Obj {
	if !q.filesEnabled() {
		return pyjson.New("result", "error", "error", "files disabled")
	}
	data := q.body()
	parent, ok := q.resolvePath(bodyStr(data, "dir", "0"), relArg(data))
	name := safeFilename(bodyStr(data, "name", ""))
	if !ok || !core.IsDir(parent) || name == "" {
		return pyjson.New("result", "error", "error", "dir/rel/name inválidos")
	}
	newDir := filepath.Join(parent, name)
	if core.Exists(newDir) {
		return pyjson.New("result", "error", "error", "ya existe")
	}
	if err := os.Mkdir(newDir, 0o755); err != nil {
		return pyjson.New("result", "error", "error", py.Trunc(pyOSError(err), 200))
	}
	q.s.api.Ctx.Audit.Log("files_mkdir", "path", newDir)
	return pyjson.New("result", "ok", "name", name)
}

func (q *req) filesRename() *pyjson.Obj {
	if !q.filesEnabled() {
		return pyjson.New("result", "error", "error", "files disabled")
	}
	data := q.body()
	parent, ok := q.resolvePath(bodyStr(data, "dir", "0"), relArg(data))
	name := safeFilename(bodyStr(data, "name", ""))
	newName := safeFilename(bodyStr(data, "new_name", ""))
	if !ok || !core.IsDir(parent) || name == "" || newName == "" {
		return pyjson.New("result", "error", "error", "dir/rel/name inválidos")
	}
	src, dst := filepath.Join(parent, name), filepath.Join(parent, newName)
	if !core.Exists(src) {
		return pyjson.New("result", "error", "error", "origen no existe")
	}
	if core.Exists(dst) {
		return pyjson.New("result", "error", "error", "destino ya existe")
	}
	if err := os.Rename(src, dst); err != nil {
		return pyjson.New("result", "error", "error", py.Trunc(pyOSError(err), 200))
	}
	q.s.api.Ctx.Audit.Log("files_rename", "src", src, "dst", dst)
	return pyjson.New("result", "ok", "name", newName)
}

func (q *req) filesDelete() *pyjson.Obj {
	if !q.filesEnabled() {
		return pyjson.New("result", "error", "error", "files disabled")
	}
	data := q.body()
	dir := bodyStr(data, "dir", "0")
	base, okBase := q.resolveDir(dir)
	parent, ok := q.resolvePath(dir, relArg(data))
	name := safeFilename(bodyStr(data, "name", ""))
	if !okBase || !ok || !core.IsDir(parent) || name == "" {
		return pyjson.New("result", "error", "error", "dir/rel/name inválidos")
	}
	path := filepath.Join(parent, name)
	link := core.IsSymlink(path)
	if !link {
		real, err := core.Realpath(path, true)
		if err != nil || !core.RelativeTo(real, base) {
			return pyjson.New("result", "error", "error", "fuera del shared_dir")
		}
	}
	recursive := py.Truthy(data.GetOr("recursive", nil))
	var err error
	if core.IsDir(path) && !link {
		if recursive {
			err = os.RemoveAll(path)
		} else {
			err = syscall.Rmdir(path)
			if err != nil {
				err = &fs.PathError{Op: "rmdir", Path: path, Err: err}
			}
		}
	} else {
		err = syscall.Unlink(path)
		if err != nil {
			err = &fs.PathError{Op: "unlink", Path: path, Err: err}
		}
	}
	if err != nil {
		return pyjson.New("result", "error", "error", py.Trunc(pyOSError(err), 200))
	}
	q.s.api.Ctx.Audit.Log("files_delete", "path", path, "recursive", recursive)
	return pyjson.New("result", "ok", "name", name)
}

func (q *req) filesOpen() *pyjson.Obj {
	if !q.filesEnabled() {
		return pyjson.New("result", "error", "error", "files disabled")
	}
	data := q.body()
	dir := bodyStr(data, "dir", "0")
	base, okBase := q.resolveDir(dir)
	parent, ok := q.resolvePath(dir, relArg(data))
	name := safeFilename(bodyStr(data, "name", ""))
	if !okBase || !ok || name == "" {
		return pyjson.New("result", "error", "error", "dir/rel/name inválidos")
	}
	path := filepath.Join(parent, name)
	if !core.Exists(path) {
		return pyjson.New("result", "error", "error", "no existe")
	}
	real, err := core.Realpath(path, true)
	if err != nil || !core.RelativeTo(real, base) {
		return pyjson.New("result", "error", "error", "fuera del shared_dir")
	}
	env := core.BaseEnv("XDG_RUNTIME_DIR", core.RuntimeDir(), "LC_ALL", "C")
	r := core.Exec([]string{"systemd-run", "--user", "--collect", "--quiet", "--", "xdg-open", path},
		10*time.Second, core.Opts{Env: env})
	switch {
	case r.Timeout:
		return pyjson.New("result", "error", "error", "timeout")
	case r.NotFound, r.Err != nil:
		return pyjson.New("result", "error", "error", "systemd-run no encontrado")
	}
	if r.RC != 0 {
		msg := py.Trunc(py.Strip(firstNonEmpty(r.Stderr, r.Stdout)), 200)
		if msg == "" {
			msg = fmt.Sprintf("exit %d", r.RC)
		}
		return pyjson.New("result", "error", "error", msg)
	}
	q.s.api.Ctx.Audit.Log("files_open", "path", path)
	return pyjson.New("result", "ok", "name", name)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
