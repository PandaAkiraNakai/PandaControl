package screens

import (
	"encoding/hex"
	"testing"

	"apppanda/internal/config"
	"apppanda/internal/pyjson"
)

// Entradas de ejemplo y salidas esperadas generadas con las funciones de
// panda_screens.py (con los ejecutores de comandos reemplazados por estas
// mismas entradas). El JSON se compara byte a byte.

const cosmicKDL = `output "HDMI-A-1" enabled=#false {
    description make="LG Electronics" model="LG TV"
    physical 1600 900
    adaptive_sync_support "true"
    modes {
        mode 3840 2160 60000 preferred=#true
        mode 1920 1080 60000
    }
}
output "DP-1" enabled=#true {
    description make="" model=""
    physical 600 340
    position 1920 0
    scale 1.0
    adaptive_sync #automatic
    modes {
        mode 2560 1440 179952 current=#true preferred=#true
        mode 2560 1440 59951
    }
}
output "DP-2" enabled=#true {
    description make="Xiaomi" model="Mi Monitor"
    position -1920 120
    modes {
        mode 1920 1080 60000 current=#true
    }
    adaptive_sync "false"
}
`

const kdeJSON = `{"outputs": [
 {"name": "HDMI-A-1", "connected": true, "enabled": false, "priority": 0, "size": {"width": 3840, "height": 2160}, "pos": {"x": 0, "y": 0}, "scale": 2},
 {"name": "DP-2", "connected": true, "enabled": true, "priority": 2, "size": {"width": 2560, "height": 1440}, "pos": {"x": 1920, "y": 0}, "scale": 1.25},
 {"name": "DP-1", "connected": true, "enabled": true, "priority": 1, "size": {"width": 1920, "height": 1080}, "pos": {"x": 0, "y": 545}, "scale": 1},
 {"name": "DVI-I-1", "connected": false, "enabled": false}
]}
`

const hyprJSON = `[{"name": "DP-2", "make": "Media4 Inc", "model": "27QH1803", "x": 1920, "y": 0, "width": 2560, "height": 1440, "scale": 1.25, "disabled": false, "refreshRate": 179.95200},
 {"name": "DP-1", "make": "", "model": " ", "x": 0, "y": 545, "width": 1920, "height": 1080, "scale": 1.0, "disabled": false},
 {"name": "HDMI-A-1", "make": "LG", "model": "TV", "x": 0, "y": 0, "width": 0, "height": 0, "scale": 0, "disabled": true}]
`

const niriJSON = `{"HDMI-A-1": {"make": "LG", "model": "TV", "logical": null}, "DP-1": {"make": "Xiaomi", "model": "", "logical": {"x": 0}}, "eDP-1": {"make": null, "model": null, "logical": {"x": 1}}}
`

func mustDecode(t *testing.T, s string) any {
	t.Helper()
	v, err := decodeJSON(s)
	if err != "" {
		t.Fatalf("JSON inválido: %s", err)
	}
	return v
}

func checkJSON(t *testing.T, nombre string, got any, want string) {
	t.Helper()
	if g := pyjson.MarshalString(got); g != want {
		t.Errorf("%s:\n got %s\nwant %s", nombre, g, want)
	}
}

func TestParseCosmicKDL(t *testing.T) {
	checkJSON(t, "cosmic", parseCosmicKDL(cosmicKDL), `[{"name": "DP-1", "label": "DP-1", "on": true, "x": 1920, "y": 0, "adaptive_sync": "automatic", "width": 2560, "height": 1440, "refresh_mhz": 179952}, {"name": "DP-2", "label": "Xiaomi Mi Monitor", "on": true, "x": -1920, "y": 120, "width": 1920, "height": 1080, "refresh_mhz": 60000, "adaptive_sync": "false"}, {"name": "HDMI-A-1", "label": "LG Electronics LG TV", "on": false}]`)
}

