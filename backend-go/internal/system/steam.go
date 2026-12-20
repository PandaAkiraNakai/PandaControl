package system

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"apppanda/internal/config"
	"apppanda/internal/core"
	"apppanda/internal/pyjson"
)

var (
	vdfPathRe   = regexp.MustCompile(`"path"\s*"([^"]+)"`)
	acfAppIDRe  = regexp.MustCompile(`"appid"\s*"(\d+)"`)
	acfNameRe   = regexp.MustCompile(`"name"\s*"([^"]+)"`)
	skipGameSub = []string{"Steam Linux Runtime", "Proton", "Steamworks"}
)

// readIgnore lee un archivo como texto UTF-8 ignorando bytes inválidos
// (errors="ignore").
func readIgnore(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.ToValidUTF8(string(data), ""), nil
}

// SteamLibraryPaths devuelve las carpetas steamapps de las bibliotecas.
func SteamLibraryPaths() []string {
	def := filepath.Join(core.Home(), ".local/share/Steam/steamapps")
	vdf := filepath.Join(def, "libraryfolders.vdf")
	var libs []string
	if core.Exists(vdf) {
		if text, err := readIgnore(vdf); err == nil {
			for _, m := range vdfPathRe.FindAllStringSubmatch(text, -1) {
				p := filepath.Join(m[1], "steamapps")
				dup := false
				for _, l := range libs {
					if l == p {
						dup = true
						break
					}
				}
				if !dup {
					libs = append(libs, p)
				}
			}
		}
	}
	if len(libs) == 0 && core.Exists(def) {
		libs = append(libs, def)
	}
	out := []string{}
	for _, p := range libs {
		if core.Exists(p) {
			out = append(out, p)
		}
	}
	return out
}

// SteamGames lista los juegos instalados ({appid, name, cover}) y los que no
// son de Steam agregados a la biblioteca (además shortcut y shortcut_id),
// ordenados por nombre. cover dice si hay carátula para pedir.
func SteamGames(cfg *config.Map) []*pyjson.Obj {
	exclude := map[string]bool{}
	for _, a := range cfg.Sub("steam").Strings("exclude_appids", nil) {
		exclude[a] = true
	}
	games := []*pyjson.Obj{}
	names := map[*pyjson.Obj]string{}
	seen := map[string]bool{}
	for _, base := range SteamLibraryPaths() {
		matches, _ := filepath.Glob(filepath.Join(base, "appmanifest_*.acf"))
		for _, f := range matches {
			text, err := readIgnore(f)
			if err != nil {
				continue
			}
			mID := acfAppIDRe.FindStringSubmatch(text)
			mName := acfNameRe.FindStringSubmatch(text)
			if mID == nil || mName == nil {
				continue
			}
			appid := mID[1]
			if exclude[appid] || seen[appid] {
				continue
			}
			name := mName[1]
			skip := false
			for _, s := range skipGameSub {
				if strings.Contains(name, s) {
					skip = true
					break
				}
			}
			if skip {
				continue
			}
			seen[appid] = true
			g := pyjson.New("appid", appid, "name", name, "cover", SteamCoverPath(appid) != "")
			names[g] = strings.ToLower(name)
			games = append(games, g)
		}
	}
	// Juegos que no son de Steam, agregados a mano a la biblioteca. Su
	// "appid" es el id de 64 bits que entiende steam://rungameid/; el id corto
	// va aparte porque es el que Steam usa en RunningAppID y en "AppId=".
	for _, sc := range SteamShortcuts() {
		short := strconv.FormatUint(uint64(sc.AppID), 10)
		gameID := sc.GameID()
		if sc.Hidden || sc.Name == "" || exclude[short] || exclude[gameID] || seen[gameID] {
			continue
		}
		seen[gameID] = true
		g := pyjson.New("appid", gameID, "name", sc.Name, "shortcut", true, "shortcut_id", short,
			"cover", SteamCoverPath(gameID) != "")
		names[g] = strings.ToLower(sc.Name)
		games = append(games, g)
	}
	sort.SliceStable(games, func(i, j int) bool { return names[games[i]] < names[games[j]] })
	return games
}

// ─── Juegos que no son de Steam ──────────────────────────────────────────────

// Shortcut es un juego agregado a Steam con "Agregar un juego que no es de
// Steam" (o por un lanzador como Hydra o Heroic).
type Shortcut struct {
	AppID  uint32
	Name   string
	Hidden bool
}

// GameID es el identificador de 64 bits con que Steam lanza un acceso directo:
// steam://rungameid/<GameID>. El appid corto solo no sirve para lanzarlo.
func (s Shortcut) GameID() string {
	return strconv.FormatUint(uint64(s.AppID)<<32|0x02000000, 10)
}

// SteamShortcuts lee los accesos directos de todas las cuentas de Steam del
// equipo (userdata/<cuenta>/config/shortcuts.vdf).
func SteamShortcuts() []Shortcut {
	root := filepath.Join(core.Home(), ".local/share/Steam/userdata")
	files, _ := filepath.Glob(filepath.Join(root, "*", "config", "shortcuts.vdf"))
	var out []Shortcut
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		out = append(out, ParseShortcuts(data)...)
	}
	return out
}

// Tipos de valor del VDF binario de Steam.
const (
	vdfMap    = 0x00
	vdfString = 0x01
	vdfInt32  = 0x02
	vdfFloat  = 0x03
	vdfUint64 = 0x07
	vdfEnd    = 0x08
	vdfEndAlt = 0x0B
	// Tope de anidación: un archivo corrupto no puede agotar la pila.
	vdfMaxDepth = 16
)

