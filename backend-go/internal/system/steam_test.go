package system

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"apppanda/internal/config"
	"apppanda/internal/pyjson"
)

// vdfShortcuts arma un shortcuts.vdf binario como el que escribe Steam.
func vdfShortcuts(entries ...map[string]any) []byte {
	b := []byte{0x00}
	b = append(b, "shortcuts\x00"...)
	for i, e := range entries {
		b = append(b, 0x00)
		b = append(b, byte('0'+i), 0x00)
		// Orden fijo de campos, como en el archivo real.
		for _, k := range []string{"appid", "AppName", "appname", "Exe", "IsHidden"} {
			switch v := e[k].(type) {
			case uint32:
				b = append(b, 0x02)
				b = append(b, k...)
				b = append(b, 0x00)
				b = binary.LittleEndian.AppendUint32(b, v)
			case string:
				b = append(b, 0x01)
				b = append(b, k...)
				b = append(b, 0x00)
				b = append(b, v...)
				b = append(b, 0x00)
			}
		}
		b = append(b, 0x00)
		b = append(b, "tags\x00"...)
		b = append(b, 0x08, 0x08)
	}
	return append(b, 0x08, 0x08)
}

func TestParseShortcuts(t *testing.T) {
	data := vdfShortcuts(
		map[string]any{"appid": uint32(2407072530), "appname": "Crusader Kings III", "Exe": `"/juegos/ck3.exe"`, "IsHidden": uint32(0)},
		map[string]any{"appid": uint32(3603787406), "AppName": " Need for Speed ", "IsHidden": uint32(1)},
		map[string]any{"appname": "Sin id"},
	)
	got := ParseShortcuts(data)
	if len(got) != 2 {
		t.Fatalf("quiero 2 accesos directos, hay %d: %+v", len(got), got)
	}
	if got[0].Name != "Crusader Kings III" || got[0].AppID != 2407072530 || got[0].Hidden {
		t.Errorf("primero: %+v", got[0])
	}
	// (appid << 32) | 0x02000000: lo que espera steam://rungameid/.
	if id := got[0].GameID(); id != "10338297795483533312" {
		t.Errorf("GameID = %s", id)
	}
	if got[1].Name != "Need for Speed" || !got[1].Hidden {
		t.Errorf("segundo: %+v", got[1])
	}
}

// Un archivo cortado o con basura no debe tumbar el servicio.
func TestParseShortcutsCorrupto(t *testing.T) {
	full := vdfShortcuts(map[string]any{"appid": uint32(7), "appname": "Juego"})
	for n := 0; n <= len(full); n++ {
		ParseShortcuts(full[:n])
	}
	ParseShortcuts([]byte{0x00, 'x', 0x00, 0x55, 'y', 0x00})
	ParseShortcuts(nil)
}

