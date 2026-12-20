package system

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"apppanda/internal/config"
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
