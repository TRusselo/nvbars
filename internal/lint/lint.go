// Package lint flags GPU configuration that tends to cause surprises.
package lint

import (
	"fmt"
	"slices"
	"strings"

	"github.com/TRusselo/nvbars/internal/model"
)

// Check returns warnings first, then notes.
func Check(snaps []model.Snapshot, instances []model.Instance) []model.Finding {
	out := []model.Finding{}
	var notes []model.Finding
	for _, s := range snaps {
		seen := map[string]bool{}
		for _, g := range s.GPUs {
			for _, a := range g.Assigned {
				if idx, ok := strings.CutPrefix(a.Via, "index "); ok {
					out = append(out, model.Finding{Level: "warn", Subject: a.Name, Message: fmt.Sprintf(
						"is pinned to the %s on %s by index (%s). Indexes can change after a reboot or a hardware change, so pin it by UUID.", g.Name, s.Host, idx)})
				}
				if a.Via == "all" && len(s.GPUs) > 1 && !seen[a.Name] {
					seen[a.Name] = true
					notes = append(notes, model.Finding{Level: "info", Subject: a.Name, Message: fmt.Sprintf(
						"can use all GPUs, so it can land on any card on %s.", s.Host)})
				}
			}
		}
	}
	for _, in := range instances {
		for _, m := range in.Loaded {
			if m.Size == 0 || m.SizeVRAM >= m.Size {
				continue
			}
			cpu := m.Size - m.SizeVRAM
			out = append(out, model.Finding{Level: "warn", Subject: m.Name, Message: fmt.Sprintf(
				"on %s has %d%% of the model on CPU (%.1f GB), so it runs slowly.", in.Name, cpu*100/m.Size, float64(cpu)/(1<<30))})
		}
	}
	return append(out, slices.Clip(notes)...)
}
