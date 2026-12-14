// Package demo provides sample hosts and Ollama servers, so the UI can be run
// without a GPU. Data goes through the same agent and hub code as real data.
package demo

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/TRusselo/nvbars/internal/agent"
	"github.com/TRusselo/nvbars/internal/docker"
	"github.com/TRusselo/nvbars/internal/gpu"
	"github.com/TRusselo/nvbars/internal/hub"
	nvmodel "github.com/TRusselo/nvbars/internal/model"
	"github.com/TRusselo/nvbars/internal/ollama"
	"github.com/TRusselo/nvbars/internal/unraid"
)

const (
	mb = 1 << 20
	gb = 1 << 30
)

// Demo is the sample setup.
type Demo struct {
	Agents    []*agent.Agent
	Instances []hub.InstanceConfig
}

const (
	u2070 = "GPU-3f1c2b7e-5d41-9a08-e6c3-77b0d2c4a92e"
	u1660 = "GPU-81d09f3a-c2e6-41b5-8d7f-0a95e3b14c17"
	u3080 = "GPU-c27e6a14-93bf-4e02-b8d1-5f7a2c6e0b9d"
)

type host struct {
	cards      []gpu.Device
	containers []docker.Container
	owner      map[uint32]string // pid -> container name
	runtimes   []*runtime
	ramGB      uint64
	cores      int
	cpuBase    float64                 // typical host CPU percent
	usage      map[string]docker.Usage // typical use, by container
}

// runtime is a fake Ollama server living on one card.
type runtime struct {
	container string
	uuid      string
	pid       uint32

	capMB uint64 // how much the card can hold before Ollama evicts something

	mu      sync.Mutex
	disk    []ollama.Model
	loaded  []string
	expires map[string]time.Time
}

func (h *host) Collect() ([]gpu.Device, error) {
	out := make([]gpu.Device, len(h.cards))
	for i, c := range h.cards {
		c.Processes = slices.Clone(c.Processes)
		for j := range c.Processes {
			p := &c.Processes[j]
			p.SM, p.Enc, p.Dec = wobble(p.SM), wobble(p.Enc), wobble(p.Dec)
		}
		for _, r := range h.runtimes {
			if r.uuid != c.UUID {
				continue
			}
			if mem := r.memory(); mem > 0 {
				c.Processes = append(c.Processes, gpu.Process{PID: r.pid, Mem: mem, SM: wobble(18)})
				c.MemUsed += mem
			}
		}
		c.Util, c.EncUtil, c.DecUtil = 0, 0, 0
		for _, p := range c.Processes {
			c.Util, c.EncUtil, c.DecUtil = min(100, c.Util+p.SM), min(100, c.EncUtil+p.Enc), min(100, c.DecUtil+p.Dec)
		}
		c.TempC += rand.IntN(3) - 1
		out[i] = c
	}
	return out, nil
}

func wobble(v int) int {
	if v == 0 {
		return 0
	}
	return max(1, v+rand.IntN(7)-3)
}

func (h *host) Containers(context.Context) ([]docker.Container, error) { return h.containers, nil }

// Usage reports made-up CPU and memory that drift a little.
func (h *host) Usage() map[string]docker.Usage {
	out := map[string]docker.Usage{}
	for id, u := range h.usage {
		u.CPU = max(0.05, u.CPU*(0.7+rand.Float64()*0.6))
		out[id] = u
	}
	return out
}

// Read reports a made-up host.
func (h *host) Read() (nvmodel.System, error) {
	var mem uint64
	for _, u := range h.usage {
		mem += u.Mem
	}
	mem += h.ramGB * gb / 12 // the system itself, VMs, caches
	return nvmodel.System{
		CPU: h.cpuBase * (0.8 + rand.Float64()*0.4), Cores: h.cores, Load1: h.cpuBase / 100 * float64(h.cores) * 1.1,
		MemTotal: h.ramGB * gb, MemUsed: mem, SwapTotal: 8 * gb, SwapUsed: 40 * mb,
	}, nil
}

