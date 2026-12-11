// Package assign works out which GPUs a container CAN use, from its Docker settings.
package assign

import (
	"slices"
	"strconv"
	"strings"
)

// GPU identifies one card on the host.
type GPU struct {
	Index int
	UUID  string
}

// DeviceRequest mirrors Docker's HostConfig.DeviceRequests entry (--gpus / CDI).
type DeviceRequest struct {
	Driver       string
	Count        int
	DeviceIDs    []string
	Capabilities [][]string
}

// Spec is the part of a container's settings that decides GPU access.
type Spec struct {
	Runtime        string
	Env            []string
	DeviceRequests []DeviceRequest
}

// Grant says a container may use a GPU, and how that was configured:
// "all", "UUID", "index N" or "count N".
type Grant struct {
	UUID string
	Via  string
}

// Grants returns the cards the container can use, in host index order.
//
// Device requests (--gpus) win over NVIDIA_VISIBLE_DEVICES. The env var only
// has an effect under the nvidia runtime; plain runc ignores it.
func Grants(s Spec, gpus []GPU) []Grant {
	via := map[string]string{}
	requested := false
	for _, r := range s.DeviceRequests {
		cdi := r.Driver == "cdi"
		if !cdi && r.Driver != "nvidia" && !hasGPUCapability(r.Capabilities) {
			continue
		}
		switch {
		case len(r.DeviceIDs) > 0:
			for _, id := range r.DeviceIDs {
				if cdi {
					var ok bool
					if id, ok = strings.CutPrefix(id, "nvidia.com/gpu="); !ok {
						continue
					}
				}
				requested = true
				add(via, id, gpus)
			}
		case r.Count < 0:
			requested = true
			add(via, "all", gpus)
		case r.Count > 0:
			requested = true
			for i := 0; i < r.Count && i < len(gpus); i++ {
				via[gpus[i].UUID] = "count " + strconv.Itoa(r.Count)
			}
		}
	}
	if !requested && s.Runtime == "nvidia" {
		for _, e := range s.Env {
			if v, ok := strings.CutPrefix(e, "NVIDIA_VISIBLE_DEVICES="); ok {
				for _, id := range strings.Split(v, ",") {
					add(via, strings.TrimSpace(id), gpus)
				}
			}
		}
	}
	var out []Grant
	for _, g := range gpus {
		if v, ok := via[g.UUID]; ok {
			out = append(out, Grant{g.UUID, v})
		}
	}
	return out
}

// add records one device identifier ("all", an index or a UUID).
// "none", "void", "" and unknown identifiers match nothing.
func add(via map[string]string, id string, gpus []GPU) {
	for _, g := range gpus {
		switch {
		case id == "all":
			via[g.UUID] = "all"
		case strings.EqualFold(id, g.UUID):
			via[g.UUID] = "UUID"
		case id == strconv.Itoa(g.Index):
			via[g.UUID] = "index " + id
		}
	}
}

func hasGPUCapability(caps [][]string) bool {
	for _, c := range caps {
		if slices.Contains(c, "gpu") {
			return true
		}
	}
	return false
}
