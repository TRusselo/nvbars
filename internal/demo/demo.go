// Package demo provides sample hosts and Ollama servers, so the UI can be run
// without a GPU. Data goes through the same agent and hub code as real data.
package demo

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/TRusselo/nvbars/internal/agent"
	"github.com/TRusselo/nvbars/internal/docker"
	"github.com/TRusselo/nvbars/internal/gpu"
	"github.com/TRusselo/nvbars/internal/hub"
	"github.com/TRusselo/nvbars/internal/ollama"
)

const mb = 1 << 20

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
}

// runtime is a fake Ollama server living on one card.
type runtime struct {
	container string
	uuid      string
	pid       uint32

	mu     sync.Mutex
	disk   []ollama.Model
	loaded []string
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

func (h *host) Lookup(pid uint32) string { return h.owner[pid] }

// add registers a container pinned by devices; "service" and "" mean no Docker settings.
func (h *host) add(name, devices string) {
	h.containers = append(h.containers, docker.Container{
		ID: name, Name: name, Running: true, Runtime: "nvidia",
		Env: []string{"NVIDIA_VISIBLE_DEVICES=" + devices},
	})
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
		out := []ollama.Model{}
		for _, m := range r.disk {
			if slices.Contains(r.loaded, m.Name) {
				m.SizeVRAM = vram(m)
				m.ExpiresAt = time.Now().Add(4 * time.Minute)
				out = append(out, m)
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"models": out})
	case "/api/generate":
		r.loaded = slices.DeleteFunc(r.loaded, func(n string) bool { return n == body.Model })
		if body.KeepAlive == nil {
			r.loaded = append(r.loaded, body.Model)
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

func model(name string, sizeMB uint64) ollama.Model {
	return ollama.Model{Name: name, Size: sizeMB * mb}
}

// New builds two hosts with three cards and starts their fake Ollama servers.
func New() (*Demo, error) {
	unraid := &host{owner: map[uint32]string{}, cards: []gpu.Device{
		{Index: 0, UUID: u2070, Name: "NVIDIA GeForce RTX 2070 SUPER", TempC: 59, PowerW: 102, PowerLimitW: 215, FanPct: 46, ClockSM: 1830, ClockMem: 6801, PState: 2, Throttle: "power cap", Throttled: true, PCIeGen: 3, PCIeWidth: 16, PCIeMaxGen: 3, PCIeMaxW: 16, MemTotal: 8192 * mb, MemUsed: 310 * mb},
		{Index: 1, UUID: u1660, Name: "NVIDIA GeForce GTX 1660 Ti", TempC: 70, PowerW: 64, PowerLimitW: 120, FanPct: 75, ClockSM: 1770, ClockMem: 5751, PState: 2, Throttle: "none", PCIeGen: 3, PCIeWidth: 8, PCIeMaxGen: 3, PCIeMaxW: 16, MemTotal: 6144 * mb, MemUsed: 240 * mb},
	}}
	unraid.add("ollama-1", u2070)
	unraid.add("tdarr", u2070)
	unraid.add("emby", "all")
	unraid.add("immich", "0")
	unraid.add("ollama-2", u1660)
	unraid.add("frigate", u1660)
	unraid.add("faster-whisper", u1660)
	unraid.add("tdarr-node-1660", u1660)
	unraid.use(0, "tdarr", gpu.Process{Mem: 930, SM: 8, Enc: 70, Dec: 58, EncSessions: 3})
	unraid.use(0, "emby", gpu.Process{Mem: 610, SM: 3, Enc: 26, Dec: 30, EncSessions: 2})
	unraid.use(1, "tdarr-node-1660", gpu.Process{Mem: 610, Enc: 63, Dec: 41, EncSessions: 2})
	unraid.use(1, "frigate", gpu.Process{Mem: 720, SM: 11, Dec: 38})
	unraid.use(1, "faster-whisper", gpu.Process{Mem: 1060, SM: 4})

	desk := &host{owner: map[uint32]string{}, cards: []gpu.Device{
		{Index: 0, UUID: u3080, Name: "NVIDIA GeForce RTX 3080", TempC: 44, PowerW: 38, PowerLimitW: 320, FanPct: 30, ClockSM: 210, ClockMem: 405, PState: 8, Throttle: "idle", PCIeGen: 1, PCIeWidth: 16, PCIeMaxGen: 3, PCIeMaxW: 16, MemTotal: 10240 * mb, MemUsed: 180 * mb},
	}}
	desk.add("ollama-3", "all")
	desk.use(0, "", gpu.Process{Mem: 4300, SM: 3})

	unraid.runtimes = []*runtime{
		{container: "ollama-1", uuid: u2070, pid: 1, loaded: []string{"glimpse-v1:latest"},
			disk: []ollama.Model{model("glimpse-v1:latest", 5900), model("llama3.2:3b", 2300), model("nomic-embed-text:latest", 600)}},
		{container: "ollama-2", uuid: u1660, pid: 2, loaded: []string{"qwen3:4b-instruct"},
			disk: []ollama.Model{model("qwen3:4b-instruct", 2500), model("gemma3:1b", 1100)}},
	}
	desk.runtimes = []*runtime{
		{container: "ollama-3", uuid: u3080, pid: 3,
			disk: []ollama.Model{model("qwen3:14b", 9300), model("llama3.1:8b", 5600)}},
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
		d.Agents = append(d.Agents, &agent.Agent{Host: name, GPUs: h, Docker: h, Procs: h})
	}
	slices.SortFunc(d.Agents, func(a, b *agent.Agent) int { return strings.Compare(b.Host, a.Host) })
	slices.SortFunc(d.Instances, func(a, b hub.InstanceConfig) int { return strings.Compare(a.Name, b.Name) })
	return d, nil
}
