package docker

import (
	"context"
	"sync"
	"time"
)

// Usage is one container's share of the host.
type Usage struct {
	CPU float64 // percent of all cores, 0-100; -1 until two readings exist
	Mem uint64  // bytes, without file cache
}

// statsReply is the part of GET /containers/{id}/stats that nvbars reads.
type statsReply struct {
	CPUStats struct {
		CPUUsage struct {
			Total uint64 `json:"total_usage"`
		} `json:"cpu_usage"`
		System uint64 `json:"system_cpu_usage"`
	} `json:"cpu_stats"`
	MemoryStats struct {
		Usage uint64            `json:"usage"`
		Stats map[string]uint64 `json:"stats"`
	} `json:"memory_stats"`
}

// sample is the counters of one reading, kept to work out the next rate.
type sample struct{ total, system uint64 }

// usage turns a reading into a Usage, given the previous reading of the same
// container (the zero sample means there was none).
func usage(prev sample, r statsReply) (Usage, sample) {
	cur := sample{r.CPUStats.CPUUsage.Total, r.CPUStats.System}
	u := Usage{CPU: -1}
	if prev.system != 0 && cur.system > prev.system && cur.total >= prev.total {
		u.CPU = float64(cur.total-prev.total) / float64(cur.system-prev.system) * 100
	}
	// What `docker stats` shows: usage minus inactive file cache.
	cache := r.MemoryStats.Stats["inactive_file"]
	if cache == 0 {
		cache = r.MemoryStats.Stats["total_inactive_file"]
	}
	if r.MemoryStats.Usage > cache {
		u.Mem = r.MemoryStats.Usage - cache
	}
	return u, cur
}

// StatsPoller reads CPU and memory of running containers in the background.
// Reading them is slower than listing containers, so it runs on its own timer
// and the agent only picks up the latest result.
type StatsPoller struct {
	c     *Client
	every time.Duration

	mu     sync.Mutex
	latest map[string]Usage // by container ID
	prev   map[string]sample
}

// NewStatsPoller returns a poller that has not started.
func (c *Client) NewStatsPoller(every time.Duration) *StatsPoller {
	return &StatsPoller{c: c, every: every, latest: map[string]Usage{}, prev: map[string]sample{}}
}

// Run polls until ctx is cancelled.
func (p *StatsPoller) Run(ctx context.Context) {
	t := time.NewTicker(p.every)
	defer t.Stop()
	for {
		p.poll(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Usage returns the latest readings by container ID. The map is a copy.
func (p *StatsPoller) Usage() map[string]Usage {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make(map[string]Usage, len(p.latest))
	for k, v := range p.latest {
		out[k] = v
	}
	return out
}

const statsWorkers = 6

func (p *StatsPoller) poll(ctx context.Context) {
	cs, _ := p.c.Containers(ctx)
	var ids []string
	for _, c := range cs {
		if c.Running {
			ids = append(ids, c.ID)
		}
	}
	type result struct {
		id string
		r  statsReply
	}
	jobs := make(chan string)
	results := make(chan result)
	var wg sync.WaitGroup
	for range statsWorkers {
		wg.Go(func() {
			for id := range jobs {
				cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
				var r statsReply
				err := p.c.get(cctx, "/containers/"+id+"/stats?stream=false&one-shot=true", &r)
				cancel()
				if err == nil {
					results <- result{id, r}
				}
			}
		})
	}
	go func() {
		for _, id := range ids {
			jobs <- id
		}
		close(jobs)
		wg.Wait()
		close(results)
	}()
	latest := make(map[string]Usage, len(ids))
	prev := make(map[string]sample, len(ids))
	p.mu.Lock()
	old := p.prev
	p.mu.Unlock()
	for res := range results {
		u, cur := usage(old[res.id], res.r)
		latest[res.id], prev[res.id] = u, cur
	}
	p.mu.Lock()
	p.latest, p.prev = latest, prev
	p.mu.Unlock()
}
