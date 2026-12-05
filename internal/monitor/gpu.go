package monitor

import (
	"encoding/json/v2"
	"slices"
	"strconv"
	"strings"
)

const mib = 1 << 20

// parseNvidia reads
// "nvidia-smi --query-gpu=index,name,utilization.gpu,memory.used,memory.total,temperature.gpu,power.draw --format=csv,noheader,nounits".
// Memory is in MiB. A field the card does not report is "[N/A]" and becomes 0.
func parseNvidia(s string) []GPU {
	var out []GPU
	for line := range strings.Lines(s) {
		f := strings.Split(strings.TrimSpace(line), ", ")
		if len(f) < 7 {
			continue
		}
		idx, err := strconv.Atoi(strings.TrimSpace(f[0]))
		if err != nil {
			continue
		}
		g := GPU{Index: idx, Name: strings.TrimSpace(f[1])}
		g.Util = smiNumber(f[2])
		g.MemUsed = uint64(smiNumber(f[3]) * mib)
		g.MemTotal = uint64(smiNumber(f[4]) * mib)
		g.TempC = smiNumber(f[5])
		g.PowerW = smiNumber(f[6])
		out = append(out, g)
	}
	return out
}

func smiNumber(s string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}

// parseROCm reads "rocm-smi --json": one object per card ("card0", ...), with
// values as strings under descriptive keys that vary a little between
// versions, so keys are matched by their words.
func parseROCm(s string) []GPU {
	var cards map[string]map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(s)), &cards); err != nil {
		return nil
	}
	names := make([]string, 0, len(cards))
	for k := range cards {
		if strings.HasPrefix(k, "card") {
			names = append(names, k)
		}
	}
	slices.SortFunc(names, func(a, b string) int { return cardIndex(a) - cardIndex(b) })
	var out []GPU
	for _, name := range names {
		c := cards[name]
		g := GPU{Index: cardIndex(name)}
		for k, v := range c {
			lk := strings.ToLower(k)
			val := anyNumber(v)
			switch {
			case strings.Contains(lk, "gpu use"):
				g.Util = val
			case strings.Contains(lk, "vram total used"), strings.Contains(lk, "vram used"):
				g.MemUsed = uint64(val)
			case strings.Contains(lk, "vram total memory"):
				g.MemTotal = uint64(val)
			case strings.Contains(lk, "temperature") && (strings.Contains(lk, "edge") || g.TempC == 0):
				g.TempC = val
			case strings.Contains(lk, "card series"), strings.Contains(lk, "card model"):
				if str, ok := v.(string); ok && g.Name == "" {
					g.Name = str
				}
			}
		}
		out = append(out, g)
	}
	return out
}

func cardIndex(name string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(name, "card"))
	return n
}

func anyNumber(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case string:
		return smiNumber(x)
	}
	return 0
}

// maxGPUMem is the largest video-memory byte count accepted from ioreg.
// Intel's inUseSysMemoryBytes is sometimes a negative counter wrapped to
// uint64 (18446744073138712576 in a published dump). 4 TiB is above any Mac
// GPU allocation, so a wrapped counter is dropped and a real one is kept.
const maxGPUMem = 4 << 40

// ioregAccel is one IOAccelerator entry from `ioreg -r -d 1 -w 0 -c IOAccelerator`.
type ioregAccel struct {
	className string
	model     string
	memTotal  uint64
	stats     map[string]uint64
}

// darwinGPUs merges built-in GPUs from ioreg with nvidia-smi.
//
// nvidia-smi wins for NVIDIA cards: an eGPU can appear in both, and smi
// reports memory, temperature and power that ioreg does not. The built-in
// GPU stays and is listed first. When nvidia-smi is the only source, its
// own indexes are kept.
func darwinGPUs(ioregOut, nvidiaOut string) []GPU {
	nv := parseNvidia(nvidiaOut)
	builtin := parseIOAccelerator(ioregOut)
	if len(nv) > 0 {
		builtin = slices.DeleteFunc(builtin, func(g GPU) bool { return nvidiaLike(g.Name) })
	}
	return combineGPUs(builtin, nv)
}

