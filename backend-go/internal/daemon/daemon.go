// Package daemon es el port de apppanda-backend.py: arma el contexto, levanta
// el servidor HTTP/SSE y corre el monitor (snapshot a SQLite + eventos SSE) y
// el tick rápido de métricas en vivo.
package daemon

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"apppanda/internal/config"
	"apppanda/internal/core"
	"apppanda/internal/enlace"
	"apppanda/internal/httpserver"
	"apppanda/internal/input"
	"apppanda/internal/media"
	"apppanda/internal/metrics"
	"apppanda/internal/power"
	"apppanda/internal/py"
	"apppanda/internal/pyjson"
	"apppanda/internal/screens"
	"apppanda/internal/stream"
	"apppanda/internal/sudobroker"
	"apppanda/internal/system"
)

var alertTitles = map[string][2]string{
	"cpu_pct":        {"⚠️ CPU alta", "%s %%"},
	"ram_pct":        {"⚠️ RAM alta", "%s %%"},
	"disk_pct":       {"⚠️ Disco lleno", "%s %%"},
	"cpu_temp_c":     {"🔥 CPU caliente", "%s °C"},
	"gpu_temp_c":     {"🔥 GPU caliente", "%s °C"},
	"gpu_pct":        {"⚠️ GPU saturada", "%s %%"},
	"load1_per_core": {"⚠️ Load alta", "%s/core"},
}

// AlertLabel replica _alert_label (título y valor formateado).
func AlertLabel(key string, value float64, diskMount string) (string, string) {
	t, ok := alertTitles[key]
	var title, val string
	if !ok {
		title, val = key, pyjson.FloatRepr(value)
	} else if key == "load1_per_core" {
		title, val = t[0], fmt.Sprintf(t[1], fmt.Sprintf("%.2f", value))
	} else {
		title, val = t[0], fmt.Sprintf(t[1], py.FormatF0(value))
	}
	if key == "disk_pct" && diskMount != "" {
		val += " (" + diskMount + ")"
	}
	return title, val
}

func logErr(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
}

// ─── Monitor ─────────────────────────────────────────────────────────────────

// MonitorLoop toma un snapshot cada monitor.interval_s.
func MonitorLoop(ctx *httpserver.Context) {
	interval := time.Duration(ctx.Cfg.Sub("monitor").Int("interval_s", 60)) * time.Second
	failedSeen, sessionsSeen := false, false
	failed := map[string]bool{}
	sessions := map[string]bool{}
	lastTick := time.Now()

	ctx.Metrics.CPUPct()
	ctx.Metrics.NetThroughput()
	time.Sleep(2 * time.Second)

	var lastPrune time.Time
	for {
		t0 := time.Now()
		// Igual que en Python, el reloj monotónico no avanza durante la
		// suspensión, así que este salto casi nunca se detecta.
		wallSkip := t0.Sub(lastTick) - interval
		if wallSkip > 60*time.Second {
			ctx.Broker.Publish("resume", pyjson.New("gap_s", wallSkip.Seconds()))
			ctx.Audit.Log("resume", "gap_s", wallSkip.Seconds())
		}
		lastTick = t0
		func() {
			defer func() {
				if r := recover(); r != nil {
					logErr("monitor: tick failed: %v", r)
				}
			}()
			monitorTick(ctx, &failed, &failedSeen, &sessions, &sessionsSeen, &lastPrune)
		}()
		elapsed := time.Since(t0)
		sleep := interval - elapsed
		if sleep < time.Second {
			sleep = time.Second
		}
		time.Sleep(sleep)
	}
}