// plain adds a running container that does not use a card.
func (h *host) plain(name, image string, cpu float64, memMB uint64) {
	h.containers = append(h.containers, docker.Container{ID: name, Name: name, Image: image, Running: true})
	h.usage[name] = docker.Usage{CPU: cpu, Mem: memMB * mb}
}

func (h *host) Lookup(pid uint32) string { return h.owner[pid] }

var demoPorts = map[string]string{"ollama-1": "11434", "ollama-2": "11435", "emby": "8096", "frigate": "5000", "immich": "2283", "tdarr": "8265"}

// add registers a container pinned by devices; "service" and "" mean no Docker settings.
func (h *host) add(name, image, devices string, cpu float64, memMB uint64) {
	h.containers = append(h.containers, docker.Container{
		ID: name, Name: name, Image: image, Running: true, Runtime: "nvidia",
		Env: []string{"NVIDIA_VISIBLE_DEVICES=" + devices},
		// As if from Unraid templates; the links point at the viewer's host.
		Managed: "dockerman", WebUI: "http://[IP]:" + demoPorts[name] + "/",
	})
	h.usage[name] = docker.Usage{CPU: cpu, Mem: memMB * mb}
}

// use gives a container a process on a card.
func (h *host) use(card int, name string, p gpu.Process) {
	p.PID = uint32(1000 + len(h.owner))
	p.Mem *= mb
	if name != "" {
		h.owner[p.PID] = name
	} else {
		h.owner[p.PID] = ""
	}
	h.cards[card].Processes = append(h.cards[card].Processes, p)
	h.cards[card].MemUsed += p.Mem
}

func (r *runtime) memory() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.memoryLocked()
}

func (r *runtime) memoryLocked() uint64 {
	var sum uint64
	for _, name := range r.loaded {
		for _, m := range r.disk {
			if m.Name == name {
				sum += vram(m)
			}
		}
	}
	return sum
}

// vram is what a model takes on the card; the big vision model spills to CPU.
func vram(m ollama.Model) uint64 {
	if strings.HasPrefix(m.Name, "glimpse") {
		return m.Size * 71 / 100
	}
	return m.Size
}

func (r *runtime) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	var body struct {
		Model     string `json:"model"`
		KeepAlive *int   `json:"keep_alive"`
	}
	if q.Method == http.MethodPost {
		json.NewDecoder(q.Body).Decode(&body)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	switch q.URL.Path {
	case "/api/tags":
		json.NewEncoder(w).Encode(map[string]any{"models": r.disk})
	case "/api/ps":
		r.sweep()
		out := []ollama.Model{}
		for _, m := range r.disk {
			if slices.Contains(r.loaded, m.Name) {
				m.SizeVRAM = vram(m)
				m.ExpiresAt = r.expires[m.Name]
				m.ContextLength = 8192
				m.Details = ollama.Details{Family: "qwen3", ParameterSize: "4B", QuantizationLevel: "Q4_K_M"}
				out = append(out, m)
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"models": out})
	case "/api/generate":
		r.loaded = slices.DeleteFunc(r.loaded, func(n string) bool { return n == body.Model })
		if body.KeepAlive == nil {
			r.load(body.Model, 3*time.Minute)
		}
		w.Write([]byte("{}"))
	case "/api/pull":
		if !slices.ContainsFunc(r.disk, func(m ollama.Model) bool { return m.Name == body.Model }) {
			r.disk = append(r.disk, ollama.Model{Name: body.Model, Size: 1500 * mb})
		}
		w.Write([]byte(`{"status":"success"}` + "\n"))
	default:
		http.NotFound(w, q)
	}
}

// sweep drops models whose keep-alive ran out. Callers hold r.mu.
func (r *runtime) sweep() {
	r.loaded = slices.DeleteFunc(r.loaded, func(n string) bool {
		t, ok := r.expires[n]
		return ok && time.Now().After(t)
	})
}

