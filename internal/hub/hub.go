// Package hub merges the hosts and Ollama instances into one view.
package hub

import (
	"context"
	"hash/fnv"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/TRusselo/nvbars/internal/lint"
	"github.com/TRusselo/nvbars/internal/model"
	"github.com/TRusselo/nvbars/internal/ollama"
)

// historySpan is how much history is kept in memory for sparklines.
const historySpan = time.Hour

// Source is one host's snapshot feed, local or remote.
type Source interface {
	Name() string
	Snapshot(context.Context) (model.Snapshot, error)
}

// InstanceConfig describes one Ollama server. Ollama does not say which card a
// model is on, so Container (and optionally Host) link it to one.
type InstanceConfig struct {
	Name      string `yaml:"name"`
	URL       string `yaml:"url"`
	Container string `yaml:"container"`
	Host      string `yaml:"host"`
}

// Host is the reachability of one agent.
type Host struct {
	Name     string   `json:"name"`
	OK       bool     `json:"ok"`
	Error    string   `json:"error,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

// Card is a GPU and the host it is in.
type Card struct {
	Host string `json:"host"`
	model.GPU
}

// Pull is a model download in progress, or the last one that failed.
type Pull struct {
	Instance string `json:"instance"`
	Model    string `json:"model"`
	Status   string `json:"status"`
	Percent  int    `json:"percent"`
	Done     bool   `json:"done"`
	Error    string `json:"error,omitempty"`
}

// State is everything the UI shows.
type State struct {
	Time      time.Time         `json:"time"`
	Hosts     []Host            `json:"hosts"`
	GPUs      []Card            `json:"gpus"`
	Instances []model.Instance  `json:"instances"`
	Colors    map[string]string `json:"colors"`
	Lint      []model.Finding   `json:"lint"`
	Pulls     []Pull            `json:"pulls"`
}

// Point is one history sample.
type Point struct {
	T    int64  `json:"t"` // unix seconds
	Util int    `json:"util"`
	Mem  uint64 `json:"mem"`
	Enc  int    `json:"enc"`
	Dec  int    `json:"dec"`
}

// Hub polls sources and holds the latest state.
type Hub struct {
	sources   []Source
	instances []InstanceConfig
	interval  time.Duration

	mu      sync.RWMutex
	state   State
	history map[string][]Point // by GPU UUID
	colors  map[string]string
	pulls   map[string]Pull // by instance + model
}

// New returns a hub that has not polled yet.
func New(sources []Source, instances []InstanceConfig, interval time.Duration) *Hub {
	return &Hub{
		sources:   sources,
		instances: instances,
		interval:  interval,
		state:     State{Hosts: []Host{}, GPUs: []Card{}, Instances: []model.Instance{}, Lint: []model.Finding{}},
		history:   map[string][]Point{},
		colors:    map[string]string{model.HostName: "#8a93a6"},
		pulls:     map[string]Pull{},
	}
}

// Run polls until ctx is cancelled.
func (h *Hub) Run(ctx context.Context) {
	t := time.NewTicker(h.interval)
	defer t.Stop()
	for {
		h.Poll(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Poll refreshes the state once. An unreachable host or instance is reported,
// not fatal.
func (h *Hub) Poll(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	hosts := make([]Host, len(h.sources))
	snaps := make([]model.Snapshot, len(h.sources))
	instances := make([]model.Instance, len(h.instances))
	var wg sync.WaitGroup
	for i, s := range h.sources {
		wg.Go(func() {
			snap, err := s.Snapshot(ctx)
			hosts[i] = Host{Name: s.Name(), OK: err == nil, Warnings: snap.Warnings}
			if err != nil {
				hosts[i].Error = err.Error()
				return
			}
			snaps[i] = snap
		})
	}
	for i, cfg := range h.instances {
		wg.Go(func() { instances[i] = query(ctx, cfg) })
	}
	wg.Wait()

	cards := []Card{}
	live := []model.Snapshot{}
	for i, s := range snaps {
		if !hosts[i].OK {
			continue
		}
		live = append(live, s)
		for _, g := range s.GPUs {
			cards = append(cards, Card{Host: s.Host, GPU: g})
		}
	}
	for i := range instances {
		instances[i].GPU, instances[i].Host = locate(h.instances[i], cards)
	}

	now := time.Now()
	h.mu.Lock()
	defer h.mu.Unlock()
	keep := int(historySpan / h.interval)
	for _, c := range cards {
		p := append(h.history[c.UUID], Point{T: now.Unix(), Util: c.Util, Mem: c.MemUsed, Enc: c.EncUtil, Dec: c.DecUtil})
		if len(p) > keep {
			p = p[len(p)-keep:]
		}
		h.history[c.UUID] = p
	}
	h.paint(cards, instances)
	h.state = State{
		Time:      now,
		Hosts:     hosts,
		GPUs:      cards,
		Instances: instances,
		Lint:      lint.Check(live, instances),
	}
}

func query(ctx context.Context, cfg InstanceConfig) model.Instance {
	in := model.Instance{Name: cfg.Name, Container: cfg.Container, Loaded: []ollama.Model{}, Downloaded: []ollama.Model{}}
	c := ollama.New(cfg.URL)
	loaded, err := c.Loaded(ctx)
	if err != nil {
		// The message may include the URL, which anonymous viewers need not see.
		in.Error = "unreachable"
		return in
	}
	downloaded, err := c.Downloaded(ctx)
	if err != nil {
		in.Error = "unreachable"
		return in
	}
	in.OK = true
	in.Loaded = append(in.Loaded, loaded...)
	in.Downloaded = append(in.Downloaded, downloaded...)
	return in
}

// locate finds the card an instance runs on: one its container is using, else
// the first it is allowed on. With only a host configured, a single-GPU host
// is unambiguous.
func locate(cfg InstanceConfig, cards []Card) (uuid, host string) {
	match := func(c Card) bool { return cfg.Host == "" || c.Host == cfg.Host }
	if cfg.Container == "" {
		var found []Card
		for _, c := range cards {
			if cfg.Host != "" && match(c) {
				found = append(found, c)
			}
		}
		if len(found) == 1 {
			return found[0].UUID, found[0].Host
		}
		return "", cfg.Host
	}
	for _, c := range cards {
		if match(c) && slices.ContainsFunc(c.Workloads, func(w model.Workload) bool { return w.Name == cfg.Container }) {
			return c.UUID, c.Host
		}
	}
	for _, c := range cards {
		if match(c) && slices.ContainsFunc(c.Assigned, func(a model.Assigned) bool { return a.Name == cfg.Container }) {
			return c.UUID, c.Host
		}
	}
	return "", cfg.Host
}

var palette = []string{
	"#f5b841", "#f28fb8", "#6fd3d0", "#e5604d", "#f09a85", "#4cc38a",
	"#4c9ffe", "#b07cf7", "#c6d65c", "#ff8f3f", "#8fd3ff", "#d98ce8",
	"#7bd88f", "#ffd27a", "#9fa8ff", "#5fc4a8",
}

// paint gives each container a colour that stays the same on every card and
// host. The name's hash picks it; clashes move to the next free colour.
// Callers hold h.mu.
func (h *Hub) paint(cards []Card, instances []model.Instance) {
	var names []string
	for _, c := range cards {
		for _, a := range c.Assigned {
			names = append(names, a.Name)
		}
	}
	for _, in := range instances {
		names = append(names, cmpName(in))
	}
	slices.Sort(names)
	used := map[string]bool{}
	for _, c := range h.colors {
		used[c] = true
	}
	for _, n := range slices.Compact(names) {
		if h.colors[n] != "" {
			continue
		}
		f := fnv.New32a()
		f.Write([]byte(n))
		start := int(f.Sum32() % uint32(len(palette)))
		pick := palette[start]
		for i := range palette {
			if c := palette[(start+i)%len(palette)]; !used[c] {
				pick = c
				break
			}
		}
		h.colors[n], used[pick] = pick, true
	}
}

// cmpName is the name an instance is coloured by.
func cmpName(in model.Instance) string {
	if in.Container != "" {
		return in.Container
	}
	return in.Name
}

// State returns the latest state.
func (h *Hub) State() State {
	h.mu.RLock()
	defer h.mu.RUnlock()
	s := h.state
	s.Colors = maps.Clone(h.colors)
	s.Pulls = slices.SortedFunc(maps.Values(h.pulls), func(a, b Pull) int {
		if a.Instance+a.Model < b.Instance+b.Model {
			return -1
		}
		return 1
	})
	if s.Pulls == nil {
		s.Pulls = []Pull{}
	}
	return s
}

// History returns a card's samples, thinned to at most n points.
func (h *Hub) History(uuid string, n int) []Point {
	h.mu.RLock()
	defer h.mu.RUnlock()
	p := h.history[uuid]
	if len(p) <= n || n <= 0 {
		return append([]Point{}, p...)
	}
	out := make([]Point, n)
	for i := range out {
		out[i] = p[(i+1)*len(p)/n-1]
	}
	return out
}

func (h *Hub) instance(name string) (InstanceConfig, bool) {
	i := slices.IndexFunc(h.instances, func(c InstanceConfig) bool { return c.Name == name })
	if i < 0 {
		return InstanceConfig{}, false
	}
	return h.instances[i], true
}

// startPull downloads a model in the background. It reports false if that
// download is already running.
func (h *Hub) startPull(cfg InstanceConfig, name string, done func(error)) bool {
	key := cfg.Name + "\x00" + name
	h.mu.Lock()
	if p, ok := h.pulls[key]; ok && !p.Done {
		h.mu.Unlock()
		return false
	}
	h.pulls[key] = Pull{Instance: cfg.Name, Model: name, Status: "starting"}
	h.mu.Unlock()

	set := func(p Pull) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.pulls[key] = p
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Hour)
		defer cancel()
		err := ollama.New(cfg.URL).Pull(ctx, name, func(p ollama.Progress) {
			set(Pull{Instance: cfg.Name, Model: name, Status: p.Status, Percent: p.Percent()})
		})
		end := Pull{Instance: cfg.Name, Model: name, Status: "done", Percent: 100, Done: true}
		if err != nil {
			end.Status, end.Percent, end.Error = "failed", 0, err.Error()
		}
		set(end)
		done(err)
		// Successful pulls show up in the model list; drop the progress row.
		if err == nil {
			time.AfterFunc(10*time.Second, func() {
				h.mu.Lock()
				defer h.mu.Unlock()
				if h.pulls[key].Done {
					delete(h.pulls, key)
				}
			})
		}
	}()
	return true
}