func monitorTick(ctx *httpserver.Context, failed *map[string]bool, failedSeen *bool,
	sessions *map[string]bool, sessionsSeen *bool, lastPrune *time.Time) {
	m := ctx.Metrics
	cpu := m.CPUPct()
	mem := m.Memory()
	disks := m.Disk()
	diskMount, diskPct := metrics.MaxPct(disks, nil)
	cpuTemp := m.CPUTempMax()
	gpuTemp := m.GPUMaxTemp()
	gpuPct := m.GPUMaxPct()
	la := m.LoadAvg()
	cores := m.CPUCount()
	loadPerCore := 0.0
	if cores != 0 {
		loadPerCore = la[0] / float64(cores)
	}
	ramPct, _ := mem.Get("pct")
	snap := pyjson.New(
		"cpu_pct", cpu, "ram_pct", ramPct,
		"gpu_pct", gpuPct, "cpu_temp", cpuTemp,
		"gpu_temp", gpuTemp, "load1", la[0],
		"disk_pct", diskPct, "disk_mount", diskMount,
	)
	if err := ctx.History.Insert(time.Now().Unix(), snap); err != nil {
		panic(err)
	}
	ctx.Broker.Publish("metric_tick", snap)

	if ctx.Alerts != nil {
		ram, _ := ramPct.(float64)
		checks := []struct {
			key string
			val float64
		}{
			{"cpu_pct", cpu}, {"ram_pct", ram}, {"disk_pct", diskPct},
			{"cpu_temp_c", cpuTemp}, {"gpu_temp_c", gpuTemp}, {"gpu_pct", gpuPct},
			{"load1_per_core", loadPerCore},
		}
		// La alerta de disco puede saltarse montajes; las métricas no.
		alertMount := diskMount
		if ignore := ctx.Cfg.Sub("alerts").Sub("disk_pct").Strings("ignore_mounts", nil); len(ignore) > 0 {
			var pct float64
			alertMount, pct = metrics.MaxPct(disks, ignore)
			checks[2].val = pct
		}
		inGame := screens.SteamRunning(ctx.Cfg) != nil
		for _, c := range checks {
			if ctx.Alerts.EvaluateInGame(c.key, c.val, inGame) {
				title, valStr := AlertLabel(c.key, c.val, alertMount)
				ctx.Broker.Publish("alert", pyjson.New(
					"key", c.key, "value", c.val,
					"title", title, "value_str", valStr,
					"snap", snap,
				))
				ctx.Audit.Log("alert", "key", c.key, "value", c.val)
			}
		}
	}

	now := map[string]bool{}
	for _, u := range metrics.ListFailedServices() {
		now[u] = true
	}
	if *failedSeen {
		for _, svc := range metrics.SortedKeys(now) {
			if !(*failed)[svc] {
				ctx.Broker.Publish("service_failed", pyjson.New("unit", svc))
				ctx.Audit.Log("service_failed", "service", svc)
			}
		}
	}
	*failed = now
	*failedSeen = true

	sessNow := metrics.ListSessions()
	if *sessionsSeen {
		for _, s := range metrics.SortedKeys(sessNow) {
			if !(*sessions)[s] {
				ctx.Broker.Publish("session_new", pyjson.New("session", s))
				ctx.Audit.Log("session_new", "session", s)
			}
		}
	}
	*sessions = sessNow
	*sessionsSeen = true

	// Recordatorios de calendario.
	if ctx.Calendar != nil {
		due, err := ctx.Calendar.PopDueReminders(time.Now())
		if err != nil {
			panic(err)
		}
		for _, ev := range due {
			inicio, _ := ev.Get("inicio")
			ini, _ := inicio.(string)
			cuando := "todo el día"
			if strings.Contains(ini, "T") {
				cuando = pySlice(ini, 11, 16)
			}
			titulo, _ := ev.Get("titulo")
			ctx.Broker.Publish("calendario_recordatorio", pyjson.New("title", titulo, "value_str", cuando))
			id, _ := ev.Get("id")
			ctx.Audit.Log("calendario_recordatorio", "evento", id)
		}
	}

	if time.Since(*lastPrune) > 6*time.Hour {
		if err := ctx.History.Prune(); err != nil {
			panic(err)
		}
		*lastPrune = time.Now()
	}
}

// pySlice es s[a:b] por caracteres.
func pySlice(s string, a, b int) string {
	r := []rune(s)
	if a > len(r) {
		return ""
	}
	if b > len(r) {
		b = len(r)
	}
	return string(r[a:b])
}

// FastTickLoop publica un metric_tick liviano cada monitor.tick_publish_s
// (sin tocar SQLite).
func FastTickLoop(ctx *httpserver.Context) {
	iv := ctx.Cfg.Sub("monitor").Int("tick_publish_s", 5)
	if iv < 1 {
		iv = 1
	}
	ctx.Metrics.CPUPct()
	time.Sleep(time.Second)
	for {
		func() {
			defer func() {
				if r := recover(); r != nil {
					logErr("fast_tick: failed: %v", r)
				}
			}()
			m := ctx.Metrics
			cpu := m.CPUPct()
			mem := m.Memory()
			la := m.LoadAvg()
			gpuPct := m.GPUMaxPct()
			gpuTemp := m.GPUMaxTemp()
			cpuTemp := m.CPUTempMax()
			ram, _ := mem.Get("pct")
			ctx.Broker.Publish("metric_tick", pyjson.New(
				"cpu_pct", cpu, "ram_pct", ram,
				"gpu_pct", gpuPct, "cpu_temp", cpuTemp,
				"gpu_temp", gpuTemp, "load1", la[0],
				"live", true,
			))
		}()
		time.Sleep(time.Duration(iv) * time.Second)
	}
}