func TestParseKDEOutputs(t *testing.T) {
	checkJSON(t, "kde", parseKDEOutputs(mustDecode(t, kdeJSON)), `[{"name": "DP-1", "label": "DP-1", "on": true, "x": 0, "y": 545, "width": 1920, "height": 1080}, {"name": "DP-2", "label": "DP-2", "on": true, "x": 1920, "y": 0, "width": 2048, "height": 1152}, {"name": "HDMI-A-1", "label": "HDMI-A-1", "on": false}]`)
}

func TestParseHyprOutputs(t *testing.T) {
	checkJSON(t, "hyprland", parseHyprOutputs(mustDecode(t, hyprJSON)), `[{"name": "DP-1", "label": "DP-1", "on": true, "x": 0, "y": 545, "width": 1920, "height": 1080}, {"name": "DP-2", "label": "Media4 Inc 27QH1803", "on": true, "x": 1920, "y": 0, "width": 2048, "height": 1152}, {"name": "HDMI-A-1", "label": "LG TV", "on": false}]`)
}

func TestParseNiriOutputs(t *testing.T) {
	checkJSON(t, "niri", parseNiriOutputs(mustDecode(t, niriJSON)), `[{"name": "DP-1", "label": "Xiaomi", "on": true}, {"name": "HDMI-A-1", "label": "LG TV", "on": false}, {"name": "eDP-1", "label": "eDP-1", "on": true}]`)
}

func TestHyprGeometryYRegla(t *testing.T) {
	geo, ok := hyprGeometryFrom(mustDecode(t, hyprJSON), "DP-2")
	if !ok {
		t.Fatal("sin geometría para DP-2")
	}
	if geo.mode != "2560x1440@179.95200" || geo.position != "1920x0" {
		t.Errorf("geo = %+v", geo)
	}
	want := `hl.monitor({ output = "DP-2", mode = "2560x1440@179.95200", position = "1920x0", scale = "1.25", disabled = false })`
	if got := hyprMonitorLua("DP-2", geo); got != want {
		t.Errorf("lua:\n got %s\nwant %s", got, want)
	}
	if _, ok := hyprGeometryFrom(mustDecode(t, hyprJSON), "HDMI-A-1"); ok {
		t.Error("un output apagado no debería tener geometría")
	}
}

func TestLuaStr(t *testing.T) {
	if got := luaStr(`a"b\c`); got != `"a\"b\\c"` {
		t.Errorf("luaStr = %s", got)
	}
}

func TestMACYPaqueteMagico(t *testing.T) {
	for _, mac := range []string{"aa:bb:cc:dd:ee:ff", "AA-BB-CC-DD-EE-FF", "aabb.ccdd.eeff", "aabbccddeeff"} {
		if !macRe.MatchString(mac) {
			t.Errorf("%s debería ser válida", mac)
		}
	}
	for _, mac := range []string{"aa:bb:cc:dd:ee", "gg:bb:cc:dd:ee:ff", "aa::bb:cc:dd:ee:ff", ""} {
		if macRe.MatchString(mac) {
			t.Errorf("%s no debería ser válida", mac)
		}
	}
	p := magicPacket("01:23:45:67:89:ab")
	if len(p) != 102 || hex.EncodeToString(p[:12]) != "ffffffffffff0123456789ab" || hex.EncodeToString(p[96:]) != "0123456789ab" {
		t.Errorf("paquete = %x", p)
	}
}

func TestValidacionesSinEfectos(t *testing.T) {
	cfg := config.NewMap()
	casos := map[string]string{
		MprisAction("rebobinar", "spotify"): "acción desconocida: rebobinar",
		MprisAction("seek:15", "spotify"):   "seek inválido: seek:15",
		SteamLaunch("12a", cfg):             "appid inválido",
		SteamLaunch("", cfg):                "appid inválido",
		SceneApply(cfg, "cine"):             "escena 'cine' no configurada",
		WolSend("tele", cfg, ""):            "MAC inválida o alias no mapeado: tele",
	}
	for got, want := range casos {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	if floorDiv(-3, 2) != -2 || floorDiv(3, 2) != 1 {
		t.Error("floorDiv no replica //")
	}
}
