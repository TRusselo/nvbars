package gpu

import (
	"fmt"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/NVIDIA/go-nvml/pkg/nvml"
)

// sampleWindow is how far back to ask NVML for per-process utilization.
const sampleWindow = 3 * time.Second

// NVML collects from the NVIDIA management library on this host.
type NVML struct{ mu sync.Mutex }

// OpenNVML loads libnvidia-ml and initialises it.
func OpenNVML() (*NVML, error) {
	if r := nvml.Init(); r != nvml.SUCCESS {
		return nil, fmt.Errorf("nvml init: %s", nvml.ErrorString(r))
	}
	return &NVML{}, nil
}

// Close shuts NVML down.
func (n *NVML) Close() { nvml.Shutdown() }

// Collect reads every card. Readings a card does not support are left zero.
func (n *NVML) Collect() ([]Device, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	count, r := nvml.DeviceGetCount()
	if r != nvml.SUCCESS {
		return nil, fmt.Errorf("nvml device count: %s", nvml.ErrorString(r))
	}
	var out []Device
	for i := 0; i < count; i++ {
		h, r := nvml.DeviceGetHandleByIndex(i)
		if r != nvml.SUCCESS {
			continue // e.g. a card that fell off the bus
		}
		out = append(out, read(i, h))
	}
	return out, nil
}

func read(index int, h nvml.Device) Device {
	d := Device{Index: index, FanPct: -1}
	d.Name, _ = h.GetName()
	d.UUID, _ = h.GetUUID()
	if v, r := h.GetTemperature(nvml.TEMPERATURE_GPU); r == nvml.SUCCESS {
		d.TempC = int(v)
	}
	if v, r := h.GetPowerUsage(); r == nvml.SUCCESS {
		d.PowerW = float64(v) / 1000
	}
	if v, r := h.GetEnforcedPowerLimit(); r == nvml.SUCCESS {
		d.PowerLimitW = float64(v) / 1000
	}
	if v, r := h.GetFanSpeed(); r == nvml.SUCCESS {
		d.FanPct = int(v)
	}
	if v, r := h.GetClockInfo(nvml.CLOCK_SM); r == nvml.SUCCESS {
		d.ClockSM = int(v)
	}
	if v, r := h.GetClockInfo(nvml.CLOCK_MEM); r == nvml.SUCCESS {
		d.ClockMem = int(v)
	}
	if v, r := h.GetPerformanceState(); r == nvml.SUCCESS {
		d.PState = int(v)
	}
	if v, r := h.GetCurrentClocksThrottleReasons(); r == nvml.SUCCESS {
		d.Throttle, d.Throttled = throttle(v)
	}
	if v, r := h.GetCurrPcieLinkGeneration(); r == nvml.SUCCESS {
		d.PCIeGen = v
	}
	if v, r := h.GetCurrPcieLinkWidth(); r == nvml.SUCCESS {
		d.PCIeWidth = v
	}
	if v, r := h.GetMaxPcieLinkGeneration(); r == nvml.SUCCESS {
		d.PCIeMaxGen = v
	}
	if v, r := h.GetMaxPcieLinkWidth(); r == nvml.SUCCESS {
		d.PCIeMaxW = v
	}
	if v, r := h.GetMemoryInfo(); r == nvml.SUCCESS {
		d.MemTotal, d.MemUsed = v.Total, v.Used
	}
	if v, r := h.GetUtilizationRates(); r == nvml.SUCCESS {
		d.Util = int(v.Gpu)
	}
	if v, _, r := h.GetEncoderUtilization(); r == nvml.SUCCESS {
		d.EncUtil = int(v)
	}
	if v, _, r := h.GetDecoderUtilization(); r == nvml.SUCCESS {
		d.DecUtil = int(v)
	}
	d.Processes = processes(h)
	return d
}

func processes(h nvml.Device) []Process {
	byPID := map[uint32]*Process{}
	get := func(pid uint32) *Process {
		if byPID[pid] == nil {
			byPID[pid] = &Process{PID: pid}
		}
		return byPID[pid]
	}
	// A process doing both compute and graphics appears in both lists.
	compute, _ := h.GetComputeRunningProcesses()
	graphics, _ := h.GetGraphicsRunningProcesses()
	for _, p := range append(compute, graphics...) {
		e := get(p.Pid)
		if p.UsedGpuMemory != math.MaxUint64 { // "not available"
			e.Mem = max(e.Mem, p.UsedGpuMemory)
		}
	}
	// Returns ERROR_NOT_FOUND when nothing did any work in the window.
	since := uint64(time.Now().Add(-sampleWindow).UnixMicro())
	samples, r := h.GetProcessUtilization(since)
	if r == nvml.SUCCESS {
		latest := map[uint32]uint64{}
		for _, s := range samples {
			p := byPID[s.Pid]
			if p == nil || s.TimeStamp < latest[s.Pid] {
				continue
			}
			latest[s.Pid] = s.TimeStamp
			p.SM, p.Enc, p.Dec = pct(s.SmUtil), pct(s.EncUtil), pct(s.DecUtil)
		}
	}
	if sessions, r := h.GetEncoderSessions(); r == nvml.SUCCESS {
		for _, s := range sessions {
			if p := byPID[s.Pid]; p != nil {
				p.EncSessions++
			}
		}
	}
	out := make([]Process, 0, len(byPID))
	for _, p := range byPID {
		out = append(out, *p)
	}
	slices.SortFunc(out, func(a, b Process) int { return int(a.PID) - int(b.PID) })
	return out
}

// pct drops the garbage values NVML sometimes returns in utilization samples.
func pct(v uint32) int {
	if v > 100 {
		return 0
	}
	return int(v)
}
