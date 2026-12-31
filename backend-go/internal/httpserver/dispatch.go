package httpserver

import (
	"bytes"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"apppanda/internal/py"
	"apppanda/internal/pyjson"
)

// ─── Helpers con semántica de Python sobre el cuerpo JSON ────────────────────

// stripOr es `(v or def).strip()`.
func stripOr(v any, def string) string {
	if !py.Truthy(v) {
		return py.Strip(def)
	}
	s, ok := v.(string)
	if !ok {
		py.Raise("'%s' object has no attribute 'strip'", py.TypeName(v))
	}
	return py.Strip(s)
}

// sliceOr es `(v or def)[:n]`.
func sliceOr(v any, def string, n int) string {
	if !py.Truthy(v) {
		return py.Trunc(def, n)
	}
	s, ok := v.(string)
	if !ok {
		py.Raise("'%s' object is not subscriptable", py.TypeName(v))
	}
	return py.Trunc(s, n)
}

// strSlice es `v[:n]` para un valor que debería ser str.
func strSlice(v any, n int) string {
	s, ok := v.(string)
	if !ok {
		py.Raise("'%s' object is not subscriptable", py.TypeName(v))
	}
	return py.Trunc(s, n)
}

// asStr exige un str (para funciones que harían .encode() o similar).
func asStr(v any, attr string) string {
	s, ok := v.(string)
	if !ok {
		py.Raise("'%s' object has no attribute '%s'", py.TypeName(v), attr)
	}
	return s
}