// load puts a model in memory for keep, first evicting the oldest models until
// it fits, as Ollama does. Callers hold r.mu.
func (r *runtime) load(name string, keep time.Duration) {
	if r.expires == nil {
		r.expires = map[string]time.Time{}
	}
	r.loaded = slices.DeleteFunc(r.loaded, func(n string) bool { return n == name })
	fits := func() bool { return r.memoryLocked()/mb+vramMB(r, name) <= r.capMB }
	for len(r.loaded) > 0 && !fits() {
		r.loaded = r.loaded[1:]
	}
	r.loaded = append(r.loaded, name)
	r.expires[name] = time.Now().Add(keep)
}

func vramMB(r *runtime, name string) uint64 {
	for _, m := range r.disk {
		if m.Name == name {
			return vram(m) / mb
		}
	}
	return 0
}

// churn makes the sample servers look used: now and then something asks for a
// model, which loads it and may push another one out. Runs until the process ends.
func (r *runtime) churn() {
	for {
		time.Sleep(time.Duration(25+rand.IntN(35)) * time.Second)
		r.mu.Lock()
		r.sweep()
		if len(r.disk) > 0 {
			r.load(r.disk[rand.IntN(len(r.disk))].Name, time.Duration(60+rand.IntN(90))*time.Second)
		}
		r.mu.Unlock()
	}
}

func model(name string, sizeMB uint64) ollama.Model {
	return ollama.Model{Name: name, Size: sizeMB * mb}
}

