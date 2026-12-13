package docker

import "testing"

func reply(total, system, mem, inactive uint64) statsReply {
	var r statsReply
	r.CPUStats.CPUUsage.Total = total
	r.CPUStats.System = system
	r.MemoryStats.Usage = mem
	r.MemoryStats.Stats = map[string]uint64{"inactive_file": inactive}
	return r
}

func TestUsage(t *testing.T) {
	u, s := usage(sample{}, reply(1000, 10_000, 500, 100))
	if u.CPU != -1 || u.Mem != 400 {
		t.Fatalf("first reading = %+v", u)
	}
	// The container used 250 of the 1000 CPU-time the whole host had.
	u, _ = usage(s, reply(1250, 11_000, 500, 600))
	if u.CPU != 25 || u.Mem != 0 {
		t.Fatalf("second reading = %+v", u)
	}
}
