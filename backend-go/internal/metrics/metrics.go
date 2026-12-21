// Package metrics es el port de panda_metrics.py: métricas del sistema,
// alertas con histéresis, histórico SQLite, calendario y consultas de sistema.
package metrics

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"apppanda/internal/core"
	"apppanda/internal/py"
	"apppanda/internal/pyjson"
)

var tempInputRe = regexp.MustCompile(`^temp\d+_input$`)

type netPrev struct {
	rx, tx int64
	t      time.Time
}

// Metrics guarda el estado entre snapshots para los deltas (CPU%, red).
type Metrics struct {
	mu      sync.Mutex
	cpuPrev *[2]int64
	netPrev map[string]netPrev
	start   time.Time
}

// New crea un Metrics.
func New() *Metrics {
	return &Metrics{netPrev: map[string]netPrev{}, start: time.Now()}
}

// CPUPct es el % de CPU desde la lectura anterior (0.0 la primera vez).
func (m *Metrics) CPUPct() float64 {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0.0
	}
	line, _, _ := strings.Cut(string(data), "\n")
	parts := py.Split(line)
	if len(parts) < 5 {
		return 0.0
	}
	vals := make([]int64, 0, len(parts)-1)
	for _, p := range parts[1:] {
		v, err := strconv.ParseInt(p, 10, 64)
		if err != nil {
			return 0.0
		}
		vals = append(vals, v)
	}
	idle := vals[3]
	if len(vals) > 4 {
		idle += vals[4]
	}
	var total int64
	for _, v := range vals {
		total += v
	}
	m.mu.Lock()
	prev := m.cpuPrev
	m.cpuPrev = &[2]int64{idle, total}
	m.mu.Unlock()
	if prev == nil {
		return 0.0
	}
	dIdle := idle - prev[0]
	dTotal := total - prev[1]
	if dTotal <= 0 {
		return 0.0
	}
	pct := (1 - float64(dIdle)/float64(dTotal)) * 100
	if pct > 100.0 {
		pct = 100.0
	}
	if pct < 0.0 {
		pct = 0.0
	}
	return pct
}

// CPUCount es os.cpu_count().
func (m *Metrics) CPUCount() int {
	if n := runtime.NumCPU(); n > 0 {
		return onlineCPUs(n)
	}
	return 1
}

// onlineCPUs: os.cpu_count() cuenta las CPU del sistema, no la afinidad del
// proceso (runtime.NumCPU sí la respeta); se lee /sys para igualarlo.
func onlineCPUs(fallback int) int {
	data, err := os.ReadFile("/sys/devices/system/cpu/online")
	if err != nil {
		return fallback
	}
	total := 0
	for _, part := range strings.Split(strings.TrimSpace(string(data)), ",") {
		a, b, found := strings.Cut(part, "-")
		x, err1 := strconv.Atoi(a)
		if err1 != nil {
			return fallback
		}
		if !found {
			total++
			continue
		}
		y, err2 := strconv.Atoi(b)
		if err2 != nil {
			return fallback
		}
		total += y - x + 1
	}
	if total <= 0 {
		return fallback
	}
	return total
}

// LoadAvg devuelve las tres cargas de /proc/loadavg.
func (m *Metrics) LoadAvg() [3]float64 {
	data, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return [3]float64{}
	}
	parts := py.Split(string(data))
	if len(parts) < 3 {
		return [3]float64{}
	}
	var out [3]float64
	for i := 0; i < 3; i++ {
		f, err := strconv.ParseFloat(parts[i], 64)
		if err != nil {
			return [3]float64{}
		}
		out[i] = f
	}
	return out
}

// Memory devuelve {total_g, used_g, pct}.
func (m *Metrics) Memory() *pyjson.Obj {
	zero := pyjson.New("total_g", 0.0, "used_g", 0.0, "pct", 0.0)
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return zero
	}
	mi := map[string]int64{}
	for _, line := range strings.SplitAfter(string(data), "\n") {
		if line == "" {
			continue
		}
		k, _, v := py.Partition(line, ":")
		f := py.Split(v)
		if len(f) == 0 {
			return zero
		}
		n, err := strconv.ParseInt(f[0], 10, 64)
		if err != nil {
			return zero
		}
		mi[k] = n
	}
	total := mi["MemTotal"]
	avail, ok := mi["MemAvailable"]
	if !ok {
		avail = mi["MemFree"]
	}
	used := total - avail
	pct := 0.0
	if total != 0 {
		pct = 100 * float64(used) / float64(total)
	}
	return pyjson.New(
		"total_g", float64(total)/1024/1024,
		"used_g", float64(used)/1024/1024,
		"pct", pct,
	)
}

