package system

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"apppanda/internal/config"
	"apppanda/internal/core"
	"apppanda/internal/pyjson"
)

// vpsInfoCmd junta el estado del servidor en líneas clave=valor, fáciles de
// interpretar acá sin depender del formato de uptime, df o free. Solo lee:
// /proc, df y, si el usuario puede, la lista de contenedores.
const vpsInfoCmd = `echo "host=$(hostname)"; ` +
	`echo "up=$(cut -d' ' -f1 /proc/uptime)"; ` +
	`echo "load=$(cut -d' ' -f1-3 /proc/loadavg)"; ` +
	`echo "cores=$(nproc)"; ` +
	`df -Pk / | awk 'NR==2{print "disk="$2" "$3}'; ` +
	`awk '/^MemTotal:/{t=$2}/^MemAvailable:/{a=$2}END{print "mem="t" "a}' /proc/meminfo; ` +
	`docker ps -a --format 'docker={{.Names}}|{{.State}}|{{.Status}}' 2>/dev/null | head -40; ` +
	`echo fin=1`

// VPSSummary devuelve el estado de un servidor ({alias, label, output, error,
// info}). Sin summary_cmd propio corre vpsInfoCmd y entrega los datos ya
// interpretados en info (más un texto equivalente en output, para las
// versiones de la app que solo muestran texto). Con summary_cmd propio
// devuelve su salida tal cual.
func VPSSummary(cfg *config.Map, alias string) *pyjson.Obj {
	spec := cfg.Sub("vps").Sub("hosts").Sub(alias)
	if spec == nil {
		return pyjson.New("alias", alias, "output", "",
			"error", fmt.Sprintf("VPS '%s' no configurado", alias))
	}
	body := pyjson.New("alias", alias, "label", spec.String("label", alias))
	if spec.String("summary_cmd", "") != "" {
		out, err := VPSStatus(cfg, alias)
		return body.Set("output", out).Set("error", err)
	}
	sshAlias := spec.String("ssh_alias", "")
	if sshAlias == "" {
		sshAlias = alias
	}
	out := core.Run([]string{"ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=6",
		sshAlias, vpsInfoCmd}, 25*time.Second, nil)
	info := ParseVPSInfo(out)
	if info == nil {
		msg := strings.TrimSpace(out)
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return body.Set("output", "").Set("error", "sin respuesta por SSH: "+msg)
	}
	return body.Set("output", vpsInfoText(info)).Set("error", nil).Set("info", info)
}

// ParseVPSInfo interpreta la salida de vpsInfoCmd. Devuelve nil si el servidor
// no llegó a responder (falta la marca final o el tiempo encendido).
func ParseVPSInfo(out string) *pyjson.Obj {
	fields := map[string]string{}
	containers := []*pyjson.Obj{}
	for _, line := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		if k == "docker" {
			p := strings.SplitN(v, "|", 3)
			if len(p) == 3 && p[0] != "" {
				containers = append(containers, pyjson.New("name", p[0], "state", p[1], "status", p[2]))
			}
			continue
		}
		fields[k] = v
	}
	up, err := strconv.ParseFloat(fields["up"], 64)
	if err != nil || fields["fin"] != "1" {
		return nil
	}
	info := pyjson.New("hostname", fields["host"], "uptime_s", up)

	load := []any{}
	for _, f := range strings.Fields(fields["load"]) {
		if n, err := strconv.ParseFloat(f, 64); err == nil {
			load = append(load, n)
		}
	}
	info.Set("load", load)
	if n, err := strconv.Atoi(fields["cores"]); err == nil && n > 0 {
		info.Set("cores", n)
	}
	// kb → GiB, con el porcentaje ya calculado.
	usage := func(totalKB, usedKB float64) *pyjson.Obj {
		const gib = 1024 * 1024
		pct := 0.0
		if totalKB > 0 {
			pct = usedKB / totalKB * 100
		}
		return pyjson.New("total_g", totalKB/gib, "used_g", usedKB/gib, "pct", pct)
	}
	if d := strings.Fields(fields["disk"]); len(d) == 2 {
		total, e1 := strconv.ParseFloat(d[0], 64)
		used, e2 := strconv.ParseFloat(d[1], 64)
		if e1 == nil && e2 == nil {
			info.Set("disk", usage(total, used))
		}
	}
	if m := strings.Fields(fields["mem"]); len(m) == 2 {
		total, e1 := strconv.ParseFloat(m[0], 64)
		avail, e2 := strconv.ParseFloat(m[1], 64)
		if e1 == nil && e2 == nil {
			info.Set("mem", usage(total, total-avail))
		}
	}
	info.Set("containers", containers)
	return info
}

// vpsInfoText resume info en texto plano.
func vpsInfoText(info *pyjson.Obj) string {
	var b strings.Builder
	if up, ok := info.GetOr("uptime_s", 0.0).(float64); ok {
		fmt.Fprintf(&b, "Encendido hace %.1f días\n", up/86400)
	}
	if load, ok := info.GetOr("load", nil).([]any); ok && len(load) > 0 {
		fmt.Fprintf(&b, "Carga: %v\n", load[0])
	}
	for _, part := range [][2]string{{"disk", "Disco"}, {"mem", "Memoria"}} {
		if o, ok := info.GetOr(part[0], nil).(*pyjson.Obj); ok {
			used, _ := o.GetOr("used_g", 0.0).(float64)
			total, _ := o.GetOr("total_g", 0.0).(float64)
			pct, _ := o.GetOr("pct", 0.0).(float64)
			fmt.Fprintf(&b, "%s: %.1f de %.1f GB (%.0f %%)\n", part[1], used, total, pct)
		}
	}
	if cs, ok := info.GetOr("containers", nil).([]*pyjson.Obj); ok && len(cs) > 0 {
		fmt.Fprintf(&b, "Contenedores: %d\n", len(cs))
	}
	return strings.TrimRight(b.String(), "\n")
}
