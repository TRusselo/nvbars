// Package gpu reads the state of the NVIDIA cards on this host.
package gpu

// Process is one process's use of one card.
type Process struct {
	PID         uint32
	Mem         uint64 // bytes
	SM          int    // percent
	Enc         int    // percent
	Dec         int    // percent
	EncSessions int
}

// Device is a snapshot of one card.
type Device struct {
	Index       int     `json:"index"`
	UUID        string  `json:"uuid"`
	Name        string  `json:"name"`
	TempC       int     `json:"tempC"`
	PowerW      float64 `json:"powerW"`
	PowerLimitW float64 `json:"powerLimitW"`
	FanPct      int     `json:"fanPct"` // -1 if the card has no fan reading
	ClockSM     int     `json:"clockSmMHz"`
	ClockMem    int     `json:"clockMemMHz"`
	PState      int     `json:"pstate"`
	Throttle    string  `json:"throttle"`  // "none", "idle", "power cap", ...
	Throttled   bool    `json:"throttled"` // true when performance is being limited
	PCIeGen     int     `json:"pcieGen"`
	PCIeWidth   int     `json:"pcieWidth"`
	PCIeMaxGen  int     `json:"pcieMaxGen"`
	PCIeMaxW    int     `json:"pcieMaxWidth"`
	MemTotal    uint64  `json:"memTotal"`
	MemUsed     uint64  `json:"memUsed"`
	Util        int     `json:"util"`
	EncUtil     int     `json:"encUtil"`
	DecUtil     int     `json:"decUtil"`

	Processes []Process `json:"-"`
}

// Collector returns the current state of every card.
type Collector interface {
	Collect() ([]Device, error)
}

// Clock throttle reason bits, from nvml.h.
const (
	reasonIdle       = 0x01
	reasonSwPowerCap = 0x04
	reasonHwSlowdown = 0x08
	reasonSwThermal  = 0x20
	reasonHwThermal  = 0x40
	reasonHwPowerBrk = 0x80
)

// throttle names the most important reason clocks are held down.
func throttle(bits uint64) (string, bool) {
	switch {
	case bits&(reasonSwThermal|reasonHwThermal) != 0:
		return "thermal", true
	case bits&reasonHwPowerBrk != 0:
		return "power brake", true
	case bits&reasonHwSlowdown != 0:
		return "hw slowdown", true
	case bits&reasonSwPowerCap != 0:
		return "power cap", true
	case bits&reasonIdle != 0:
		return "idle", false
	}
	return "none", false
}