func nvidiaLike(name string) bool {
	n := strings.ToLower(name)
	return strings.Contains(n, "nvidia") || strings.Contains(n, "geforce") || strings.Contains(n, "nvda")
}

// combineGPUs appends second after first. second is renumbered so indexes
// are unique. An empty first leaves second's indexes alone.
func combineGPUs(first, second []GPU) []GPU {
	if len(first) == 0 {
		return second
	}
	if len(second) == 0 {
		return first
	}
	out := make([]GPU, 0, len(first)+len(second))
	out = append(out, first...)
	base := len(first)
	for i, g := range second {
		g.Index = base + i
		out = append(out, g)
	}
	return out
}

// parseIOAccelerator reads ioreg text. An accelerator becomes a GPU only when
// its PerformanceStatistics dictionary has a utilization key, including a
// reported 0%. Memory, temperature and a discrete VRAM total are filled when
// those keys exist and the value is plausible. powermetrics is not used: it
// asks for an administrator password, which a sample must not do, so Apple
// GPU temperature and power stay 0.
func parseIOAccelerator(s string) []GPU {
	var accels []ioregAccel
	cur := -1
	var pending strings.Builder
	open := false
	finish := func() {
		if cur < 0 || !open {
			return
		}
		accels[cur].stats = ioregIntDict(pending.String())
		pending.Reset()
		open = false
	}
	for line := range strings.Lines(s) {
		if name, ok := ioregObject(line); ok {
			finish()
			accels = append(accels, ioregAccel{className: name})
			cur = len(accels) - 1
			continue
		}
		if cur < 0 {
			continue
		}
		if open {
			pending.WriteString(line)
			if strings.Contains(line, "}") {
				finish()
			}
			continue
		}
		if body, closed, ok := performanceStats(line); ok {
			if closed {
				accels[cur].stats = ioregIntDict(body)
			} else {
				open = true
				pending.Reset()
				pending.WriteString(body)
				pending.WriteByte('\n')
			}
			continue
		}
		noteIORegProp(&accels[cur], line)
	}
	finish()
	return gpusFromAccels(accels)
}

func ioregObject(line string) (string, bool) {
	rest, ok := strings.CutPrefix(strings.TrimLeft(line, " \t|"), "+-o ")
	if !ok {
		return "", false
	}
	name, _, _ := strings.Cut(rest, " ")
	name, _, _ = strings.Cut(name, "<")
	return name, name != ""
}

func noteIORegProp(a *ioregAccel, line string) {
	if v, ok := ioregScalar(line, "IOClass"); ok {
		a.className = v
	}
	if v, ok := ioregScalar(line, "model"); ok && !hexBlob(v) {
		a.model = v
	}
	if mb, ok := ioregUint(line, "VRAM,totalMB"); ok && mb > 0 && mb <= maxGPUMem/mib {
		a.memTotal = mb * mib
	}
}

// performanceStats returns the body of a PerformanceStatistics value starting
// at '{'. closed is false when the dictionary continues on later lines.
func performanceStats(line string) (body string, closed, ok bool) {
	const key = `"PerformanceStatistics"`
	_, rest, found := strings.Cut(line, key)
	if !found {
		return "", false, false
	}
	rest = strings.TrimSpace(rest)
	rest, found = strings.CutPrefix(rest, "=")
	if !found {
		return "", false, false
	}
	rest = strings.TrimSpace(rest)
	brace := strings.IndexByte(rest, '{')
	if brace < 0 {
		return "", false, false
	}
	rest = rest[brace:]
	if end := strings.IndexByte(rest, '}'); end >= 0 {
		return rest[:end+1], true, true
	}
	return rest, false, true
}

func ioregScalar(line, key string) (string, bool) {
	_, rest, ok := strings.Cut(line, `"`+key+`"`)
	if !ok {
		return "", false
	}
	rest = strings.TrimSpace(rest)
	rest, ok = strings.CutPrefix(rest, "=")
	if !ok {
		return "", false
	}
	rest = strings.TrimSpace(rest)
	if rest == "" || rest[0] == '{' {
		return "", false
	}
	if trimmed, ok := strings.CutPrefix(rest, "<"); ok {
		rest = strings.TrimSpace(trimmed)
		if cut, _, found := strings.Cut(rest, ">"); found {
			rest = cut
		}
	}
	rest = strings.Trim(strings.TrimSpace(rest), `"`)
	rest = strings.TrimRight(rest, "\x00")
	return rest, rest != ""
}