// Disk lista los montajes de df con su ocupación.
func (m *Metrics) Disk() []*pyjson.Obj {
	out := core.Run([]string{
		"df", "-k", "--output=source,size,used,avail,pcent,target",
		"-x", "tmpfs", "-x", "devtmpfs", "-x", "overlay", "-x", "squashfs",
		"-x", "efivarfs", "-x", "fuse.portal", "-x", "nsfs",
	}, 10*time.Second, nil)
	result := []*pyjson.Obj{}
	lines := py.Splitlines(py.Strip(out))
	if len(lines) > 0 {
		lines = lines[1:]
	}
	for _, line := range lines {
		parts := py.Split(line)
		if len(parts) < 6 {
			continue
		}
		sizeK, err1 := py.ParseInt(parts[1])
		usedK, err2 := py.ParseInt(parts[2])
		if !err1 || !err2 {
			continue
		}
		pct, ok := py.ParseFloat(strings.TrimRight(parts[4], "%"))
		if !ok {
			pct = 0.0
		}
		result = append(result, pyjson.New(
			"source", parts[0],
			"mount", parts[5],
			"size_g", float64(sizeK)/1024/1024,
			"used_g", float64(usedK)/1024/1024,
			"pct", pct,
		))
	}
	return result
}

// DiskMaxPct devuelve el montaje más lleno y su %.
func (m *Metrics) DiskMaxPct() (string, float64) {
	return MaxPct(m.Disk(), nil)
}

// MaxPct devuelve el montaje más lleno de rows y su %, sin contar los de
// ignore (por ejemplo, un disco de películas que está lleno a propósito).
func MaxPct(rows []*pyjson.Obj, ignore []string) (string, float64) {
	worstMount, worstPct := "", 0.0
	for _, r := range rows {
		v, _ := r.Get("mount")
		mount, _ := v.(string)
		if slices.Contains(ignore, mount) {
			continue
		}
		if worstMount == "" || f(r, "pct") > worstPct {
			worstMount, worstPct = mount, f(r, "pct")
		}
	}
	return worstMount, worstPct
}

func f(o *pyjson.Obj, k string) float64 {
	v, _ := o.Get(k)
	x, _ := v.(float64)
	return x
}

// Temps lee las temperaturas de `sensors -j` o, si no, de /sys/class/thermal.
func (m *Metrics) Temps() []*pyjson.Obj {
	out := core.Run([]string{"sensors", "-A", "-j"}, 5*time.Second, nil)
	if !strings.HasPrefix(out, "<") {
		data, err := pyjson.Decode([]byte(out))
		if obj, ok := data.(*pyjson.Obj); err == nil && ok && obj.Len() > 0 {
			rows := []*pyjson.Obj{}
			for _, chip := range obj.Pairs() {
				content, ok := chip.V.(*pyjson.Obj)
				if !ok {
					continue
				}
				for _, lab := range content.Pairs() {
					sensor, ok := lab.V.(*pyjson.Obj)
					if !ok {
						continue
					}
					for _, kv := range sensor.Pairs() {
						if !tempInputRe.MatchString(kv.K) {
							continue
						}
						var c float64
						switch x := kv.V.(type) {
						case int64:
							c = float64(x)
						case float64:
							c = x
						default:
							continue
						}
						rows = append(rows, pyjson.New("chip", chip.K, "label", lab.K, "c", c))
						break
					}
				}
			}
			if len(rows) > 0 {
				return rows
			}
		}
	}
	rows := []*pyjson.Obj{}
	zones, _ := filepath.Glob("/sys/class/thermal/thermal_zone*")
	sort.Strings(zones)
	for _, z := range zones {
		t, err1 := os.ReadFile(filepath.Join(z, "type"))
		v, err2 := os.ReadFile(filepath.Join(z, "temp"))
		if err1 != nil || err2 != nil {
			continue
		}
		n, ok := py.ParseInt(string(v))
		if !ok {
			continue
		}
		rows = append(rows, pyjson.New("chip", "thermal", "label", py.Strip(string(t)), "c", float64(n)/1000))
	}
	return rows
}

var cpuLabelKeys = []string{"tctl", "tdie", "package id", "core ", "core_", "cpu"}
var cpuChipKeys = []string{"k10temp", "coretemp", "zenpower"}

// CPUTempMax es la temperatura máxima de los sensores de CPU.
func (m *Metrics) CPUTempMax() float64 {
	best, found := 0.0, false
	for _, r := range m.Temps() {
		lv, _ := r.Get("label")
		cv, _ := r.Get("chip")
		label, _ := lv.(string)
		chip, _ := cv.(string)
		label, chip = strings.ToLower(label), strings.ToLower(chip)
		match := false
		for _, k := range cpuLabelKeys {
			if strings.Contains(label, k) {
				match = true
			}
		}
		for _, k := range cpuChipKeys {
			if strings.Contains(chip, k) {
				match = true
			}
		}
		if match {
			c := f(r, "c")
			if !found || c > best {
				best, found = c, true
			}
		}
	}
	return best
}