// New builds two hosts with three cards and starts their fake Ollama servers.
func New() (*Demo, error) {
	unraid := &host{owner: map[uint32]string{}, usage: map[string]docker.Usage{}, ramGB: 96, cores: 32, cpuBase: 38, cards: []gpu.Device{
		{Index: 0, UUID: u2070, Name: "NVIDIA GeForce RTX 2070 SUPER", TempC: 59, PowerW: 102, PowerLimitW: 215, FanPct: 46, ClockSM: 1830, ClockMem: 6801, PState: 2, Throttle: "power cap", Throttled: true, PCIeGen: 3, PCIeWidth: 16, PCIeMaxGen: 3, PCIeMaxW: 16, MemTotal: 8192 * mb, MemUsed: 310 * mb},
		{Index: 1, UUID: u1660, Name: "NVIDIA GeForce GTX 1660 Ti", TempC: 70, PowerW: 64, PowerLimitW: 120, FanPct: 75, ClockSM: 1770, ClockMem: 5751, PState: 2, Throttle: "none", PCIeGen: 3, PCIeWidth: 8, PCIeMaxGen: 3, PCIeMaxW: 16, MemTotal: 6144 * mb, MemUsed: 240 * mb},
	}}
	unraid.add("ollama-1", "ollama/ollama:latest", u2070, 6, 7400)
	unraid.add("tdarr", "ghcr.io/haveagitgat/tdarr:latest", u2070, 14, 2100)
	unraid.add("emby", "emby/embyserver:latest", "all", 5, 1900)
	unraid.add("immich", "ghcr.io/immich-app/immich-server:release", "0", 3, 3100)
	unraid.add("ollama-2", "ollama/ollama:latest", u1660, 2, 2900)
	unraid.add("frigate", "ghcr.io/blakeblackshear/frigate:stable", u1660, 9, 3300)
	unraid.add("faster-whisper", "lscr.io/linuxserver/faster-whisper:gpu", u1660, 1, 1500)
	// Set up for the 1660 Ti but switched off: shown greyed.
	unraid.add("tdarr-node-1660", "ghcr.io/haveagitgat/tdarr_node:latest", u1660, 0, 0)
	unraid.containers[len(unraid.containers)-1].Running = false
	delete(unraid.usage, "tdarr-node-1660")
	// An Ollama nobody told nvbars about, to show the check for it.
	unraid.plain("ollama-lab", "ollama/ollama:latest", 0.2, 180)
	unraid.plain("open-webui", "ghcr.io/open-webui/open-webui:main", 1.2, 1400)
	unraid.plain("homeassistant", "ghcr.io/home-assistant/home-assistant:stable", 2.5, 1200)
	unraid.plain("sonarr", "lscr.io/linuxserver/sonarr:latest", 1.1, 820)
	unraid.plain("radarr", "lscr.io/linuxserver/radarr:latest", 0.9, 760)
	unraid.plain("mariadb", "mariadb:11", 1.8, 2400)
	unraid.plain("pihole", "pihole/pihole:latest", 0.4, 210)
	unraid.plain("qbittorrent", "lscr.io/linuxserver/qbittorrent:latest", 2.6, 1700)
	unraid.use(0, "tdarr", gpu.Process{Mem: 930, SM: 8, Enc: 70, Dec: 58, EncSessions: 3})
	unraid.use(0, "emby", gpu.Process{Mem: 610, SM: 3, Enc: 26, Dec: 30, EncSessions: 2})
	unraid.use(1, "frigate", gpu.Process{Mem: 720, SM: 11, Dec: 38})
	unraid.use(1, "faster-whisper", gpu.Process{Mem: 1060, SM: 4})

	desk := &host{owner: map[uint32]string{}, usage: map[string]docker.Usage{}, ramGB: 64, cores: 16, cpuBase: 9, cards: []gpu.Device{
		{Index: 0, UUID: u3080, Name: "NVIDIA GeForce RTX 3080", TempC: 44, PowerW: 38, PowerLimitW: 320, FanPct: 30, ClockSM: 210, ClockMem: 405, PState: 8, Throttle: "idle", PCIeGen: 1, PCIeWidth: 16, PCIeMaxGen: 3, PCIeMaxW: 16, MemTotal: 10240 * mb, MemUsed: 180 * mb},
	}}
	desk.add("ollama-3", "ollama/ollama:latest", "all", 4, 9800)
	desk.use(0, "", gpu.Process{Mem: 4300, SM: 3})

	unraid.runtimes = []*runtime{
		{container: "ollama-1", uuid: u2070, pid: 1, capMB: 7000, loaded: []string{"glimpse-v1:latest"},
			disk: []ollama.Model{model("glimpse-v1:latest", 5900), model("llama3.2:3b", 2300), model("nomic-embed-text:latest", 600)}},
		{container: "ollama-2", uuid: u1660, pid: 2, capMB: 3200, loaded: []string{"qwen3:4b-instruct"},
			disk: []ollama.Model{model("qwen3:4b-instruct", 2500), model("gemma3:1b", 1100)}},
	}
	desk.runtimes = []*runtime{
		{container: "ollama-3", uuid: u3080, pid: 3, capMB: 9000,
			disk: []ollama.Model{model("qwen3:14b", 9300), model("llama3.1:8b", 5600)}},
	}
	for _, h := range []*host{unraid, desk} {
		for _, r := range h.runtimes {
			r.expires = map[string]time.Time{}
			for _, n := range r.loaded {
				r.expires[n] = time.Now().Add(3 * time.Minute)
			}
			go r.churn()
		}
	}

	d := &Demo{}
	for name, h := range map[string]*host{"unraid": unraid, "random": desk} {
		for _, r := range h.runtimes {
			h.owner[r.pid] = r.container
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				return nil, err
			}
			go http.Serve(l, r)
			d.Instances = append(d.Instances, hub.InstanceConfig{Name: r.container, URL: "http://" + l.Addr().String(), Container: r.container, Host: name})
		}
		d.Agents = append(d.Agents, &agent.Agent{Host: name, GPUs: h, Docker: h, Procs: h, Usage: h, System: h, Unraid: demoUnraid()})
	}
	slices.SortFunc(d.Agents, func(a, b *agent.Agent) int { return strings.Compare(b.Host, a.Host) })
	slices.SortFunc(d.Instances, func(a, b hub.InstanceConfig) int { return strings.Compare(a.Name, b.Name) })
	return d, nil
}

// demoUnraid fakes Unraid's update checks: Frigate has an update waiting.
func demoUnraid() *unraid.Info {
	f, err := os.CreateTemp("", "nvbars-demo-update-status-*.json")
	if err != nil {
		return nil
	}
	f.WriteString(`{"ghcr.io/blakeblackshear/frigate:stable":{"status":"false"},"emby/embyserver:latest":{"status":"true"}}`)
	f.Close()
	return &unraid.Info{UpdateStatus: f.Name()}
}