// MaybePublishBoot publica "boot" si el boot_id cambió desde el último
// arranque del daemon.
func MaybePublishBoot(cfg *config.Map, audit *core.Audit, broker *httpserver.EventBroker) {
	data, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return
	}
	bootID := py.Strip(string(data))
	stateDir := filepath.Dir(cfg.Sub("history").String("db_path", "/var/lib/apppanda-backend/metrics.db"))
	marker := filepath.Join(stateDir, "last_boot_id")
	last := ""
	if core.Exists(marker) {
		if b, err := os.ReadFile(marker); err == nil {
			last = py.Strip(string(b))
		}
	}
	if bootID == "" || bootID == last {
		return
	}
	up := 0.0
	if b, err := os.ReadFile("/proc/uptime"); err == nil {
		if f := py.Split(string(b)); len(f) > 0 {
			if v, ok := py.ParseFloat(f[0]); ok {
				up = v
			}
		}
	}
	host := py.Strip(core.Run([]string{"hostname"}, 10*time.Second, nil))
	if host == "" {
		host = "?"
	}
	broker.Publish("boot", pyjson.New("boot_id", bootID, "uptime_s", up, "hostname", host))
	audit.Log("boot", "uptime_s", up, "boot_id", bootID)
	if err := os.WriteFile(marker, []byte(bootID+"\n"), 0o644); err != nil {
		logErr("could not persist boot marker: %v", err)
	}
}

// NewAPI arma la tabla de funciones que usa el servidor HTTP.
func NewAPI(ctx *httpserver.Context) *httpserver.API {
	return &httpserver.API{
		Ctx:                   ctx,
		Run:                   func(argv []string, t time.Duration) string { return core.Run(argv, t, nil) },
		TopProcesses:          metrics.TopProcesses,
		ListFailedServices:    metrics.ListFailedServices,
		ScreenOutputs:         screens.ScreenOutputs,
		ScreenSetOutput:       screens.ScreenSetOutput,
		ScreenDPMS:            screens.ScreenDPMS,
		ActiveCompositor:      screens.ActiveCompositor,
		WMCmd:                 screens.WMCmd,
		WMCmds:                screens.WMCmds,
		AudioSinks:            media.AudioSinks,
		AudioDefaultSink:      media.AudioDefaultSink,
		AudioSetSink:          screens.AudioSetSink,
		AudioMaster:           media.AudioMaster,
		AudioSetVolume:        media.AudioSetVolume,
		AudioSetMute:          media.AudioSetMute,
		AudioAppInputs:        media.AudioAppInputs,
		AudioSetAppVolume:     media.AudioSetAppVolume,
		AudioSetAppMute:       media.AudioSetAppMute,
		AudioSource:           media.AudioSource,
		AudioSetMicMute:       media.AudioSetMicMute,
		AudioSetMicVolume:     media.AudioSetMicVolume,
		ClipboardGet:          media.ClipboardGet,
		ClipboardSet:          media.ClipboardSet,
		ScenesList:            screens.ScenesList,
		SceneApply:            screens.SceneApply,
		TerminalRun:           system.TerminalRun,
		MemoriasList:          system.MemoriasList,
		PedidosList:           system.PedidosList,
		DockerList:            system.DockerList,
		DockerLogs:            system.DockerLogs,
		DockerAction:          system.DockerAction,
		SteamRunning:          screens.SteamRunning,
		SteamClose:            screens.SteamClose,
		ConsolaEstado:         screens.ConsolaEstado,
		ConsolaActivar:        screens.ConsolaActivar,
		PowerInhibit:          power.Inhibit,
		PowerInhibitState:     power.InhibitState,
		CaffeineSet:           power.CaffeineSet,
		CaffeineState:         power.CaffeineState,
		AppIconPNG:            system.AppIconPNG,
		MprisPlayers:          media.MprisPlayers,
		MprisStatus:           media.MprisStatus,
		MprisAction:           screens.MprisAction,
		PlayerVideoFullscreen: screens.PlayerVideoFullscreen,
		LanNeighbors:          system.LanNeighbors,
		DefaultGateway:        system.DefaultGateway,
		VPSStatus:             system.VPSStatus,
		VPSSummary:            system.VPSSummary,
		SteamGames:            system.SteamGames,
		SteamLaunch:           screens.SteamLaunch,
		SteamCoverPath:        system.SteamCoverPath,
		WolSend:               screens.WolSend,
		WolInfo:               screens.WolInfo,
		ExecutePower:          system.ExecutePower,
		SessionState:          system.SessionState,
		StreamEstado:          stream.Estado,
		StreamPreparar:        stream.Preparar,
		ExecuteKill:           system.ExecuteKill,
		ExecuteSvc:            system.ExecuteSvc,
		ExecuteApp:            system.ExecuteApp,
		ExecuteApplyUpdates:   system.ExecuteApplyUpdates,
		InputMouseMove:        input.MouseMove,
		InputMouseClick:       input.MouseClick,
		InputMouseScroll:      input.MouseScroll,
		InputCursorHighlight:  input.CursorHighlight,
		InputKeyPress:         input.KeyPress,
		InputTypeText:         input.TypeText,
	}
}

