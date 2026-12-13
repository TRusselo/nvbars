// Package sysinfo reads host CPU and memory figures from /proc.
package sysinfo

import (
	"bufio"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/TRusselo/nvbars/internal/model"
)

// Reader samples /proc. CPU percent needs two readings, so the first call
// reports -1.
type Reader struct {
	Root string // "/proc" unless testing

	mu        sync.Mutex
	prevTotal uint64
	prevIdle  uint64
	havePrev  bool
}

// New reads from /proc.
func New() *Reader { return &Reader{Root: "/proc"} }

// Read returns the current system figures.
func (r *Reader) Read() (model.System, error) {
	s := model.System{CPU: -1, Cores: runtime.NumCPU()}
	total, idle, cores, err := readStat(filepath.Join(r.Root, "stat"))
	if err != nil {
		return s, err
	}
	if cores > 0 {
		s.Cores = cores
	}
	r.mu.Lock()
	if r.havePrev && total > r.prevTotal {
		dt := float64(total - r.prevTotal)
		di := float64(idle - r.prevIdle)
		s.CPU = clamp((dt - di) / dt * 100)
	}
	r.prevTotal, r.prevIdle, r.havePrev = total, idle, true
	r.mu.Unlock()

	if b, err := os.ReadFile(filepath.Join(r.Root, "loadavg")); err == nil {
		if f := strings.Fields(string(b)); len(f) > 0 {
			s.Load1, _ = strconv.ParseFloat(f[0], 64)
		}
	}
	mem, err := readMeminfo(filepath.Join(r.Root, "meminfo"))
	if err != nil {
		return s, err
	}
	s.MemTotal = mem["MemTotal"]
	avail, ok := mem["MemAvailable"]
	if !ok {
		avail = mem["MemFree"] + mem["Buffers"] + mem["Cached"]
	}
	if s.MemTotal > avail {
		s.MemUsed = s.MemTotal - avail
	}
	s.SwapTotal = mem["SwapTotal"]
	if s.SwapTotal > mem["SwapFree"] {
		s.SwapUsed = s.SwapTotal - mem["SwapFree"]
	}
	return s, nil
}

func clamp(v float64) float64 { return max(0, min(100, v)) }

// readStat returns total and idle jiffies of the aggregate cpu line and the
// number of per-cpu lines.
func readStat(path string) (total, idle uint64, cores int, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, 0, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 5 || !strings.HasPrefix(f[0], "cpu") {
			continue
		}
		if f[0] != "cpu" {
			cores++
			continue
		}
		var vals []uint64
		for _, x := range f[1:] {
			v, _ := strconv.ParseUint(x, 10, 64)
			vals = append(vals, v)
		}
		// user nice system idle iowait irq softirq steal [guest guest_nice]
		// guest time is already inside user/nice, so only the first 8 count.
		for i, v := range vals {
			if i < 8 {
				total += v
			}
		}
		idle = vals[3]
		if len(vals) > 4 {
			idle += vals[4]
		}
	}
	return total, idle, cores, sc.Err()
}

// readMeminfo returns /proc/meminfo values in bytes.
func readMeminfo(path string) (map[string]uint64, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out := map[string]uint64{}
	for _, line := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		f := strings.Fields(v)
		if len(f) == 0 {
			continue
		}
		n, err := strconv.ParseUint(f[0], 10, 64)
		if err != nil {
			continue
		}
		if len(f) > 1 && strings.EqualFold(f[1], "kB") {
			n *= 1024
		}
		out[k] = n
	}
	return out, nil
}