// ParseShortcuts interpreta un shortcuts.vdf. El archivo es un VDF binario:
// cada entrada es <tipo><clave>\0<valor>, con mapas anidados que cierran con
// 0x08. Ante un archivo truncado o corrupto devuelve lo que alcanzó a leer.
func ParseShortcuts(data []byte) []Shortcut {
	root, _ := parseVDFMap(data, 0, 0)
	entries, _ := root["shortcuts"].(map[string]any)
	// Las claves son los índices "0", "1", …: se ordenan para que el
	// resultado sea estable.
	keys := make([]string, 0, len(entries))
	for k := range entries {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, errA := strconv.Atoi(keys[i])
		b, errB := strconv.Atoi(keys[j])
		if errA != nil || errB != nil {
			return keys[i] < keys[j]
		}
		return a < b
	})
	var out []Shortcut
	for _, k := range keys {
		e, ok := entries[k].(map[string]any)
		if !ok {
			continue
		}
		id, _ := e["appid"].(uint32)
		name, _ := e["appname"].(string)
		hidden, _ := e["ishidden"].(uint32)
		if id == 0 {
			continue
		}
		out = append(out, Shortcut{AppID: id, Name: strings.TrimSpace(name), Hidden: hidden != 0})
	}
	return out
}

// parseVDFMap lee un mapa desde pos y devuelve el mapa y la posición
// siguiente. Las claves se pasan a minúsculas: Steam escribe "AppName" o
// "appname" según la versión.
func parseVDFMap(data []byte, pos, depth int) (map[string]any, int) {
	out := map[string]any{}
	if depth > vdfMaxDepth {
		return out, len(data)
	}
	cstr := func() (string, bool) {
		end := pos
		for end < len(data) && data[end] != 0 {
			end++
		}
		if end >= len(data) {
			return "", false
		}
		s := strings.ToValidUTF8(string(data[pos:end]), "")
		pos = end + 1
		return s, true
	}
	for pos < len(data) {
		typ := data[pos]
		pos++
		if typ == vdfEnd || typ == vdfEndAlt {
			return out, pos
		}
		key, ok := cstr()
		if !ok {
			return out, len(data)
		}
		key = strings.ToLower(key)
		switch typ {
		case vdfMap:
			var sub map[string]any
			sub, pos = parseVDFMap(data, pos, depth+1)
			out[key] = sub
		case vdfString:
			v, ok := cstr()
			if !ok {
				return out, len(data)
			}
			out[key] = v
		case vdfInt32, vdfFloat:
			if pos+4 > len(data) {
				return out, len(data)
			}
			out[key] = binary.LittleEndian.Uint32(data[pos : pos+4])
			pos += 4
		case vdfUint64:
			if pos+8 > len(data) {
				return out, len(data)
			}
			out[key] = binary.LittleEndian.Uint64(data[pos : pos+8])
			pos += 8
		default:
			// Tipo desconocido: no se sabe cuánto ocupa, se deja de leer.
			return out, len(data)
		}
	}
	return out, pos
}

// ─── Carátulas ───────────────────────────────────────────────────────────────

// coverExts son las extensiones de imagen que Steam guarda para el arte.
var coverExts = []string{".jpg", ".jpeg", ".png", ".webp"}

// firstFile devuelve el primer patrón (glob) que calza con un archivo regular.
func firstFile(patterns ...string) string {
	for _, pat := range patterns {
		matches, _ := filepath.Glob(pat)
		sort.Strings(matches)
		for _, m := range matches {
			if st, err := os.Stat(m); err == nil && st.Mode().IsRegular() {
				return m
			}
		}
	}
	return ""
}

// SteamCoverPath devuelve la ruta de la carátula vertical (600x900) de un
// juego, o "" si no hay. appid es el de la lista de SteamGames: el de la
// tienda, o el id de 64 bits de un juego que no es de Steam.
//
// Busca primero el arte que el usuario puso a mano (userdata/*/config/grid),
// que es además donde viven las carátulas de los juegos que no son de Steam,
// y después la caché de la biblioteca. Si no hay vertical cae a la imagen
// apaisada. appid tiene que ser numérico: con eso el nombre de archivo no
// puede salirse de las carpetas de Steam.
func SteamCoverPath(appid string) string {
	id, err := strconv.ParseUint(appid, 10, 64)
	if err != nil || id == 0 || strconv.FormatUint(id, 10) != appid {
		return ""
	}
	steam := filepath.Join(core.Home(), ".local/share/Steam")
	isShortcut := id>>32 != 0
	artID := appid
	if isShortcut {
		artID = strconv.FormatUint(id>>32, 10)
	}

	grid := filepath.Join(steam, "userdata", "*", "config", "grid")
	var vertical, wide []string
	for _, ext := range coverExts {
		vertical = append(vertical, filepath.Join(grid, artID+"p"+ext))
		wide = append(wide, filepath.Join(grid, artID+ext))
	}
	if p := firstFile(vertical...); p != "" {
		return p
	}
	if isShortcut {
		// Algunos lanzadores guardan la vertical sin la "p".
		return firstFile(wide...)
	}

	cache := filepath.Join(steam, "appcache", "librarycache")
	if p := firstFile(
		filepath.Join(cache, appid, "library_600x900.jpg"),
		filepath.Join(cache, appid, "*", "library_600x900.jpg"),
		filepath.Join(cache, appid, "*", "library_capsule.jpg"),
		filepath.Join(cache, appid+"_library_600x900.jpg"),
	); p != "" {
		return p
	}
	if p := firstFile(wide...); p != "" {
		return p
	}
	return firstFile(
		filepath.Join(cache, appid, "header.jpg"),
		filepath.Join(cache, appid, "*", "library_header.jpg"),
		filepath.Join(cache, appid+"_header.jpg"),
	)
}
