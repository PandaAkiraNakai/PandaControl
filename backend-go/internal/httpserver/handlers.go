package httpserver

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"apppanda/internal/config"
	"apppanda/internal/core"
	"apppanda/internal/metrics"
	"apppanda/internal/py"
	"apppanda/internal/pyjson"
)

var (
	pingTimeRe    = regexp.MustCompile(`time=([\d.]+) ms`)
	priorityRe    = regexp.MustCompile(`^[a-z]+$`)
	calInicioRe   = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}(T\d{2}:\d{2})?\n?$`)
	metricWindows = map[string]int{"1h": 3600, "6h": 6 * 3600, "24h": 24 * 3600}
)

func (q *req) statusSystem() *pyjson.Obj {
	m := q.s.api.Ctx.Metrics
	la := m.LoadAvg()
	mem := m.Memory()
	return pyjson.New(
		"hostname", hostname(),
		"kernel", kernel(),
		"uptime_s", uptimeS(),
		"boot_id", bootID(),
		"cpu", pyjson.New("pct", m.CPUPct(), "cores", m.CPUCount()),
		"load", pyjson.New("1m", la[0], "5m", la[1], "15m", la[2]),
		"ram", mem,
	)
}

func (q *req) statusNet() *pyjson.Obj {
	api := q.s.api
	ifs := api.Ctx.Metrics.NetThroughput()
	pings := []*pyjson.Obj{}
	for _, h := range api.cfg().Sub("network").Strings("ping_hosts", nil) {
		out := api.Run([]string{"ping", "-c", "1", "-W", "2", h}, 5*time.Second)
		ok := strings.Contains(out, "1 received") || strings.Contains(out, "1 packets received")
		var rtt any
		if m := pingTimeRe.FindStringSubmatch(out); m != nil {
			v, good := py.ParseFloat(m[1])
			if !good {
				py.Raise("could not convert string to float: %s", py.Repr(m[1]))
			}
			rtt = v
		}
		pings = append(pings, pyjson.New("host", h, "ok", ok, "rtt_ms", rtt))
	}
	return pyjson.New("interfaces", ifs, "pings", pings)
}

func (q *req) statusSmart() *pyjson.Obj {
	api := q.s.api
	cfg := api.cfg()
	rows := []*pyjson.Obj{}
	for _, dev := range cfg.Sub("smart").Strings("devices", nil) {
		cmd := []string{"smartctl", "-H", dev}
		if cfg.Sub("sudo").Bool("enabled", false) {
			cmd = append([]string{"sudo", "-A"}, cmd...)
		}
		out := api.Run(cmd, 15*time.Second)
		rows = append(rows, pyjson.New("device", dev, "healthy", strings.Contains(out, "PASSED"),
			"raw", py.Trunc(out, 500)))
	}
	return pyjson.New("devices", rows)
}

func (q *req) processes() *pyjson.Obj {
	qs := q.qs()
	by, ok := qs["sort"]
	if !ok || (by != "cpu" && by != "ram") {
		by = "cpu"
	}
	raw, ok := qs["limit"]
	if !ok {
		raw = "10"
	}
	limit, good := py.ParseInt(raw)
	if !good {
		limit = 10
	} else {
		limit = max(1, min(50, limit))
	}
	rows := []*pyjson.Obj{}
	for _, r := range q.s.api.TopProcesses(by, limit) {
		rows = append(rows, pyjson.New("pid", r[0], "user", r[1], "cpu_pct", r[2],
			"ram_pct", r[3], "comm", r[4]))
	}
	return pyjson.New("sort", by, "rows", rows)
}

func unitName(svc string) string {
	if strings.Contains(svc, ".") {
		return svc
	}
	return svc + ".service"
}

func (q *req) services() *pyjson.Obj {
	api := q.s.api
	svcCfg := api.cfg().Sub("services")
	failed := api.ListFailedServices()
	watch := []*pyjson.Obj{}
	for _, svc := range svcCfg.Strings("watch", nil) {
		unit := unitName(svc)
		out := py.Strip(api.Run([]string{"systemctl", "show", "--no-pager", "--value",
			"-p", "LoadState", "-p", "ActiveState", unit}, 5*time.Second))
		var lines []string
		for _, l := range py.Splitlines(out) {
			if s := py.Strip(l); s != "" {
				lines = append(lines, s)
			}
		}
		load, active := "", ""
		if len(lines) >= 1 {
			load = lines[0]
		}
		if len(lines) >= 2 {
			active = lines[1]
		}
		if load == "not-found" || load == "masked" || load == "" {
			continue
		}
		watch = append(watch, pyjson.New("unit", unit, "state", active))
	}
	manageable := []string{}
	for _, svc := range svcCfg.Strings("manageable", nil) {
		out := py.Strip(api.Run([]string{"systemctl", "show", "--no-pager", "--value",
			"-p", "LoadState", unitName(svc)}, 5*time.Second))
		if out != "" && out != "not-found" && out != "masked" {
			manageable = append(manageable, svc)
		}
	}
	return pyjson.New("failed", failed, "watch", watch, "manageable", manageable)
}

func (q *req) logs() *pyjson.Obj {
	qs := q.qs()
	priority, ok := qs["priority"]
	if !ok || !priorityRe.MatchString(priority) {
		priority = "err"
	}
	raw, ok := qs["n"]
	if !ok {
		raw = "30"
	}
	n, good := py.ParseInt(raw)
	if !good {
		n = 30
	} else {
		n = max(1, min(500, n))
	}
	out := q.s.api.Run([]string{"journalctl", "-p", priority, "-n", strconv.Itoa(n),
		"--no-pager", "-o", "short-iso"}, 10*time.Second)
	return pyjson.New("priority", priority, "n", n, "output", out)
}

func (q *req) metrics() *pyjson.Obj {
	rng, ok := q.qs()["range"]
	if !ok {
		rng = "1h"
	}
	secs, ok := metricWindows[rng]
	if !ok {
		secs = 3600
	}
	rows, err := q.s.api.Ctx.History.Fetch(secs)
	if err != nil {
		panic(err)
	}
	out := []*pyjson.Obj{}
	for _, r := range rows {
		out = append(out, pyjson.New("ts", r[0], "cpu_pct", r[1], "ram_pct", r[2],
			"gpu_pct", r[3], "cpu_temp", r[4], "gpu_temp", r[5], "load1", r[6], "disk_pct", r[7]))
	}
	return pyjson.New("range", rng, "range_s", secs, "rows", out)
}

func (q *req) audio() *pyjson.Obj {
	api := q.s.api
	sinks, err := api.AudioSinks()
	def, err2 := api.AudioDefaultSink()
	apps, _ := api.AudioAppInputs()
	var e any = err
	if !py.Truthy(err) {
		e = err2
	}
	return pyjson.New(
		"sinks", sinks,
		"default", def,
		"master", api.AudioMaster(),
		"mic", api.AudioSource(),
		"apps", apps,
		"error", e,
	)
}

func (q *req) screens() *pyjson.Obj {
	api := q.s.api
	outputs, err := api.ScreenOutputs()
	return pyjson.New(
		"outputs", outputs,
		"error", err,
		"compositor", api.ActiveCompositor(),
		// Ids de comandos de ventana que funcionan en este escritorio.
		"commands", api.WMCmds(),
	)
}

func (q *req) vpsList() *pyjson.Obj {
	hosts := q.s.api.cfg().Sub("vps").Sub("hosts")
	list := []*pyjson.Obj{}
	for _, k := range hosts.Keys() {
		v, ok := hosts.Value(k).(*config.Map)
		if !ok {
			py.Raise("'%s' object has no attribute 'get'", cfgTypeName(hosts.Value(k)))
		}
		ssh, has := v.Get("ssh_alias")
		if !has {
			ssh = k
		}
		label, has := v.Get("label")
		if !has {
			label = k
		}
		list = append(list, pyjson.New("alias", k, "ssh_alias", ssh, "label", label))
	}
	return pyjson.New("hosts", list)
}

func cfgTypeName(v any) string {
	switch v.(type) {
	case int64:
		return "int"
	case float64:
		return "float"
	case string:
		return "str"
	case bool:
		return "bool"
	case []any:
		return "list"
	}
	return "object"
}

func (q *req) apps() *pyjson.Obj {
	api := q.s.api
	cfg := api.cfg()
	appsCfg := cfg.Sub("apps")
	list := []*pyjson.Obj{}
	for _, name := range appsCfg.Keys() {
		meta, ok := appsCfg.Value(name).(*config.Map)
		if !ok {
			py.Raise("'%s' object has no attribute 'get'", cfgTypeName(appsCfg.Value(name)))
		}
		label, has := meta.Get("label")
		if !has {
			label = name
		}
		cmd, has := meta.Get("cmd")
		if !has {
			cmd = []any{}
		}
		list = append(list, pyjson.New(
			"name", name, "label", label, "cmd", cmd,
			"icon", api.AppIconPNG(name, cfg) != nil,
		))
	}
	return pyjson.New("apps", list)
}

func (q *req) appIcon(name string) {
	const route = "/api/v1/apps/icon"
	data := q.s.api.AppIconPNG(name, q.s.api.cfg())
	if data == nil {
		q.errResp(404, "sin ícono")
		q.audit(route, 404)
		return
	}
	h := q.w.Header()
	h.Set("Content-Type", "image/png")
	h.Set("Content-Length", strconv.Itoa(len(data)))
	h.Set("Cache-Control", "max-age=86400")
	q.w.WriteHeader(200)
	_, _ = q.w.Write(data)
	q.audit(route, 200)
}

// gameCover sirve la carátula de un juego. La ruta la resuelve SteamCoverPath
// a partir de un appid numérico, así que siempre cae dentro de las carpetas
// de Steam.
func (q *req) gameCover(appid string) {
	const route = "/api/v1/games/cover"
	path := ""
	if q.s.api.SteamCoverPath != nil {
		path = q.s.api.SteamCoverPath(appid)
	}
	ctype := core.GuessType(path)
	st, err := os.Stat(path)
	if path == "" || err != nil || !strings.HasPrefix(ctype, "image/") {
		q.errResp(404, "sin carátula")
		q.audit(route, 404)
		return
	}
	q.streamFile(path, st.Size(), map[string]string{
		"Content-Type":  ctype,
		"Cache-Control": "max-age=86400",
	})
	q.audit(route, 200)
}

func (q *req) updates() *pyjson.Obj {
	cmd := q.s.api.cfg().Sub("updates").Strings("command", []string{"checkupdates"})
	out := q.s.api.Run(cmd, 30*time.Second)
	pkgs := []*pyjson.Obj{}
	for _, line := range py.Splitlines(out) {
		if py.Strip(line) == "" {
			continue
		}
		parts := py.Split(line)
		if len(parts) >= 4 && parts[2] == "->" {
			pkgs = append(pkgs, pyjson.New("name", parts[0], "from", parts[1], "to", parts[3]))
		}
	}
	return pyjson.New("count", len(pkgs), "packages", pkgs, "raw", py.Trunc(out, 4000))
}

// ─── Calendario ──────────────────────────────────────────────────────────────

func (q *req) calendarioList() *pyjson.Obj {
	cal := q.s.api.Ctx.Calendar
	if cal == nil {
		return pyjson.New("enabled", false, "eventos", []any{})
	}
	qs := q.qs()
	from := qs["from"]
	if from == "" {
		from = "0000-01-01"
	}
	to := qs["to"]
	if to == "" {
		to = "9999-12-31"
	}
	eventos, err := cal.List(py.Trunc(from, 10), py.Trunc(to, 10))
	if err != nil {
		panic(err)
	}
	return pyjson.New("enabled", true, "total", len(eventos), "eventos", eventos)
}

// calendarioPayload valida y normaliza el cuerpo de un evento.
func calendarioPayload(data *pyjson.Obj) (metrics.Evento, bool) {
	titulo := stripOr(data.GetOr("titulo", nil), "")
	inicio := stripOr(data.GetOr("inicio", nil), "")
	if titulo == "" || !calInicioRe.MatchString(inicio) {
		return metrics.Evento{}, false
	}
	var rec any
	if raw := data.GetOr("recordatorio_min", nil); raw != nil && raw != "" {
		if n, ok := py.ToInt(raw); ok {
			rec = int64(n)
		}
	}
	var fin any
	if f := stripOr(data.GetOr("fin", nil), ""); f != "" {
		fin = f
	}
	return metrics.Evento{
		Titulo:          py.Trunc(titulo, 200),
		Descripcion:     sliceOr(data.GetOr("descripcion", nil), "", 2000),
		Ubicacion:       sliceOr(data.GetOr("ubicacion", nil), "", 200),
		Inicio:          inicio,
		Fin:             fin,
		TodoElDia:       py.Truthy(data.GetOr("todo_el_dia", nil)),
		Color:           sliceOr(data.GetOr("color", nil), "", 32),
		RecordatorioMin: rec,
	}, true
}