func readTrim(p string) (string, bool) {
	b, err := os.ReadFile(p)
	if err != nil {
		return "", false
	}
	return py.Strip(string(b)), true
}

var cardRe = regexp.MustCompile(`^card[0-9]$`)

// GPUs lista las GPU AMD/NVIDIA/Intel con uso, VRAM, temperatura, etc.
func (m *Metrics) GPUs() []*pyjson.Obj {
	result := []*pyjson.Obj{}
	cards, _ := filepath.Glob("/sys/class/drm/card[0-9]")
	sort.Strings(cards)
	vendors := map[string]string{"0x1002": "AMD", "0x10de": "NVIDIA", "0x8086": "Intel"}
	for _, card := range cards {
		dev := filepath.Join(card, "device")
		vendor, ok := readTrim(filepath.Join(dev, "vendor"))
		if !ok {
			continue
		}
		vname, known := vendors[vendor]
		if !known {
			continue
		}
		entry := pyjson.New(
			"name", filepath.Base(card), "vendor", vname,
			"pct", nil, "mem_pct", nil, "mem_used_g", nil, "mem_total_g", nil,
			"temp_c", nil, "power_w", nil, "fan_rpm", nil,
		)
		busy := filepath.Join(dev, "gpu_busy_percent")
		if core.Exists(busy) {
			if s, ok := readTrim(busy); ok {
				if v, ok := py.ParseFloat(s); ok {
					entry.Set("pct", v)
				}
			}
		}
		mu, mt := filepath.Join(dev, "mem_info_vram_used"), filepath.Join(dev, "mem_info_vram_total")
		if core.Exists(mu) && core.Exists(mt) {
			su, ok1 := readTrim(mu)
			st, ok2 := readTrim(mt)
			u, ok3 := py.ParseInt(su)
			t, ok4 := py.ParseInt(st)
			if ok1 && ok2 && ok3 && ok4 {
				entry.Set("mem_used_g", float64(u)/(1<<30))
				entry.Set("mem_total_g", float64(t)/(1<<30))
				if t != 0 {
					entry.Set("mem_pct", 100*float64(u)/float64(t))
				}
			}
		}
		hwdir := filepath.Join(dev, "hwmon")
		if core.Exists(hwdir) {
			hwmons, _ := filepath.Glob(filepath.Join(hwdir, "hwmon*"))
			for _, hw := range hwmons {
				temps, _ := filepath.Glob(filepath.Join(hw, "temp*_input"))
				for _, tf := range temps {
					s, ok := readTrim(tf)
					n, ok2 := py.ParseInt(s)
					if !ok || !ok2 {
						continue
					}
					c := float64(n) / 1000
					cur, _ := entry.Get("temp_c")
					if cur == nil || c > cur.(float64) {
						entry.Set("temp_c", c)
					}
				}
				if p := filepath.Join(hw, "power1_average"); core.Exists(p) {
					if s, ok := readTrim(p); ok {
						if n, ok := py.ParseInt(s); ok {
							entry.Set("power_w", float64(n)/1_000_000)
						}
					}
				}
				if fp := filepath.Join(hw, "fan1_input"); core.Exists(fp) {
					if s, ok := readTrim(fp); ok {
						if n, ok := py.ParseInt(s); ok {
							entry.Set("fan_rpm", n)
						}
					}
				}
			}
		}
		result = append(result, entry)
	}
	hasNvidia := false
	for _, g := range result {
		v, _ := g.Get("vendor")
		p, _ := g.Get("pct")
		if v == "NVIDIA" && p != nil {
			hasNvidia = true
		}
	}
	if core.Which("nvidia-smi") && !hasNvidia {
		out := core.Run([]string{
			"nvidia-smi",
			"--query-gpu=name,utilization.gpu,memory.used,memory.total,temperature.gpu,power.draw",
			"--format=csv,noheader,nounits",
		}, 5*time.Second, nil)
		if !strings.HasPrefix(out, "<") {
			for _, line := range py.Splitlines(py.Strip(out)) {
				raw := strings.Split(line, ",")
				parts := make([]string, len(raw))
				for i, p := range raw {
					parts[i] = py.Strip(p)
				}
				if len(parts) < 6 {
					continue
				}
				var nums [5]float64
				bad := false
				for i := 1; i <= 5; i++ {
					v, ok := py.ParseFloat(parts[i])
					if !ok {
						bad = true
						break
					}
					nums[i-1] = v
				}
				if bad {
					continue
				}
				var memPct any
				if nums[2] != 0 {
					memPct = 100 * nums[1] / nums[2]
				}
				result = append(result, pyjson.New(
					"name", parts[0], "vendor", "NVIDIA",
					"pct", nums[0],
					"mem_used_g", nums[1]/1024,
					"mem_total_g", nums[2]/1024,
					"mem_pct", memPct,
					"temp_c", nums[3],
					"power_w", nums[4],
					"fan_rpm", nil,
				))
			}
		}
	}
	return result
}