func hasPrefixAny(s string, prefixes ...string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// rsplit1 es s.rsplit("/", 1).
func rsplit1(s string) []string {
	i := strings.LastIndexByte(s, '/')
	if i < 0 {
		return []string{s}
	}
	return []string{s[:i], s[i+1:]}
}

// ─── GET ─────────────────────────────────────────────────────────────────────

func (q *req) dispatchGet() {
	path := q.path
	api := q.s.api

	if path == "/api/v1/health" {
		q.sendJSON(200, pyjson.New("ok", true, "version", Version))
		return
	}
	if path == "/api/v1/version" {
		q.sendJSON(200, pyjson.New("version", Version, "hostname", hostname(),
			"kernel", kernel(), "boot_id", bootID()))
		return
	}
	// /sudo/{rid}/wait se autentica con el token interno (askpass local).
	if strings.HasPrefix(path, "/api/v1/sudo/") && strings.HasSuffix(path, "/wait") {
		q.handleSudoWait(path)
		return
	}
	if !q.authed() {
		q.errResp(401, "unauthorized")
		q.audit(path, 401)
		return
	}
	if q.bloqueadaPorModo() || q.enlaceGet() {
		return
	}

	var body any
	cfg := api.cfg()
	switch {
	case path == "/api/v1/resumen":
		body = q.resumen()
	case path == "/api/v1/status/system":
		body = q.statusSystem()
	case path == "/api/v1/status/disk":
		body = pyjson.New("mounts", api.Ctx.Metrics.Disk())
	case path == "/api/v1/status/net":
		body = q.statusNet()
	case path == "/api/v1/status/temps":
		body = pyjson.New("temps", api.Ctx.Metrics.Temps())
	case path == "/api/v1/status/gpu":
		body = pyjson.New("gpus", api.Ctx.Metrics.GPUs())
	case path == "/api/v1/status/smart":
		body = q.statusSmart()
	case path == "/api/v1/processes":
		body = q.processes()
	case path == "/api/v1/services":
		body = q.services()
	case path == "/api/v1/logs":
		body = q.logs()
	case path == "/api/v1/metrics":
		body = q.metrics()
	case path == "/api/v1/audio/sinks":
		body = q.audio()
	case path == "/api/v1/audio/apps":
		apps, err := api.AudioAppInputs()
		body = pyjson.New("apps", apps, "error", err)
	case path == "/api/v1/clipboard":
		body = api.ClipboardGet()
	case path == "/api/v1/scenes":
		body = pyjson.New("scenes", api.ScenesList(cfg))
	case path == "/api/v1/consola":
		if api.ConsolaEstado == nil {
			q.errResp(404, "not found")
			q.audit(path, 404)
			return
		}
		body = api.ConsolaEstado()
	case path == "/api/v1/games/running":
		body = pyjson.New("running", api.SteamRunning(cfg))
	case strings.HasPrefix(path, "/api/v1/games/") && strings.HasSuffix(path, "/cover"):
		q.gameCover(py.Mid(path, "/api/v1/games/", "/cover"))
		return
	case path == "/api/v1/inhibit":
		body = pyjson.New("active", api.PowerInhibitState())
	case path == "/api/v1/caffeine":
		body = api.CaffeineState()
	case strings.HasPrefix(path, "/api/v1/apps/") && strings.HasSuffix(path, "/icon"):
		q.appIcon(py.Mid(path, "/api/v1/apps/", "/icon"))
		return
	case path == "/api/v1/session":
		body = api.SessionState()
	case path == "/api/v1/net/wol":
		body = api.WolInfo()
	case path == "/api/v1/stream":
		if api.StreamEstado == nil {
			q.errResp(404, "not found")
			q.audit(path, 404)
			return
		}
		body = api.StreamEstado(cfg)
	case path == "/api/v1/screens":
		body = q.screens()
	case path == "/api/v1/media/players":
		body = pyjson.New("players", api.MprisPlayers(cfg))
	case strings.HasPrefix(path, "/api/v1/media/") && strings.HasSuffix(path, "/status"):
		body = api.MprisStatus(py.Mid(path, "/api/v1/media/", "/status"))
	case path == "/api/v1/net/neighbors":
		body = pyjson.New("gateway", api.DefaultGateway(), "neighbors", api.LanNeighbors())
	case path == "/api/v1/vps":
		body = q.vpsList()
	case strings.HasPrefix(path, "/api/v1/vps/") && strings.HasSuffix(path, "/summary"):
		alias := py.Mid(path, "/api/v1/vps/", "/summary")
		if api.VPSSummary != nil {
			body = api.VPSSummary(cfg, alias)
		} else {
			out, err := api.VPSStatus(cfg, alias)
			body = pyjson.New("alias", alias, "output", out, "error", err)
		}
	case path == "/api/v1/games":
		body = pyjson.New("use_gamescope", cfg.Sub("steam").Value("use_gamescope"), "games", api.SteamGames(cfg))
		if _, ok := cfg.Sub("steam").Get("use_gamescope"); !ok {
			body.(*pyjson.Obj).Set("use_gamescope", true)
		}
	case path == "/api/v1/apps":
		body = q.apps()
	case path == "/api/v1/updates":
		body = q.updates()
	case path == "/api/v1/themes":
		body = q.themes()
	case path == "/api/v1/themes/image":
		q.themesImage()
		return
	case path == "/api/v1/memorias":
		body = api.MemoriasList(cfg, q.allFlag())
	case path == "/api/v1/pedidos":
		body = api.PedidosList(cfg, q.allFlag())
	case path == "/api/v1/calendario":
		body = q.calendarioList()
	case path == "/api/v1/docker":
		body = api.DockerList(cfg)
	case strings.HasPrefix(path, "/api/v1/docker/") && strings.HasSuffix(path, "/logs"):
		name := py.Mid(path, "/api/v1/docker/", "/logs")
		raw, ok := q.qs()["n"]
		if !ok {
			raw = "200"
		}
		n, ok := py.ParseInt(raw)
		if !ok {
			py.Raise("invalid literal for int() with base 10: %s", py.Repr(raw))
		}
		body = api.DockerLogs(cfg, name, n)
	case path == "/api/v1/files":
		body = q.filesList()
	case path == "/api/v1/files/download":
		q.filesDownload()
		return
	case path == "/api/v1/events":
		q.streamEvents()
		return
	default:
		q.errResp(404, "not found")
		q.audit(path, 404)
		return
	}
	q.sendJSON(200, body)
	q.audit(path, 200)
}

func (q *req) allFlag() bool {
	v := q.qs()["all"]
	return v == "1" || v == "true"
}

// ─── POST ────────────────────────────────────────────────────────────────────

var confirmRequiredPrefixes = []string{
	"/api/v1/power/",
	"/api/v1/services/",
	"/api/v1/processes/",
	"/api/v1/updates/apply",
	"/api/v1/files/delete",
	"/api/v1/games/close",
	"/api/v1/consola/",
	"/api/v1/docker/",
	"/api/v1/stream/",
}

func (q *req) dispatchPost() {
	path := q.path
	api := q.s.api

	// El askpass local se autentica con el token interno de [sudo_app]; no
	// depende de la auth general (que ya no acepta la IP propia sin Bearer).
	internoSudo := path == "/api/v1/sudo/request" && q.authedSudoInternal()
	if !internoSudo && !q.authed() {
		q.errResp(401, "unauthorized")
		q.audit(path, 401)
		return
	}
	if q.bloqueadaPorModo() {
		return
	}
	if hasPrefixAny(path, confirmRequiredPrefixes...) && !q.confirmed() {
		q.errResp(428, "X-Confirm: true header required for this action")
		q.audit(path, 428)
		return
	}
	// El stream de mouse lee el cuerpo chunked en vivo.
	if path == "/api/v1/input/mouse/stream" {
		q.inputMouseStream()
		return
	}
	if path != "/api/v1/files/upload" && path != "/api/v1/enlace/subir" {
		declared := int64(0)
		if v, ok := py.ParseInt(q.r.Header.Get("Content-Length")); ok {
			declared = int64(v)
		}
		if declared > MaxJSONBodyBytes {
			// Se descarta (sin guardarlo) un tramo acotado del cuerpo para que
			// el cliente alcance a leer el 413 en vez de recibir un RST.
			rc := http.NewResponseController(q.w)
			_ = rc.SetReadDeadline(time.Now().Add(10 * time.Second))
			_, _ = io.CopyN(io.Discard, q.r.Body, 8<<20)
			_ = rc.SetReadDeadline(time.Time{})
			q.w.Header().Set("Connection", "close")
			q.errResp(413, "body too large (max "+strconv.Itoa(MaxJSONBodyBytes)+" bytes)")
			q.audit(path, 413)
			return
		}
	}

	if q.enlacePost() {
		return
	}

	cfg := api.cfg()
	var body *pyjson.Obj
	status := 200
	bad := func(code int, msg string) {
		q.errResp(code, msg)
		q.audit(path, code)
	}

	switch {
	case path == "/api/v1/stream/preparar":
		if api.StreamPreparar == nil {
			bad(404, "not found")
			return
		}
		body = api.StreamPreparar(cfg)
	case strings.HasPrefix(path, "/api/v1/power/"):
		action := path[len("/api/v1/power/"):]
		body = pyjson.New("action", action, "result", api.ExecutePower(action))
	case strings.HasPrefix(path, "/api/v1/processes/") && strings.HasSuffix(path, "/kill"):
		pid := py.Mid(path, "/api/v1/processes/", "/kill")
		body = pyjson.New("pid", pid, "result", api.ExecuteKill(pid))
	case strings.HasPrefix(path, "/api/v1/services/"):
		parts := rsplit1(path[len("/api/v1/services/"):])
		if len(parts) != 2 {
			bad(400, "expected /services/<unit>/<action>")
			return
		}
		body = pyjson.New("unit", parts[0], "action", parts[1],
			"result", api.ExecuteSvc(parts[0], parts[1], cfg))
	case strings.HasPrefix(path, "/api/v1/docker/"):
		parts := rsplit1(path[len("/api/v1/docker/"):])
		if len(parts) != 2 {
			bad(400, "expected /docker/<name>/<action>")
			return
		}
		body = pyjson.New("name", parts[0], "action", parts[1],
			"result", api.DockerAction(cfg, parts[0], parts[1]))
	case path == "/api/v1/calendario/create":
		cal := api.Ctx.Calendar
		if cal == nil {
			bad(404, "calendario deshabilitado")
			return
		}
		ev, ok := calendarioPayload(q.body())
		if !ok {
			bad(400, "faltan campos: titulo, inicio")
			return
		}
		created, err := cal.Create(ev)
		if err != nil {
			panic(err)
		}
		body = pyjson.New("result", "ok", "evento", created)
	case strings.HasPrefix(path, "/api/v1/calendario/") && strings.HasSuffix(path, "/update"):
		cal := api.Ctx.Calendar
		rest := py.Mid(path, "/api/v1/calendario/", "/update")
		if cal == nil || !py.IsDigit(rest) {
			bad(400, "id inválido")
			return
		}
		ev, ok := calendarioPayload(q.body())
		if !ok {
			bad(400, "faltan campos: titulo, inicio")
			return
		}
		id, _ := py.ParseInt(rest)
		updated, err := cal.Update(int64(id), ev)
		if err != nil {
			panic(err)
		}
		if updated == nil {
			bad(404, "evento no encontrado")
			return
		}
		body = pyjson.New("result", "ok", "evento", updated)
	case strings.HasPrefix(path, "/api/v1/calendario/") && strings.HasSuffix(path, "/delete"):
		cal := api.Ctx.Calendar
		rest := py.Mid(path, "/api/v1/calendario/", "/delete")
		if cal == nil || !py.IsDigit(rest) {
			bad(400, "id inválido")
			return
		}
		id, _ := py.ParseInt(rest)
		ok, err := cal.Delete(int64(id))
		if err != nil {
			panic(err)
		}
		res := "no encontrado"
		if ok {
			res = "ok"
		}
		body = pyjson.New("result", res)
	case path == "/api/v1/audio/sink":
		data := q.body()
		sink := stripOr(data.GetOr("sink", nil), "")
		if sink == "" {
			bad(400, "body needs {sink: ...}")
			return
		}
		body = pyjson.New("sink", sink, "result", api.AudioSetSink(sink))
	case path == "/api/v1/audio/volume":
		data := q.body()
		pct := data.GetOr("pct", nil)
		if pct == nil {
			bad(400, "body needs {pct: 0..150}")
			return
		}
		body = pyjson.New("pct", pct, "result", api.AudioSetVolume(pct))
	case path == "/api/v1/audio/mute":
		state := stripOr(q.body().GetOr("state", nil), "toggle")
		body = pyjson.New("state", state, "result", api.AudioSetMute(state))
	case strings.HasPrefix(path, "/api/v1/audio/app/") && strings.HasSuffix(path, "/volume"):
		sid := py.Mid(path, "/api/v1/audio/app/", "/volume")
		data := q.body()
		body = pyjson.New("id", sid, "result", api.AudioSetAppVolume(sid, data.GetOr("pct", nil)))
	case strings.HasPrefix(path, "/api/v1/audio/app/") && strings.HasSuffix(path, "/mute"):
		sid := py.Mid(path, "/api/v1/audio/app/", "/mute")
		state := stripOr(q.body().GetOr("state", nil), "toggle")
		body = pyjson.New("id", sid, "result", api.AudioSetAppMute(sid, state))
	case path == "/api/v1/audio/mic/mute":
		state := stripOr(q.body().GetOr("state", nil), "toggle")
		body = pyjson.New("state", state, "result", api.AudioSetMicMute(state))
	case path == "/api/v1/audio/mic/volume":
		data := q.body()
		body = pyjson.New("result", api.AudioSetMicVolume(data.GetOr("pct", nil)))
	case strings.HasPrefix(path, "/api/v1/scenes/") && strings.HasSuffix(path, "/apply"):
		name := py.Mid(path, "/api/v1/scenes/", "/apply")
		body = pyjson.New("scene", name, "result", api.SceneApply(cfg, name))
	case strings.HasPrefix(path, "/api/v1/consola/"):
		if api.ConsolaActivar == nil {
			bad(404, "not found")
			return
		}
		output := path[len("/api/v1/consola/"):]
		body = pyjson.New("output", output, "result", api.ConsolaActivar(cfg, output))
	case path == "/api/v1/games/close":
		body = pyjson.New("result", api.SteamClose(cfg))
	case strings.HasPrefix(path, "/api/v1/inhibit/"):
		action := path[len("/api/v1/inhibit/"):]
		if action != "on" && action != "off" {
			bad(400, "action must be on|off")
			return
		}
		result := api.PowerInhibit(action == "on")
		body = pyjson.New("action", action, "result", result, "active", api.PowerInhibitState())
	case strings.HasPrefix(path, "/api/v1/caffeine/"):
		action := path[len("/api/v1/caffeine/"):]
		if action != "on" && action != "off" {
			bad(400, "action must be on|off")
			return
		}
		raw := q.body().GetOr("minutes", nil)
		var minutes *int
		switch m := raw.(type) {
		case nil:
		case int64:
			if m != 0 { // `minutes or None`
				n := int(m)
				minutes = &n
			}
		default:
			bad(400, "minutes debe ser entero")
			return
		}
		result := api.CaffeineSet(action == "on", minutes)
		body = pyjson.New("action", action, "result", result)
		body.Update(api.CaffeineState())
	case path == "/api/v1/terminal/run":
		data := q.body()
		cmd := data.GetOr("cmd", "")
		body = api.TerminalRun(cfg, stripOr(cmd, ""))
	case path == "/api/v1/clipboard":
		data := q.body()
		text := data.GetOr("text", nil)
		if text == nil {
			bad(400, "body needs {text: ...}")
			return
		}
		s := asStr(text, "encode")
		body = pyjson.New("chars", py.Len(s), "result", api.ClipboardSet(s))
	case strings.HasPrefix(path, "/api/v1/wm/cmd/") || strings.HasPrefix(path, "/api/v1/niri/cmd/"):
		_, cmd, _ := strings.Cut(path, "/cmd/")
		output := q.qs()["output"]
		var outVal any
		if output != "" {
			outVal = output
		}
		body = pyjson.New("cmd", cmd, "output", outVal, "result", api.WMCmd(cmd, output))
	case strings.HasPrefix(path, "/api/v1/screens/dpms/"):
		action := path[len("/api/v1/screens/dpms/"):]
		if action != "on" && action != "off" {
			bad(400, "action must be on|off")
			return
		}
		body = pyjson.New("action", action, "result", api.ScreenDPMS(action == "on"))
	case strings.HasPrefix(path, "/api/v1/screens/"):
		parts := rsplit1(path[len("/api/v1/screens/"):])
		if len(parts) != 2 || (parts[1] != "on" && parts[1] != "off") {
			bad(400, "expected /screens/<output>/<on|off>")
			return
		}
		body = pyjson.New("output", parts[0], "action", parts[1],
			"result", api.ScreenSetOutput(parts[0], parts[1] == "on"))
	case strings.HasPrefix(path, "/api/v1/media/"):
		parts := rsplit1(path[len("/api/v1/media/"):])
		if len(parts) != 2 {
			bad(400, "expected /media/<player>/<action>")
			return
		}
		var result string
		if parts[1] == "fullscreen" {
			result = api.PlayerVideoFullscreen(parts[0])
		} else {
			result = api.MprisAction(parts[1], parts[0])
		}
		body = pyjson.New("player", parts[0], "action", parts[1], "result", result)
	case path == "/api/v1/input/mouse/move":
		data := q.body()
		dxf, ok1 := py.ToFloat(data.GetOr("dx", int64(0)))
		dyf, ok2 := py.ToFloat(data.GetOr("dy", int64(0)))
		if !ok1 || !ok2 {
			bad(400, "body needs {dx, dy}")
			return
		}
		dx, dy := int(dxf), int(dyf)
		body = pyjson.New("dx", dx, "dy", dy, "result", api.InputMouseMove(dx, dy))
	case path == "/api/v1/input/mouse/click":
		button := stripOr(q.body().GetOr("button", nil), "left")
		body = pyjson.New("button", button, "result", api.InputMouseClick(button))
	case path == "/api/v1/input/mouse/scroll":
		direction := stripOr(q.body().GetOr("direction", nil), "")
		if direction == "" {
			bad(400, "body needs {direction}")
			return
		}
		body = pyjson.New("direction", direction, "result", api.InputMouseScroll(direction))
	case path == "/api/v1/input/cursor/highlight":
		body = pyjson.New("result", api.InputCursorHighlight())
	case path == "/api/v1/input/key":
		key := stripOr(q.body().GetOr("key", nil), "")
		if key == "" {
			bad(400, "body needs {key}")
			return
		}
		body = pyjson.New("key", key, "result", api.InputKeyPress(key))
	case path == "/api/v1/input/type":
		raw := q.body().GetOr("text", nil)
		if !py.Truthy(raw) {
			bad(400, "body needs {text}")
			return
		}
		body = pyjson.New("result", api.InputTypeText(asStr(raw, "encode")))
	case strings.HasPrefix(path, "/api/v1/apps/") && strings.HasSuffix(path, "/launch"):
		name := py.Mid(path, "/api/v1/apps/", "/launch")
		body = pyjson.New("app", name, "result", api.ExecuteApp(name, cfg))
	case strings.HasPrefix(path, "/api/v1/games/") && strings.HasSuffix(path, "/launch"):
		appid := py.Mid(path, "/api/v1/games/", "/launch")
		body = pyjson.New("appid", appid, "result", api.SteamLaunch(appid, cfg))
	case path == "/api/v1/net/wake":
		data := q.body()
		mac := stripOr(data.GetOr("mac", nil), "")
		if mac == "" {
			bad(400, "body needs {mac}")
			return
		}
		broadcast := stripOr(data.GetOr("broadcast", nil), "")
		body = pyjson.New("mac", mac, "result", api.WolSend(mac, cfg, broadcast))
	case strings.HasPrefix(path, "/api/v1/net/wake/"):
		alias := path[len("/api/v1/net/wake/"):]
		body = pyjson.New("alias", alias, "result", api.WolSend(alias, cfg, ""))
	case path == "/api/v1/updates/apply":
		body = pyjson.New("result", api.ExecuteApplyUpdates())
	case path == "/api/v1/files/upload":
		body = q.filesUpload()
	case path == "/api/v1/files/mkdir":
		body = q.filesMkdir()
	case path == "/api/v1/files/rename":
		body = q.filesRename()
	case path == "/api/v1/files/delete":
		body = q.filesDelete()
	case path == "/api/v1/files/open":
		body = q.filesOpen()
	case path == "/api/v1/sudo/request":
		if !q.authedSudoInternal() {
			bad(401, "internal token required")
			return
		}
		data := q.body()
		prompt := data.GetOr("prompt", "")
		command := data.GetOr("command", "")
		ps, cs := strSlice(prompt, 1<<30), strSlice(command, 1<<30)
		rid := api.Ctx.Sudo.NewRequest(ps, cs)
		if api.Ctx.Broker.SubscriberCount() == 0 {
			// Nadie escucha el SSE (celular con la conexión caída, p. ej. por
			// Doze): sin este log no queda rastro de que el evento salió.
			logf("[http] WARNING: sudo_request %s publicado sin suscriptores SSE — depende del replay si el celular reconecta a tiempo", rid)
		}
		api.Ctx.Broker.Publish("sudo_request", pyjson.New(
			"rid", rid,
			"prompt", py.Trunc(ps, 200),
			"command", py.Trunc(cs, 300),
			"hostname", hostname(),
			"timeout_s", cfg.Sub("sudo_app").Value("approval_timeout_s"),
		))
		api.Ctx.Audit.Log("sudo_request", "rid", rid, "prompt", py.Trunc(ps, 200),
			"command", py.Trunc(cs, 300))
		body = pyjson.New("rid", rid, "status", "pending")
	case strings.HasPrefix(path, "/api/v1/sudo/") && strings.HasSuffix(path, "/decision"):
		rid := py.Mid(path, "/api/v1/sudo/", "/decision")
		approved := py.Truthy(q.body().GetOr("approved", nil))
		ok := api.Ctx.Sudo.Decide(rid, approved)
		api.Ctx.Audit.Log("sudo_decision", "rid", rid, "approved", approved, "applied", ok)
		if !ok {
			bad(404, "request not found or already decided")
			return
		}
		body = pyjson.New("rid", rid, "approved", approved)
	default:
		bad(404, "not found")
		return
	}

	// El 422 solo aplica si el endpoint devolvió un campo `result`.
	if body != nil {
		if r, has := body.Get("result"); has {
			var rs string
			if py.Truthy(r) {
				rs = strings.ToLower(asStr(r, "lower"))
			}
			if rs != "ok" && rs != "started" {
				status = 422
			}
		}
	}
	q.sendJSON(status, body)
	q.audit(path, status)
}

// ─── Stream de mouse (POST con cuerpo chunked, baja latencia) ────────────────

func (q *req) inputMouseStream() {
	apply := q.s.api.InputMouseMove
	rc := http.NewResponseController(q.w)
	// TCP_NODELAY ya viene activo en las conexiones TCP de Go.
	q.audit("/api/v1/input/mouse/stream", 200)
	n := 0
	var buf []byte
	chunk := make([]byte, 4096)
	for {
		_ = rc.SetReadDeadline(time.Now().Add(mouseStreamIdle))
		k, err := q.r.Body.Read(chunk)
		if k > 0 {
			buf = append(buf, chunk[:k]...)
			for {
				i := bytes.IndexByte(buf, '\n')
				if i < 0 {
					break
				}
				line := buf[:i]
				buf = buf[i+1:]
				if applyMoveLine(line, apply) {
					n++
				}
			}
		}
		if err != nil {
			break
		}
	}
	_ = rc.SetReadDeadline(time.Time{})
	if q.s.api.Ctx != nil && q.s.api.Ctx.Audit != nil {
		q.s.api.Ctx.Audit.Log("input_mouse_stream", "moves", n)
	}
	func() {
		defer func() { _ = recover() }()
		q.sendJSON(200, pyjson.New("result", "ok", "moves", n))
	}()
}

// applyMoveLine aplica una línea "dx,dy"; true si hubo movimiento.
func applyMoveLine(line []byte, apply func(int, int) string) bool {
	s := py.Strip(string(line))
	if s == "" {
		return false
	}
	sx, sy, ok := strings.Cut(s, ",")
	if !ok {
		return false
	}
	dx, ok1 := py.ParseInt(sx)
	dy, ok2 := py.ParseInt(sy)
	if !ok1 || !ok2 {
		return false
	}
	if dx != 0 || dy != 0 {
		apply(dx, dy)
		return true
	}
	return false
}

// ─── Long-poll de sudo ───────────────────────────────────────────────────────

func (q *req) handleSudoWait(path string) {
	if !q.authedSudoInternal() {
		q.errResp(401, "internal token required")
		q.audit(path, 401)
		return
	}
	rid := py.Mid(path, "/api/v1/sudo/", "/wait")
	configured := q.s.api.cfg().Sub("sudo_app").Float("approval_timeout_s", 60)
	hardCap := 120.0
	if configured+10 > hardCap {
		hardCap = configured + 10
	}
	raw, ok := q.qs()["timeout"]
	if !ok {
		raw = "60"
	}
	timeout, ok := py.ParseFloat(raw)
	if !ok {
		timeout = 60.0
	} else {
		if timeout > hardCap || timeout != timeout {
			timeout = hardCap
		}
		if timeout < 1.0 {
			timeout = 1.0
		}
	}
	entry, found := q.s.api.Ctx.Sudo.WaitForDecision(rid, time.Duration(timeout*float64(time.Second)))
	if !found {
		q.errResp(404, "request not found")
		q.audit(path, 404)
		return
	}
	q.sendJSON(200, pyjson.New("rid", rid, "status", entry.Status, "decided_at", entry.DecidedAt))
	q.audit(path, 200)
}

// ─── SSE ─────────────────────────────────────────────────────────────────────

// maxSuscriptores es el tope de conexiones SSE simultáneas.
const maxSuscriptores = 16

func (q *req) streamEvents() {
	h := q.w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Connection", "keep-alive")
	h.Set("Transfer-Encoding", "chunked")
	h.Set("X-Accel-Buffering", "no")
	q.w.WriteHeader(200)
	q.w.Flush()
	q.audit("/api/v1/events", 200)

	broker := q.s.broker
	// Tope de suscriptores: el SSE lo abre el celu (uno por perfil) y poco más.
	if broker.SubscriberCount() >= maxSuscriptores {
		_, _ = q.w.Write([]byte("event: error\ndata: {\"error\": \"demasiadas conexiones\"}\n\n"))
		return
	}
	sub := broker.Subscribe()
	defer broker.Unsubscribe(sub)

	write := func(event string, data *pyjson.Obj) bool {
		_, err := q.w.Write(sseFrame(event, data))
		if err != nil {
			return false
		}
		q.w.Flush()
		return true
	}

	if !write("hello", pyjson.New("type", "hello", "ts", time.Now().Unix(),
		"version", Version, "boot_id", bootID())) {
		return
	}
	// Replay de los sudo_request pendientes: si el cliente reconecta después
	// del publish, sin esto la notificación nunca aparece.
	func() {
		defer func() { _ = recover() }()
		api := q.s.api
		if api == nil || api.Ctx == nil || api.Ctx.Sudo == nil {
			return
		}
		timeoutS := api.cfg().Sub("sudo_app").GetOr("approval_timeout_s", int64(60))
		for _, e := range api.Ctx.Sudo.PendingList() {
			write("sudo_request", pyjson.New(
				"type", "sudo_request",
				"rid", e.RID,
				"prompt", e.Prompt,
				"command", e.Command,
				"hostname", hostname(),
				"timeout_s", timeoutS,
			))
		}
	}()

	// Replay del Enlace: avisos sin ack, archivos sin bajar y el estado de la
	// música, para que nada se pierda si el celu estuvo desconectado.
	if e := q.enl(); e != nil {
		for _, ev := range append(e.Replay(), e.MediaReplay()...) {
			if !write(ev.Tipo, ev.Data) {
				return
			}
		}
	}

	ctx := q.r.Context()
	lastBeat := time.Now()
	wait := time.NewTimer(5 * time.Second)
	defer wait.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case msg := <-sub:
			ev := "message"
			if t, ok := msg.Get("type"); ok {
				if s, ok := t.(string); ok {
					ev = s
				}
			}
			if !write(ev, msg) {
				return
			}
		case <-wait.C:
		}
		if !wait.Stop() {
			select {
			case <-wait.C:
			default:
			}
		}
		wait.Reset(5 * time.Second)
		if time.Since(lastBeat) >= SSEHeartbeat {
			if _, err := q.w.Write([]byte(": heartbeat\n\n")); err != nil {
				return
			}
			q.w.Flush()
			lastBeat = time.Now()
		}
	}
}

// sseFrame arma "event: X\ndata: {...}\n\n" (una línea data: por cada línea
// que str.splitlines() vea en el JSON).
func sseFrame(event string, data *pyjson.Obj) []byte {
	payload := pyjson.MarshalString(data)
	var b bytes.Buffer
	b.WriteString("event: " + event + "\n")
	lines := py.Splitlines(payload)
	if len(lines) == 0 {
		lines = []string{""}
	}
	for _, l := range lines {
		b.WriteString("data: " + l + "\n")
	}
	b.WriteString("\n")
	return b.Bytes()
}