func ioregUint(line, key string) (uint64, bool) {
	v, ok := ioregScalar(line, key)
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseUint(v, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

// hexBlob reports a value ioreg printed as raw registry data, such as
// <6b100000>, rather than a GPU model string.
func hexBlob(s string) bool {
	if len(s) < 8 || len(s)%2 != 0 {
		return false
	}
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f', r >= 'A' && r <= 'F':
		default:
			return false
		}
	}
	return true
}

// leadingUint splits a non-negative integer off the front of s.
func leadingUint(s string) (string, string) {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return s[:i], s[i:]
}

// ioregIntDict reads {"key"=1,"key 2"=2}. Values that are not integers are
// skipped. PerformanceStatistics is a flat dictionary.
func ioregIntDict(dict string) map[string]uint64 {
	out := map[string]uint64{}
	rest := dict
	for {
		start := strings.IndexByte(rest, '"')
		if start < 0 {
			break
		}
		rest = rest[start+1:]
		end := strings.IndexByte(rest, '"')
		if end < 0 {
			break
		}
		key := rest[:end]
		rest = strings.TrimSpace(rest[end+1:])
		var found bool
		rest, found = strings.CutPrefix(rest, "=")
		if !found {
			continue
		}
		rest = strings.TrimSpace(rest)
		// The value ends at the first non-digit. Inline dictionaries use
		// commas; the expanded form puts the next key on the following line.
		var raw string
		raw, rest = leadingUint(rest)
		if n, err := strconv.ParseUint(raw, 10, 64); err == nil {
			out[key] = n
		}
	}
	return out
}

func gpusFromAccels(accels []ioregAccel) []GPU {
	var out []GPU
	for _, a := range accels {
		util, ok := ioregUtil(a.stats)
		if !ok {
			continue
		}
		out = append(out, GPU{
			Index:    len(out),
			Name:     accelName(a.className, a.model),
			Util:     util,
			MemUsed:  ioregMemUsed(a.stats),
			MemTotal: a.memTotal,
			TempC:    ioregTemp(a.stats),
		})
	}
	return out
}

func accelName(className, model string) string {
	if model != "" && !hexBlob(model) {
		return model
	}
	c := strings.ToLower(className)
	switch {
	case strings.Contains(c, "agx"), strings.Contains(c, "apple"):
		return "Apple GPU"
	case strings.Contains(c, "intel"):
		return "Intel GPU"
	case strings.Contains(c, "amd"), strings.Contains(c, "radeon"):
		return "AMD GPU"
	case strings.Contains(c, "nvda"), strings.Contains(c, "nvidia"), strings.Contains(c, "geforce"):
		return "NVIDIA GPU"
	}
	if className != "" {
		return className
	}
	return "GPU"
}

func ioregUtil(stats map[string]uint64) (float64, bool) {
	for _, key := range []string{"Device Utilization %", "GPU Activity(%)"} {
		v, ok := stats[key]
		if !ok {
			continue
		}
		return float64(min(v, 100)), true
	}
	return 0, false
}

func ioregMemUsed(stats map[string]uint64) uint64 {
	if v, ok := ioregSane(stats, "vramUsedBytes"); ok {
		return v
	}
	if v, ok := ioregSane(stats, "inUseVidMemoryBytes"); ok && v > 0 {
		return v
	}
	for _, key := range []string{"In use system memory", "inUseSysMemoryBytes"} {
		if v, ok := ioregSane(stats, key); ok {
			return v
		}
	}
	return 0
}

func ioregSane(stats map[string]uint64, key string) (uint64, bool) {
	v, ok := stats[key]
	if !ok || v > maxGPUMem {
		return 0, false
	}
	return v, true
}

func ioregTemp(stats map[string]uint64) float64 {
	v, ok := stats["Temperature(C)"]
	if !ok || v == 0 || v > 150 {
		return 0
	}
	return float64(v)
}
