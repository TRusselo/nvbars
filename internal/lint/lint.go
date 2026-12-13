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
				if !a.Running {
					continue // a stopped container is not a problem until it starts
				}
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
	out = append(out, unconfigured(snaps, instances)...)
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

// unconfigured flags running Ollama containers that nvbars is not watching.
func unconfigured(snaps []model.Snapshot, instances []model.Instance) []model.Finding {
	var out []model.Finding
	for _, s := range snaps {
		// An instance without a container name could be any container, so
		// we cannot say that something is missing on that host.
		covered := map[string]bool{}
		vague := false
		for _, in := range instances {
			if in.Host != "" && in.Host != s.Host {
				continue
			}
			if in.Container == "" {
				vague = true
			}
			covered[in.Container] = true
		}
		if vague {
			continue
		}
		for _, c := range s.Containers {
			if looksLikeOllama(c) && !covered[c.Name] {
				out = append(out, model.Finding{Level: "warn", Subject: c.Name, Message: fmt.Sprintf(
					"on %s looks like an Ollama server, but nvbars is not watching it, so its models are not shown. Add it under Settings.", s.Host)})
			}
		}
	}
	return out
}

func looksLikeOllama(c model.ContainerUse) bool {
	img := strings.ToLower(c.Image)
	if img == "" {
		return strings.ToLower(c.Name) == "ollama"
	}
	if i := strings.LastIndex(img, "/"); i >= 0 {
		img = img[i+1:]
	}
	img, _, _ = strings.Cut(img, ":")
	return img == "ollama"
}