func TestSteamGamesIncluyeLosQueNoSonDeSteam(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	apps := filepath.Join(home, ".local/share/Steam/steamapps")
	conf := filepath.Join(home, ".local/share/Steam/userdata/1/config")
	for _, d := range []string{apps, conf} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	acf := "\"AppState\"\n{\n\t\"appid\"\t\t\"620\"\n\t\"name\"\t\t\"Portal 2\"\n}\n"
	if err := os.WriteFile(filepath.Join(apps, "appmanifest_620.acf"), []byte(acf), 0o644); err != nil {
		t.Fatal(err)
	}
	vdf := vdfShortcuts(
		map[string]any{"appid": uint32(2407072530), "appname": "Crusader Kings III"},
		map[string]any{"appid": uint32(11), "appname": "Oculto", "IsHidden": uint32(1)},
		map[string]any{"appid": uint32(12), "appname": "Excluido"},
	)
	if err := os.WriteFile(filepath.Join(conf, "shortcuts.vdf"), vdf, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, _ := config.Parse("[steam]\nexclude_appids = [\"12\"]\n")
	config.ApplyDefaults(cfg)

	games := SteamGames(cfg)
	if len(games) != 2 {
		t.Fatalf("quiero 2 juegos, hay %d", len(games))
	}
	// Orden alfabético: el acceso directo va primero.
	name, _ := games[0].Get("name")
	id, _ := games[0].Get("appid")
	short, _ := games[0].Get("shortcut_id")
	if name != "Crusader Kings III" || id != "10338297795483533312" || short != "2407072530" {
		t.Errorf("acceso directo: %v %v %v", name, id, short)
	}
	if n, _ := games[1].Get("name"); n != "Portal 2" {
		t.Errorf("segundo: %v", n)
	}
	if games[1].Has("shortcut") {
		t.Error("un juego de Steam no lleva la marca shortcut")
	}
}

func TestSteamCoverPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	steam := filepath.Join(home, ".local/share/Steam")
	touch := func(rel string) string {
		p := filepath.Join(steam, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	viejo := touch("appcache/librarycache/620/library_600x900.jpg")
	nuevo := touch("appcache/librarycache/730/abc123/library_capsule.jpg")
	touch("appcache/librarycache/730/def456/library_header.jpg")
	soloAncha := touch("appcache/librarycache/440/header.jpg")
	propia := touch("userdata/1/config/grid/570p.png")
	touch("appcache/librarycache/570/library_600x900.jpg")
	externo := touch("userdata/1/config/grid/2407072530p.jpg")
	touch("userdata/1/config/grid/2407072530.jpg")
	sinP := touch("userdata/1/config/grid/2909028863.jpg")

	cases := map[string]string{
		"620":                  viejo,     // disposición antigua de la caché
		"730":                  nuevo,     // disposición nueva, en subcarpeta
		"440":                  soloAncha, // sin vertical: cae a la apaisada
		"570":                  propia,    // el arte puesto a mano gana
		"10338297795483533312": externo,   // externo: (2407072530 << 32) | 0x02000000
		"12494183829738618880": sinP,      // externo con la vertical sin "p"
		"999":                  "",
		"":                     "",
		"../620":               "",
		"620/../../x":          "",
		"0620":                 "",
	}
	for appid, want := range cases {
		if got := SteamCoverPath(appid); got != want {
			t.Errorf("SteamCoverPath(%q) = %q, quiero %q", appid, got, want)
		}
	}
}

func TestParseVPSInfo(t *testing.T) {
	out := "host=vps-1\nup=604800.25\nload=0.15 0.10 0.05\ncores=4\n" +
		"disk=78000000 19500000\nmem=8000000 6000000\n" +
		"docker=web|running|Up 3 days (healthy)\ndocker=viejo|exited|Exited (0) 2 days ago\nfin=1\n"
	info := ParseVPSInfo(out)
	if info == nil {
		t.Fatal("no interpretó una salida completa")
	}
	got := pyjson.MarshalString(info)
	for _, want := range []string{
		`"hostname": "vps-1"`, `"uptime_s": 604800.25`, `"load": [0.15, 0.1, 0.05]`, `"cores": 4`,
		`"pct": 25.0`, // disco y memoria: 25 % usados
		`"name": "web"`, `"state": "exited"`, `"status": "Up 3 days (healthy)"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("falta %s en %s", want, got)
		}
	}
	// Sin la marca final (conexión cortada) o sin respuesta, no hay datos.
	for _, malo := range []string{"", "ssh: connect to host x port 22: Connection timed out", "host=a\nup=10\n", "<timeout>"} {
		if ParseVPSInfo(malo) != nil {
			t.Errorf("debió rechazar %q", malo)
		}
	}
}

func TestVPSSummarySinConfigurar(t *testing.T) {
	cfg, _ := config.Parse("")
	config.ApplyDefaults(cfg)
	got := pyjson.MarshalString(VPSSummary(cfg, "nada"))
	if got != `{"alias": "nada", "output": "", "error": "VPS 'nada' no configurado"}` {
		t.Fatal(got)
	}
}
