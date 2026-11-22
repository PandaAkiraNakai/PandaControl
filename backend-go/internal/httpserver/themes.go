package httpserver

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"apppanda/internal/core"
	"apppanda/internal/py"
	"apppanda/internal/pyjson"
)

// ─── Temas (módulo Temas) ────────────────────────────────────────────────────
//
// Cada *.json de la carpeta de temas define una paleta. Se ignora cualquier
// archivo que no parsee o al que le falte un color: un tema a medias nunca
// rompe la lista.

var hexRe = regexp.MustCompile(`^#(?:[0-9a-fA-F]{6}|[0-9a-fA-F]{8})\n?$`)

var themeKeys = []string{
	"background", "surface", "surfaceHigh", "onSurface", "onSurfaceMuted",
	"yellow", "magenta", "cyan", "green", "red", "orange",
}

var (
	themeFonts      = []string{"default", "sans", "serif", "mono"}
	themeIconStyles = []string{"outlined", "filled", "rounded", "sharp"}
	themeBGEffects  = []string{"", "matrixRain", "equalizer", "pokedex"}
)

const chromeMax = 4

func (q *req) themesDir() string {
	raw := q.s.api.cfg().Sub("themes").GetOr("dir", "~/.config/apppanda-backend/temas")
	return core.PurePath(core.ExpandUser(pyStr(raw)))
}

// inStrings es `v in (...)` para un valor decodificado de JSON.
func inStrings(v any, options []string) (string, bool) {
	s, ok := v.(string)
	if !ok {
		return "", false
	}
	for _, o := range options {
		if s == o {
			return s, true
		}
	}
	return "", false
}

func clampInt(v any, def, lo, hi int) int {
	n, ok := py.ToInt(v)
	if !ok {
		return def
	}
	return max(lo, min(hi, n))
}

// sortedEntries lista una carpeta ordenada por nombre en minúsculas.
func sortedEntries(dir string) []fs.DirEntry {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	sort.SliceStable(entries, func(i, j int) bool {
		return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name())
	})
	return entries
}

func (q *req) themes() *pyjson.Obj {
	base := q.themesDir()
	themes := []*pyjson.Obj{}
	if core.IsDir(base) {
		loadDir := func(folder, category string) {
			for _, e := range sortedEntries(folder) {
				name := e.Name()
				if !strings.HasSuffix(name, ".json") || strings.HasPrefix(name, ".") {
					continue
				}
				data, err := os.ReadFile(filepath.Join(folder, name))
				if err != nil {
					continue
				}
				raw, err := pyjson.Decode(data)
				if err != nil {
					continue
				}
				id := strings.TrimSuffix(name, ".json")
				if id == "" {
					id = name
				}
				if category != "" {
					id = category + "/" + id
				}
				if t := parseTheme(id, raw, folder, category); t != nil {
					themes = append(themes, t)
				}
			}
		}
		loadDir(base, "")
		for _, sub := range sortedEntries(base) {
			full := filepath.Join(base, sub.Name())
			if core.IsDir(full) && !strings.HasPrefix(sub.Name(), ".") {
				loadDir(full, sub.Name())
			}
		}
	}
	return pyjson.New("dir", base, "themes", themes)
}

func parseTheme(themeID string, raw any, folder, category string) *pyjson.Obj {
	obj, ok := raw.(*pyjson.Obj)
	if !ok {
		return nil
	}
	colorsIn, ok := obj.GetOr("colors", nil).(*pyjson.Obj)
	if !ok {
		return nil
	}
	colors := pyjson.New()
	for _, k := range themeKeys {
		v, ok := colorsIn.GetOr(k, nil).(string)
		if !ok || !hexRe.MatchString(py.Strip(v)) {
			return nil // tema incompleto o inválido: se ignora
		}
		colors.Set(k, strings.ToUpper(py.Strip(v)))
	}
	name, ok := obj.GetOr("name", nil).(string)
	if !ok || py.Strip(name) == "" {
		name = themeID
	}
	font, ok := inStrings(obj.GetOr("font", "default"), themeFonts)
	if !ok {
		font = "default"
	}
	iconStyle, ok := inStrings(obj.GetOr("iconStyle", "outlined"), themeIconStyles)
	if !ok {
		iconStyle = "outlined"
	}
	bgEffect, ok := inStrings(obj.GetOr("backgroundEffect", ""), themeBGEffects)
	if !ok {
		bgEffect = ""
	}
	chrome, ok := obj.GetOr("chrome", "auto").(string)
	if !ok || py.Len(chrome) > chromeMax {
		chrome = "auto"
	}
	var candidates []string
	if list, ok := obj.GetOr("backgroundImages", nil).([]any); ok {
		for _, x := range list {
			if s, ok := x.(string); ok {
				candidates = append(candidates, s)
			}
		}
	}
	one, has := obj.Get("backgroundImage")
	if !has {
		one = obj.GetOr("background_image", nil)
	}
	if s, ok := one.(string); ok {
		candidates = append(candidates, s)
	}
	images := []string{}
	for _, c := range candidates {
		c = py.Strip(c)
		if c == "" {
			continue
		}
		safe := safeFilename(c)
		if safe == "" || !core.IsFile(filepath.Join(folder, safe)) {
			continue
		}
		dup := false
		for _, im := range images {
			if im == safe {
				dup = true
			}
		}
		if !dup {
			images = append(images, safe)
		}
	}
	first := ""
	if len(images) > 0 {
		first = images[0]
	}
	return pyjson.New(
		"id", themeID,
		"name", py.Strip(name),
		"category", category,
		"dark", py.Truthy(obj.GetOr("dark", true)),
		"font", font,
		"iconStyle", iconStyle,
		"corner", clampInt(obj.GetOr("corner", int64(12)), 12, 0, 48),
		"border", clampInt(obj.GetOr("border", int64(1)), 1, 0, 8),
		"backgroundImage", first,
		"backgroundImages", images,
		"backgroundEffect", bgEffect,
		"chrome", chrome,
		"colors", colors,
	)
}

// findImage busca name en la carpeta de temas y sus subcarpetas (como
// base.rglob(name)): primero la raíz y después cada nivel, sin seguir symlinks
// de directorios.
func findImage(base, name string) string {
	if p := filepath.Join(base, name); core.IsFile(p) {
		return p
	}
	found := ""
	_ = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil || found != "" {
			return nil
		}
		if p != base && d.Name() == name && core.IsFile(p) {
			found = p
			return fs.SkipAll
		}
		return nil
	})
	return found
}

func (q *req) themesImage() {
	const route = "/api/v1/themes/image"
	base := q.themesDir()
	name := safeFilename(q.qs()["name"])
	if name == "" || !core.IsDir(base) {
		q.errResp(400, "name inválido")
		q.audit(route, 400)
		return
	}
	path := findImage(base, name)
	if path == "" {
		q.errResp(404, "no existe")
		q.audit(route, 404)
		return
	}
	real, err1 := core.Realpath(path, true)
	baseReal, err2 := core.Realpath(base, false)
	if err1 != nil || err2 != nil || !core.RelativeTo(real, baseReal) {
		q.errResp(403, "fuera de la carpeta de temas")
		q.audit(route, 403)
		return
	}
	ctype := core.GuessType(name)
	if !strings.HasPrefix(ctype, "image/") {
		q.errResp(415, "no es imagen")
		q.audit(route, 415)
		return
	}
	st, err := os.Stat(path)
	if err != nil {
		panic(err)
	}
	q.streamFile(path, st.Size(), map[string]string{
		"Content-Type":  ctype,
		"Cache-Control": "max-age=86400",
	})
	q.audit(route, 200)
}