func maxField(gpus []*pyjson.Obj, k string) float64 {
	best, found := 0.0, false
	for _, g := range gpus {
		v, _ := g.Get(k)
		x, ok := v.(float64)
		if !ok || x == 0 {
			continue
		}
		if !found || x > best {
			best, found = x, true
		}
	}
	return best
}

// GPUMaxTemp es la temperatura máxima de las GPU (0.0 si no hay).
func (m *Metrics) GPUMaxTemp() float64 { return maxField(m.GPUs(), "temp_c") }

// GPUMaxPct es el uso máximo de las GPU (0.0 si no hay).
func (m *Metrics) GPUMaxPct() float64 { return maxField(m.GPUs(), "pct") }

// NetThroughput calcula bytes/s por interfaz desde la lectura anterior.
func (m *Metrics) NetThroughput() *pyjson.Obj {
	data, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return pyjson.New()
	}
	lines := strings.SplitAfter(string(data), "\n")
	if len(lines) > 2 {
		lines = lines[2:]
	} else {
		lines = nil
	}
	now := time.Now()
	result := pyjson.New()
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, line := range lines {
		if !strings.Contains(line, ":") {
			continue
		}
		name, _, rest := py.Partition(line, ":")
		name = py.Strip(name)
		if name == "lo" {
			continue
		}
		cols := py.Split(rest)
		if len(cols) < 9 {
			continue
		}
		rx, _ := strconv.ParseInt(cols[0], 10, 64)
		tx, _ := strconv.ParseInt(cols[8], 10, 64)
		prev, had := m.netPrev[name]
		m.netPrev[name] = netPrev{rx, tx, now}
		if had {
			dt := now.Sub(prev.t).Seconds()
			if dt > 0 {
				result.Set(name, pyjson.New(
					"rx_bps", float64(rx-prev.rx)/dt,
					"tx_bps", float64(tx-prev.tx)/dt,
					"rx_total", rx, "tx_total", tx,
				))
			}
		} else {
			result.Set(name, pyjson.New(
				"rx_bps", 0.0, "tx_bps", 0.0,
				"rx_total", rx, "tx_total", tx,
			))
		}
	}
	return result
}

// ─── Consultas de sistema ────────────────────────────────────────────────────

// ListFailedServices lista las unidades en estado failed.
func ListFailedServices() []string {
	out := core.Run([]string{"systemctl", "list-units", "--state=failed",
		"--no-legend", "--no-pager", "--plain"}, 10*time.Second, nil)
	if strings.HasPrefix(out, "<") {
		return []string{}
	}
	units := []string{}
	for _, line := range py.Splitlines(py.Strip(out)) {
		if parts := py.Split(line); len(parts) > 0 {
			units = append(units, parts[0])
		}
	}
	return units
}

// ListSessions devuelve los ids de sesión de logind.
func ListSessions() map[string]bool {
	out := core.Run([]string{"loginctl", "list-sessions", "--no-legend", "--no-pager"}, 10*time.Second, nil)
	ids := map[string]bool{}
	if strings.HasPrefix(out, "<") {
		return ids
	}
	for _, line := range py.Splitlines(py.Strip(out)) {
		if parts := py.Split(line); len(parts) > 0 {
			ids[parts[0]] = true
		}
	}
	return ids
}

// SortedKeys devuelve las claves de un set ordenadas.
func SortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// TopProcesses devuelve hasta n filas [pid, user, pcpu, pmem, comm].
func TopProcesses(by string, n int) [][]string {
	sortKey := "-pmem"
	if by == "cpu" {
		sortKey = "-pcpu"
	}
	out := core.Run([]string{"ps", "-eo", "pid,user:12,pcpu,pmem,comm",
		"--sort", sortKey, "--no-headers"}, 10*time.Second, nil)
	rows := [][]string{}
	lines := py.Splitlines(py.Strip(out))
	if len(lines) > n {
		lines = lines[:n]
	}
	for _, line := range lines {
		if parts := py.SplitN(line, 4); len(parts) == 5 {
			rows = append(rows, parts)
		}
	}
	return rows
}
