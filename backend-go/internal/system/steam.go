package system

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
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

// SteamGames lista los juegos instalados ({appid, name}), ordenados por nombre.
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
			g := pyjson.New("appid", appid, "name", name)
			names[g] = strings.ToLower(name)
			games = append(games, g)
		}
	}
	sort.SliceStable(games, func(i, j int) bool { return names[games[i]] < names[games[j]] })
	return games
}