// Main es main() del daemon. Devuelve solo ante un error fatal.
func Main() error {
	path := config.Path()
	cfg, err := config.LoadWithDefaults(path)
	if err != nil {
		return err
	}
	// Modo enlace: agente liviano (laptop) que solo atiende el Enlace y la
	// música; sin SQLite de métricas, calendario, caffeine ni monitor.
	liviano := cfg.Sub("modo").Bool("enlace", false)
	stream.SessionState, stream.ExecuteUnlock = system.SessionState, system.ExecuteUnlock
	m := metrics.New()
	hist := cfg.Sub("history")
	var history *metrics.History
	var calendar *metrics.Calendar
	if !liviano {
		history, err = metrics.NewHistory(hist.String("db_path", "/var/lib/apppanda-backend/metrics.db"),
			hist.Int("retain_days", 14))
		if err != nil {
			return err
		}
		calendar, err = metrics.CalendarFromConfig(cfg)
		if err != nil {
			return err
		}
		// Retoma un temporizador de caffeine que quedó corriendo antes de reiniciar.
		power.CaffeineRestore(filepath.Dir(hist.String("db_path", "/var/lib/apppanda-backend/metrics.db")))
	}
	audit := core.NewAudit(core.ExpandUser(cfg.Sub("audit").String("log_path", "/var/log/apppanda-backend/audit.log")))

	broker := httpserver.NewEventBroker()
	ctx := &httpserver.Context{
		Cfg: cfg, Metrics: m, History: history, Audit: audit, Broker: broker,
		Alerts: metrics.NewAlerts(cfg), Sudo: sudobroker.New(), Calendar: calendar,
	}
	ctx.Enlace = enlace.New(cfg, broker, audit)
	audit.Log("start", "pid", os.Getpid(), "config", path, "liviano", liviano)
	h := cfg.Sub("http")
	mon := cfg.Sub("monitor")
	logErr("apppanda-backend starting (monitor=%s, http=%s, modo_enlace=%s)",
		pyRepr(mon.Value("enabled")), pyRepr(h.Value("enabled")), pyRepr(liviano))

	if h.Bool("enabled", true) {
		_, err := httpserver.Start(NewAPI(ctx), broker, httpserver.Options{
			Host:          h.String("host", "127.0.0.1"),
			Port:          h.Int("port", 8890),
			Tokens:        h.Strings("tokens", nil),
			Audit:         audit,
			TailscaleAuth: cfg.Sub("auth").Sub("tailscale"),
			RequireToken:  cfg.Sub("auth").Bool("require_token", false),
			Limitados:     tokensLimitados(cfg),
		})
		if err != nil {
			return err
		}
	}
	if err := ctx.Enlace.Start(); err != nil {
		// Sin socket local se pierde `panda`/`avisar`, pero el resto sigue.
		logErr("enlace: no se pudo abrir el socket local: %v", err)
	}
	if liviano {
		// Solo el tick en vivo (cada [monitor].tick_publish_s, 5 s por
		// defecto): no guarda histórico ni evalúa alertas.
		if mon.Bool("enabled", true) {
			go FastTickLoop(ctx)
		}
		select {}
	}

	MaybePublishBoot(cfg, audit, broker)

	if mon.Bool("enabled", true) {
		go MonitorLoop(ctx)
		go FastTickLoop(ctx)
	}
	select {} // los goroutines hacen el trabajo
}

// tokensLimitados lee [auth.limitados.<nombre>] token = "...", rutas = [...].
func tokensLimitados(cfg *config.Map) []httpserver.TokenLimitado {
	lim := cfg.Sub("auth").Sub("limitados")
	var out []httpserver.TokenLimitado
	for _, nombre := range lim.Keys() {
		t := lim.Sub(nombre)
		tok := t.String("token", "")
		if tok == "" {
			continue
		}
		out = append(out, httpserver.TokenLimitado{Nombre: nombre, Token: tok, Rutas: t.Strings("rutas", nil)})
	}
	return out
}

func pyRepr(v any) string {
	switch x := v.(type) {
	case bool:
		if x {
			return "True"
		}
		return "False"
	case nil:
		return "None"
	}
	return fmt.Sprint(v)
}
