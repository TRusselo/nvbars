// Package agent turns raw GPU and Docker data into a per-container view.
package agent

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/TRusselo/nvbars/internal/assign"
	"github.com/TRusselo/nvbars/internal/docker"
	"github.com/TRusselo/nvbars/internal/gpu"
	"github.com/TRusselo/nvbars/internal/model"
	"github.com/TRusselo/nvbars/internal/unraid"
)

const dockerTimeout = 5 * time.Second

// ContainerLister lists the containers on this host.
type ContainerLister interface {
	Containers(context.Context) ([]docker.Container, error)
}

// PIDResolver maps a PID to a container ID, or "" for host processes.
type PIDResolver interface {
	Lookup(pid uint32) string
}

// UsageSource reports per-container CPU and memory (optional).
type UsageSource interface {
	Usage() map[string]docker.Usage
}

// SystemSource reports host CPU and memory (optional).
type SystemSource interface {
	Read() (model.System, error)
}

// Agent reports on one host.
type Agent struct {
	Host   string
	GPUs   gpu.Collector
	Docker ContainerLister
	Procs  PIDResolver
	Usage  UsageSource  // optional
	System SystemSource // optional
	Unraid *unraid.Info // optional: template links and update checks
}

// Snapshot reads the cards and attributes their use to containers.
// If Docker is unreachable the cards are still reported, with a warning.
func (a *Agent) Snapshot(ctx context.Context) (model.Snapshot, error) {
	s := model.Snapshot{Host: a.Host, Time: time.Now()}
	devices, err := a.GPUs.Collect()
	if err != nil {
		return s, err
	}
	// A stalled Docker daemon must not hold up the GPU readings.
	dctx, cancel := context.WithTimeout(ctx, dockerTimeout)
	defer cancel()
	containers, err := a.Docker.Containers(dctx)
	switch {
	case err != nil && len(containers) > 0:
		s.Warnings = append(s.Warnings, "Docker is not responding, showing the last known containers: "+err.Error())
	case err != nil:
		s.Warnings = append(s.Warnings, "Docker unavailable: "+err.Error())
	}
	byID := map[string]docker.Container{}
	for _, c := range containers {
		byID[c.ID] = c
	}
	refs := make([]assign.GPU, len(devices))
	for i, d := range devices {
		refs[i] = assign.GPU{Index: d.Index, UUID: d.UUID}
	}
	grants := map[string][]model.Assigned{} // GPU UUID -> containers allowed
	for _, c := range containers {
		if c.Self {
			continue
		}
		spec := assign.Spec{Runtime: c.Runtime, Env: c.Env, DeviceRequests: c.DeviceRequests}
		for _, g := range assign.Grants(spec, refs) {
			grants[g.UUID] = append(grants[g.UUID], model.Assigned{Name: c.Name, Via: g.Via, Icon: c.Icon, Image: c.Image, Running: c.Running, Links: a.links(c)})
		}
	}
	for _, d := range devices {
		s.GPUs = append(s.GPUs, a.card(d, byID, grants[d.UUID]))
	}
	a.addUsage(&s, containers)
	return s, nil
}

func (a *Agent) links(c docker.Container) model.Links {
	return model.Links{WebUI: c.WebUI, Template: a.Unraid.Template(c.Name, c.Managed), Update: a.Unraid.Update(c.Image)}
}

// addUsage fills in host and per-container CPU and memory when available.
func (a *Agent) addUsage(s *model.Snapshot, containers []docker.Container) {
	if a.System != nil {
		if sys, err := a.System.Read(); err == nil {
			s.System = &sys
		}
	}
	if a.Usage == nil {
		return
	}
	use := a.Usage.Usage()
	for _, c := range containers {
		if !c.Running || c.Self {
			continue
		}
		u, ok := use[c.ID]
		cu := model.ContainerUse{Name: c.Name, Image: c.Image, Icon: c.Icon, Links: a.links(c), CPU: -1}
		if ok {
			cu.CPU, cu.Mem = u.CPU, u.Mem
		}
		s.Containers = append(s.Containers, cu)
	}
	slices.SortFunc(s.Containers, func(x, y model.ContainerUse) int { return cmp.Compare(x.Name, y.Name) })
}

func (a *Agent) card(d gpu.Device, byID map[string]docker.Container, allowed []model.Assigned) model.GPU {
	g := model.GPU{Device: d, Workloads: []model.Workload{}, Assigned: []model.Assigned{}}
	work := map[string]*model.Workload{}
	var owned uint64
	for _, p := range d.Processes {
		name := model.HostName
		if id := a.Procs.Lookup(p.PID); id != "" {
			if c, ok := byID[id]; ok {
				name = c.Name
			} else {
				name = id[:min(12, len(id))]
			}
		}
		w := work[name]
		if w == nil {
			w = &model.Workload{Name: name}
			work[name] = w
		}
		owned += p.Mem
		w.Mem += p.Mem
		w.SM = min(100, w.SM+p.SM)
		w.Enc = min(100, w.Enc+p.Enc)
		w.Dec = min(100, w.Dec+p.Dec)
		w.Sessions += p.EncSessions
		w.Procs++
	}
	if d.MemUsed > owned {
		g.Overhead = d.MemUsed - owned
	}
	for _, w := range work {
		g.Workloads = append(g.Workloads, *w)
	}
	slices.SortFunc(g.Workloads, func(x, y model.Workload) int { return cmp.Compare(x.Name, y.Name) })

	listed := map[string]bool{}
	for _, as := range allowed {
		as.Active = as.Running && work[as.Name] != nil
		listed[as.Name] = true
		g.Assigned = append(g.Assigned, as)
	}
	slices.SortFunc(g.Assigned, func(x, y model.Assigned) int { return cmp.Compare(x.Name, y.Name) })
	// Anything using the card without a grant we recognise still gets a chip.
	for _, w := range g.Workloads {
		if listed[w.Name] {
			continue
		}
		via := "unlisted"
		if w.Name == model.HostName {
			via = "host"
		}
		g.Assigned = append(g.Assigned, model.Assigned{Name: w.Name, Via: via, Running: true, Active: true})
	}
	return g
}
