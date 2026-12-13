// Package hub merges the hosts and Ollama instances into one view.
package hub

import (
	"cmp"
	"context"
	"fmt"
	"hash/fnv"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/TRusselo/nvbars/internal/events"
	"github.com/TRusselo/nvbars/internal/lint"
	"github.com/TRusselo/nvbars/internal/model"
	"github.com/TRusselo/nvbars/internal/ollama"
	"github.com/TRusselo/nvbars/internal/settings"
)

// Source is one host's snapshot feed, local or remote.
type Source interface {
	Name() string
	Snapshot(context.Context) (model.Snapshot, error)
}

// InstanceConfig describes one Ollama server. Ollama does not say which card a
// model is on, so Container (and optionally Host) link it to one.
type InstanceConfig struct {
	Name      string `yaml:"name" json:"name"`
	URL       string `yaml:"url" json:"url"`
	Container string `yaml:"container" json:"container"`
	Host      string `yaml:"host" json:"host"`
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

// Spill is a model that did not fit in video memory, so part of it sits in
// the host's RAM and runs on the CPU.
type Spill struct {
	Instance  string `json:"instance"`
	Container string `json:"container,omitempty"`
	Model     string `json:"model"`
	Bytes     uint64 `json:"bytes"` // the part outside video memory
	Size      uint64 `json:"size"`
	// Why, as far as nvbars can tell. Fits is true when the card has room now,
	// so reloading would put the whole model on the GPU.
	Reason string         `json:"reason,omitempty"`
	Fits   bool           `json:"fits"`
	Now    []events.Other `json:"now,omitempty"`  // what holds the card's memory now, besides this server
	Then   []SpillThen    `json:"then,omitempty"` // what held it when this model loaded
}

// SpillThen is something that shared the card when the model loaded.
type SpillThen struct {
	Name string `json:"name"`
	Mem  uint64 `json:"mem"`
	Gone bool   `json:"gone"` // no longer holding memory on the card
}

// HostSystem is a host's CPU and memory, and what the containers on it use.
type HostSystem struct {
	Host string `json:"host"`
	model.System
	Containers []model.ContainerUse `json:"containers"`
	Spill      []Spill              `json:"spill"`
}

// State is everything the UI shows.
type State struct {
	Time      time.Time         `json:"time"`
	Interval  float64           `json:"interval"` // seconds between polls
	Hosts     []Host            `json:"hosts"`
	GPUs      []Card            `json:"gpus"`
	Systems   []HostSystem      `json:"systems"`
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

// instState is what the last poll saw of one Ollama server.
type instState struct {
	ok     bool
	loaded map[string]ollama.Model
}

type note struct {
	action string
	at     time.Time
}

// Hub polls sources and holds the latest state.
type Hub struct {
	sources  []Source
	static   []InstanceConfig // from the container's configuration
	interval time.Duration
	prefs    *settings.Store
	events   *events.Log

	mu          sync.RWMutex
	state       State
	live        []model.Snapshot // the last snapshot of each reachable host
	autoAllowed bool
	autoAudit   func(instance, model, result string)
	auto        map[string]*autoState
	colours     map[string]string  // automatic colours of GPU containers, from the last poll
	history     map[string][]Point // by GPU UUID
	pulls       map[string]Pull    // by instance + model
	prev        map[string]instState
	notes       map[string]note // instance + model -> what nvbars just did
	lastPrune   time.Time
}

// New returns a hub that has not polled yet. Settings and events are kept in
// memory unless UseStores is called.
func New(sources []Source, instances []InstanceConfig, interval time.Duration) *Hub {
	prefs, _ := settings.Open("")
	ev, _ := events.Open("")
	return &Hub{
		sources:  sources,
		static:   instances,
		interval: interval,
		prefs:    prefs,
		events:   ev,
		state:    State{Hosts: []Host{}, GPUs: []Card{}, Systems: []HostSystem{}, Instances: []model.Instance{}, Lint: []model.Finding{}},
		history:  map[string][]Point{},
		pulls:    map[string]Pull{},
		prev:     map[string]instState{},
		notes:    map[string]note{},
		auto:     map[string]*autoState{},
	}
}

// UseStores replaces the in-memory settings and event log with durable ones.
func (h *Hub) UseStores(p *settings.Store, e *events.Log) {
	h.prefs, h.events = p, e
}

// Settings returns the store behind the settings page.
func (h *Hub) Settings() *settings.Store { return h.prefs }

// Events returns the event log.
func (h *Hub) Events() *events.Log { return h.events }

// configs lists every Ollama server: those from the configuration first, then
// those added in the UI. A name in the configuration wins.
func (h *Hub) configs() []InstanceConfig {
	out := slices.Clone(h.static)
	for _, e := range h.prefs.Get().Ollama {
		if slices.ContainsFunc(out, func(c InstanceConfig) bool { return c.Name == e.Name }) {
			continue
		}
		out = append(out, InstanceConfig{Name: e.Name, URL: e.URL, Container: e.Container, Host: e.Host})
	}
	return out
}

func (h *Hub) sourceOf(name string) string {
	if slices.ContainsFunc(h.static, func(c InstanceConfig) bool { return c.Name == name }) {
		return "env"
	}
	return "settings"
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
	cfgs := h.configs()
	hosts := make([]Host, len(h.sources))
	snaps := make([]model.Snapshot, len(h.sources))
	instances := make([]model.Instance, len(cfgs))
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
	for i, cfg := range cfgs {
		wg.Go(func() { instances[i] = query(ctx, cfg) })
	}
	wg.Wait()

	cards := []Card{}
	live := []model.Snapshot{}
	var systems []HostSystem
	for i, s := range snaps {
		if !hosts[i].OK {
			continue
		}
		live = append(live, s)
		for _, g := range s.GPUs {
			cards = append(cards, Card{Host: s.Host, GPU: g})
		}
		if s.System != nil || len(s.Containers) > 0 {
			hs := HostSystem{Host: s.Host, Containers: s.Containers, Spill: []Spill{}}
			if s.System != nil {
				hs.System = *s.System
			} else {
				hs.System.CPU = -1
			}
			if hs.Containers == nil {
				hs.Containers = []model.ContainerUse{}
			}
			systems = append(systems, hs)
		}
	}
	for i := range instances {
		instances[i].GPU, instances[i].Host = locate(cfgs[i], cards)
		instances[i].Source = h.sourceOf(cfgs[i].Name)
	}
	spills := h.addSpill(systems, instances, cards)

	now := time.Now()
	prefs := h.prefs.Get()
	h.mu.Lock()
	defer h.mu.Unlock()
	keep := max(1, int(time.Duration(prefs.HistoryMinutes)*time.Minute/h.interval))
	for _, c := range cards {
		p := append(h.history[c.UUID], Point{T: now.Unix(), Util: c.Util, Mem: c.MemUsed, Enc: c.EncUtil, Dec: c.DecUtil})
		if len(p) > keep {
			p = slices.Clone(p[len(p)-keep:])
		}
		h.history[c.UUID] = p
	}
	h.record(now, instances, cards)
	h.autoReload(now, spills)
	if now.Sub(h.lastPrune) > time.Hour {
		h.lastPrune = now
		h.events.Prune(time.Duration(prefs.EventDays) * 24 * time.Hour)
	}
	h.colours = colourFor(cards, instances, prefs.Colors)
	h.live = live
	h.state = State{
		Time:      now,
		Interval:  h.interval.Seconds(),
		Hosts:     hosts,
		GPUs:      cards,
		Systems:   systems,
		Instances: instances,
		Lint:      lint.Check(live, instances),
	}
}

// spillAt is a spilled model with what the auto-reload needs to decide.
type spillAt struct {
	Spill
	Free     uint64
	CardUtil int
	Expires  time.Time
}

// othersOn lists what holds video memory on a card besides the Ollama server
// itself (its container), and besides model (the one being asked about): the
// other containers, and the other models loaded in the same server.
func othersOn(c Card, in model.Instance, except string) []events.Other {
	var out []events.Other
	for _, w := range c.Workloads {
		if w.Mem > 0 && w.Name != in.Container {
			out = append(out, events.Other{Name: w.Name, Mem: w.Mem})
		}
	}
	for _, m := range in.Loaded {
		if m.Name != except && m.SizeVRAM > 0 {
			out = append(out, events.Other{Name: m.Name, Mem: m.SizeVRAM})
		}
	}
	slices.SortFunc(out, func(a, b events.Other) int { return cmp.Or(cmpDesc(a.Mem, b.Mem), strings.Compare(a.Name, b.Name)) })
	return out
}

func cmpDesc(a, b uint64) int {
	switch {
	case a > b:
		return -1
	case a < b:
		return 1
	}
	return 0
}

// addSpill notes which loaded models sit partly in RAM, per host, and why:
// too big for the card, still blocked by something else, or blocked when it
// loaded by something that has since gone.
func (h *Hub) addSpill(systems []HostSystem, instances []model.Instance, cards []Card) []spillAt {
	var found []spillAt
	loads := h.events.List(0) // newest first
	for _, in := range instances {
		var card *Card
		for i := range cards {
			if cards[i].UUID == in.GPU {
				card = &cards[i]
			}
		}
		for _, m := range in.Loaded {
			if m.Size == 0 || m.SizeVRAM >= m.Size {
				continue
			}
			sp := Spill{Instance: in.Name, Container: in.Container, Model: m.Name, Bytes: m.Size - m.SizeVRAM, Size: m.Size}
			if card != nil {
				sp.Now = othersOn(*card, in, m.Name)
				usable := card.MemTotal - min(card.MemTotal, card.Overhead)
				free := card.MemTotal - min(card.MemTotal, card.MemUsed)
				var then []events.Other
				for _, e := range loads {
					if e.Kind == events.Loaded && e.Instance == in.Name && e.Model == m.Name {
						then = e.Others
						break
					}
				}
				for _, o := range then {
					gone := !slices.ContainsFunc(sp.Now, func(n events.Other) bool { return n.Name == o.Name })
					sp.Then = append(sp.Then, SpillThen{Name: o.Name, Mem: o.Mem, Gone: gone})
				}
				switch {
				case m.Size > usable:
					sp.Reason = fmt.Sprintf("The model (%s) is bigger than this card can hold (%s usable), so it can never fit fully.", gbText(m.Size), gbText(usable))
				case free >= sp.Bytes:
					sp.Fits = true
					sp.Reason = fmt.Sprintf("There is room now (%s free on the card). Unload it and load it again to put all of it on the GPU.", gbText(free))
				default:
					sp.Reason = fmt.Sprintf("Still blocked: only %s is free on the card and it needs %s more.", gbText(free), gbText(sp.Bytes))
				}
			}
			for i := range systems {
				if systems[i].Host == in.Host || (in.Host == "" && len(systems) == 1) {
					systems[i].Spill = append(systems[i].Spill, sp)
				}
			}
			if card != nil {
				found = append(found, spillAt{Spill: sp, Free: card.MemTotal - min(card.MemTotal, card.MemUsed), CardUtil: card.Util, Expires: m.ExpiresAt})
			}
		}
	}
	return found
}

func gbText(b uint64) string { return fmt.Sprintf("%.1f GB", float64(b)/(1<<30)) }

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

// noteAction remembers that nvbars is about to load or unload a model, so the
// event that follows can say so.
func (h *Hub) noteAction(instance, model, action string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.notes[instance+"\x00"+model] = note{action: action, at: time.Now()}
}

// takeNote returns and forgets a recent note. Callers hold h.mu.
func (h *Hub) takeNote(instance, model string) (string, bool) {
	k := instance + "\x00" + model
	n, ok := h.notes[k]
	delete(h.notes, k)
	if !ok || time.Since(n.at) > 2*time.Minute {
		return "", false
	}
	return n.action, true
}

// record compares this poll with the last one and logs what changed on each
// Ollama server. Ollama does not say why a model left, so the reason is
// worked out from what was seen; Certain is true only for what nvbars did.
// Callers hold h.mu.
func (h *Hub) record(now time.Time, instances []model.Instance, cards []Card) {
	cardName := func(uuid string) string {
		for _, c := range cards {
			if c.UUID == uuid {
				return c.Name
			}
		}
		return ""
	}
	for _, in := range instances {
		cur := instState{ok: in.OK, loaded: map[string]ollama.Model{}}
		for _, m := range in.Loaded {
			cur.loaded[m.Name] = m
		}
		prev, seen := h.prev[in.Name]
		h.prev[in.Name] = cur
		if !seen {
			continue // first look: nothing to compare with
		}
		base := events.Event{Time: now, Instance: in.Name, GPU: in.GPU, Card: cardName(in.GPU), Host: in.Host}
		switch {
		case prev.ok && !in.OK:
			e := base
			e.Kind, e.Reason, e.Detail = events.Down, "not responding", "Models on it can no longer be seen."
			h.events.Add(e)
			continue
		case !prev.ok && in.OK:
			e := base
			e.Kind, e.Reason = events.Up, "responding again"
			h.events.Add(e)
			continue
		case !in.OK:
			continue
		}
		var gone, added []string
		for name := range prev.loaded {
			if _, ok := cur.loaded[name]; !ok {
				gone = append(gone, name)
			}
		}
		for name := range cur.loaded {
			if _, ok := prev.loaded[name]; !ok {
				added = append(added, name)
			}
		}
		slices.Sort(gone)
		slices.Sort(added)
		for _, name := range gone {
			m := prev.loaded[name]
			e := base
			e.Kind, e.Model, e.VRAM, e.Size = events.Unloaded, name, m.SizeVRAM, m.Size
			switch action, ok := h.takeNote(in.Name, name); {
			case ok && action == "auto-unload":
				e.Reason, e.Certain = "unloaded automatically to reload it fully on the GPU", true
			case ok && action == "unload":
				e.Reason, e.Certain = "unloaded from nvbars", true
			case !m.ExpiresAt.IsZero() && !m.ExpiresAt.After(now.Add(h.interval+3*time.Second)):
				e.Reason = "idle timeout (keep-alive ran out)"
			case len(added) > 0:
				e.Reason = "evicted to make room for " + strings.Join(added, ", ")
				e.Detail = "Ollama keeps only as many models as fit; loading another pushed this one out."
			default:
				e.Reason = "unloaded by a request (keep_alive 0) or an Ollama restart"
			}
			h.events.Add(e)
		}
		for _, name := range added {
			m := cur.loaded[name]
			e := base
			e.Kind, e.Model, e.VRAM, e.Size = events.Loaded, name, m.SizeVRAM, m.Size
			switch action, ok := h.takeNote(in.Name, name); {
			case ok && action == "auto-load":
				e.Reason, e.Certain = "reloaded automatically now that the card has room", true
			case ok && action == "load":
				e.Reason, e.Certain = "loaded from nvbars", true
			case len(gone) > 0:
				e.Reason = "loaded by a request, replacing " + strings.Join(gone, ", ")
			default:
				e.Reason = "loaded by a request (first use or a warm-up)"
			}
			if c := cardByUUID(cards, in.GPU); c != nil {
				e.Others = othersOn(*c, in, name)
			}
			if m.Size > 0 && m.SizeVRAM < m.Size {
				e.Detail = fmt.Sprintf("Only %d%% fit in video memory; the rest runs on the CPU.", m.SizeVRAM*100/m.Size)
			}
			if m.ContextLength > 0 {
				e.Detail = strings.TrimSpace(e.Detail + fmt.Sprintf(" Context %d tokens.", m.ContextLength))
			}
			h.events.Add(e)
		}
	}
}

func cardByUUID(cards []Card, uuid string) *Card {
	for i := range cards {
		if uuid != "" && cards[i].UUID == uuid {
			return &cards[i]
		}
	}
	return nil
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
		if match(c) && slices.ContainsFunc(c.Assigned, func(a model.Assigned) bool { return a.Name == cfg.Container && a.Running }) {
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

// An even set of colours (same lightness and chroma, spread around the hue
// wheel) so no container looks louder than another. Past these, pick makes up
// more with the same lightness and chroma.
var palette = []string{
	"#73aef8", "#e79459", "#58c38f", "#df8ac4", "#b7af47", "#22bedc",
	"#ef8a82", "#b19af1", "#7fbe71", "#d4a143", "#4db7ee", "#ec88a0",
}

// colourFor works out the colour of every container that uses, or can use, a
// card. Containers that never touch a GPU get none, so the palette is not
// spread over fifty unrelated names. The choice is made from the sorted names
// (a name's hash picks its start, clashes move on), so it is the same on every
// card and host and after a restart while the set of GPU containers is the
// same. Colours set on the Settings page always win.
func colourFor(cards []Card, instances []model.Instance, overrides map[string]string) map[string]string {
	seen := map[string]bool{}
	for _, c := range cards {
		for _, a := range c.Assigned {
			seen[a.Name] = true
		}
		for _, w := range c.Workloads {
			seen[w.Name] = true
		}
	}
	for _, in := range instances {
		seen[cmpName(in)] = true
	}
	delete(seen, model.HostName)
	names := slices.Sorted(maps.Keys(seen))
	out := map[string]string{}
	used := map[string]bool{}
	for _, n := range names {
		if c := overrides[n]; c != "" {
			out[n], used[strings.ToLower(c)] = c, true
		}
	}
	for _, n := range names {
		if out[n] == "" {
			c := pick(n, used)
			out[n], used[c] = c, true
		}
	}
	return out
}

// pick chooses a colour for name that is not in used, starting from where the
// name hashes in the palette. Past the palette it makes up new hues.
func pick(name string, used map[string]bool) string {
	f := fnv.New32a()
	f.Write([]byte(name))
	start := int(f.Sum32() % uint32(len(palette)))
	for i := range palette {
		if c := palette[(start+i)%len(palette)]; !used[c] {
			return c
		}
	}
	for i := 0; ; i++ {
		c := hslHex(float64((int(f.Sum32())+i*137)%360), 0.55, 0.68)
		if !used[c] {
			return c
		}
	}
}

func hslHex(h, s, l float64) string {
	c := (1 - abs(2*l-1)) * s
	x := c * (1 - abs(mod(h/60, 2)-1))
	m := l - c/2
	var r, g, b float64
	switch {
	case h < 60:
		r, g, b = c, x, 0
	case h < 120:
		r, g, b = x, c, 0
	case h < 180:
		r, g, b = 0, c, x
	case h < 240:
		r, g, b = 0, x, c
	case h < 300:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	return fmt.Sprintf("#%02x%02x%02x", int((r+m)*255+.5), int((g+m)*255+.5), int((b+m)*255+.5))
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func mod(a, b float64) float64 {
	for a >= b {
		a -= b
	}
	return a
}

// cmpName is the name an instance is coloured by.
func cmpName(in model.Instance) string {
	if in.Container != "" {
		return in.Container
	}
	return in.Name
}

// Snapshots returns the latest snapshot of each reachable host.
func (h *Hub) Snapshots() []model.Snapshot {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return slices.Clone(h.live)
}

// State returns the latest state.
func (h *Hub) State() State {
	overrides := h.prefs.Get().Colors
	h.mu.RLock()
	defer h.mu.RUnlock()
	s := h.state
	s.Colors = map[string]string{model.HostName: "#8a93a6"}
	for n, c := range h.colours {
		s.Colors[n] = c
	}
	for n, c := range overrides {
		if _, gpu := h.colours[n]; gpu {
			s.Colors[n] = c
		}
	}
	s.Pulls = slices.SortedFunc(maps.Values(h.pulls), func(a, b Pull) int {
		return strings.Compare(a.Instance+a.Model, b.Instance+b.Model)
	})
	if s.Pulls == nil {
		s.Pulls = []Pull{}
	}
	return s
}

// History returns a card's samples over the last minutes (0 = everything
// kept), averaged into at most n time-aligned buckets. Buckets are aligned to
// the clock, so a sample always lands in the same bucket and the graph scrolls
// instead of reshuffling.
func (h *Hub) History(uuid string, minutes, n int) []Point {
	h.mu.RLock()
	p := h.history[uuid]
	h.mu.RUnlock()
	return bucket(p, time.Now(), minutes, n, h.interval)
}

// HistoryAll returns the history of every card, by UUID.
func (h *Hub) HistoryAll(minutes, n int) map[string][]Point {
	h.mu.RLock()
	ids := slices.Collect(maps.Keys(h.history))
	h.mu.RUnlock()
	out := make(map[string][]Point, len(ids))
	for _, id := range ids {
		out[id] = h.History(id, minutes, n)
	}
	return out
}

func bucket(p []Point, now time.Time, minutes, n int, interval time.Duration) []Point {
	out := []Point{}
	if len(p) == 0 {
		return out
	}
	from := int64(0)
	if minutes > 0 {
		from = now.Add(-time.Duration(minutes) * time.Minute).Unix()
	}
	span := int64(minutes) * 60
	if span == 0 {
		span = p[len(p)-1].T - p[0].T + 1
	}
	width := int64(1)
	if n > 0 {
		width = (span + int64(n) - 1) / int64(n)
	}
	width = max(width, int64(interval/time.Second), 1)
	type acc struct {
		util, enc, dec, count int
		mem                   uint64
	}
	var cur acc
	curKey := int64(-1)
	flush := func() {
		if cur.count == 0 {
			return
		}
		c := cur.count
		out = append(out, Point{T: curKey*width + width/2, Util: cur.util / c, Enc: cur.enc / c, Dec: cur.dec / c, Mem: cur.mem / uint64(c)})
	}
	for _, s := range p {
		k := s.T / width
		if k*width < from {
			continue // a bucket cut off at the left edge would wobble as it ages out
		}
		if k != curKey {
			flush()
			cur, curKey = acc{}, k
		}
		cur.util += s.Util
		cur.enc += s.Enc
		cur.dec += s.Dec
		cur.mem += s.Mem
		cur.count++
	}
	flush()
	return out
}

// instanceLocked is instance for callers that already hold h.mu.
func (h *Hub) instanceLocked(name string) (InstanceConfig, bool) { return h.instance(name) }

func (h *Hub) instance(name string) (InstanceConfig, bool) {
	cfgs := h.configs()
	i := slices.IndexFunc(cfgs, func(c InstanceConfig) bool { return c.Name == name })
	if i < 0 {
		return InstanceConfig{}, false
	}
	return cfgs[i], true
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
		ev := events.Event{Kind: events.Pulled, Instance: cfg.Name, Model: name, Certain: true, Reason: "downloaded from nvbars"}
		if err != nil {
			end.Status, end.Percent, end.Error = "failed", 0, err.Error()
			ev.Kind, ev.Reason, ev.Detail = events.PullFail, "download failed", err.Error()
		}
		set(end)
		h.events.Add(ev)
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
