package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TRusselo/nvbars/internal/events"
	"github.com/TRusselo/nvbars/internal/gpu"
	"github.com/TRusselo/nvbars/internal/model"
	"github.com/TRusselo/nvbars/internal/ollama"
	"github.com/TRusselo/nvbars/internal/settings"
)

func TestBucketIsAlignedAndStable(t *testing.T) {
	now := time.Unix(10_000, 0)
	var p []Point
	for ts := int64(9_400); ts < 10_000; ts += 2 {
		p = append(p, Point{T: ts, Util: int(ts % 100)})
	}
	a := bucket(p, now, 10, 60, 2*time.Second) // 10 s buckets
	// One more sample must not move any earlier bucket.
	b := bucket(append(p, Point{T: 10_000, Util: 7}), now.Add(2*time.Second), 10, 60, 2*time.Second)
	for i := 1; i < len(a)-1; i++ { // the first ages out, the last is still filling
		found := false
		for _, q := range b {
			if q.T == a[i].T && q.Util == a[i].Util {
				found = true
			}
		}
		if !found {
			t.Fatalf("bucket %+v changed when a sample arrived", a[i])
		}
	}
	if len(a) > 61 {
		t.Errorf("too many points: %d", len(a))
	}
}

// fakeStates serves whatever /api/ps list the test sets.
type fakeStates struct {
	mu     sync.Mutex
	models []ollama.Model
}

func (f *fakeStates) set(m ...ollama.Model) { f.mu.Lock(); f.models = m; f.mu.Unlock() }

func (f *fakeStates) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/api/ps" {
		json.NewEncoder(w).Encode(map[string]any{"models": f.models})
		return
	}
	w.Write([]byte(`{"models":[]}`))
}

func TestEventsSayWhyAModelLeft(t *testing.T) {
	f := &fakeStates{}
	srv := httptest.NewServer(f)
	defer srv.Close()
	h := New(nil, []InstanceConfig{{Name: "ol", URL: srv.URL}}, 2*time.Second)
	ctx := context.Background()
	now := time.Now()

	f.set(ollama.Model{Name: "a", Size: 100, SizeVRAM: 100, ExpiresAt: now.Add(5 * time.Minute)})
	h.Poll(ctx) // first look: no events
	if n := len(h.Events().List(0)); n != 0 {
		t.Fatalf("baseline logged %d events", n)
	}
	// b arrives and a leaves while a's timer still had minutes left: evicted.
	f.set(ollama.Model{Name: "b", Size: 100, SizeVRAM: 60, ContextLength: 4096})
	h.Poll(ctx)
	got := h.Events().List(0)
	if len(got) != 2 {
		t.Fatalf("events = %+v", got)
	}
	byKind := map[string]events.Event{}
	for _, e := range got {
		byKind[e.Kind] = e
	}
	if e := byKind[events.Unloaded]; e.Model != "a" || !strings.Contains(e.Reason, "evicted to make room for b") || e.Certain {
		t.Errorf("unload = %+v", e)
	}
	if e := byKind[events.Loaded]; e.Model != "b" || !strings.Contains(e.Detail, "60%") || !strings.Contains(e.Detail, "4096") {
		t.Errorf("load = %+v", e)
	}
	// b's timer ran out: idle timeout.
	f.set(ollama.Model{Name: "b", Size: 100, SizeVRAM: 60, ExpiresAt: time.Now().Add(-time.Second)})
	h.Poll(ctx)
	f.set()
	h.Poll(ctx)
	if e := h.Events().List(1)[0]; e.Kind != events.Unloaded || !strings.Contains(e.Reason, "idle timeout") {
		t.Errorf("idle = %+v", e)
	}
	// An unload from nvbars is certain.
	f.set(ollama.Model{Name: "c", Size: 1, SizeVRAM: 1})
	h.Poll(ctx)
	h.noteAction("ol", "c", "unload")
	f.set()
	h.Poll(ctx)
	if e := h.Events().List(1)[0]; !e.Certain || e.Reason != "unloaded from nvbars" {
		t.Errorf("nvbars unload = %+v", e)
	}
	// Going away and coming back is logged without inventing load events.
	srv.Close()
	h.Poll(ctx)
	if e := h.Events().List(1)[0]; e.Kind != events.Down {
		t.Errorf("down = %+v", e)
	}
}

func TestSettingsAPI(t *testing.T) {
	f := setup(t, false)
	put := func(body string) int {
		req, _ := http.NewRequest(http.MethodPut, f.url+"/api/v1/settings", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res, err := f.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if c := put(`{"historyMinutes":120}`); c != http.StatusUnauthorized {
		t.Fatalf("anonymous PUT = %d", c)
	}
	f.post(t, "/api/v1/login", `{"password":"secret"}`)
	if c := put(`{"historyMinutes":120,"ollama":[{"name":"ollama-2","url":"http://x:11435","container":"ollama-2"}]}`); c != http.StatusOK {
		t.Fatalf("PUT = %d", c)
	}
	if c := put(`{"historyMinutes":2}`); c != http.StatusBadRequest {
		t.Fatalf("bad value = %d", c)
	}
	if c := put(`{"ollama":[{"name":"ol","url":"http://x:1"}]}`); c != http.StatusConflict {
		t.Fatalf("name clash with env config = %d", c)
	}
	res, err := f.client.Get(f.url + "/api/v1/settings")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var got struct {
		HistoryMinutes int
		Ollama         []struct{ Name, URL string }
		Editable       bool
	}
	json.NewDecoder(res.Body).Decode(&got)
	if got.HistoryMinutes != 120 || len(got.Ollama) != 1 || got.Ollama[0].URL == "" || !got.Editable {
		t.Fatalf("settings = %+v", got)
	}
	// Anonymous viewers do not get the URLs.
	anon, err := http.Get(f.url + "/api/v1/settings")
	if err != nil {
		t.Fatal(err)
	}
	defer anon.Body.Close()
	var a struct{ Ollama []struct{ URL string } }
	json.NewDecoder(anon.Body).Decode(&a)
	if len(a.Ollama) != 1 || a.Ollama[0].URL != "" {
		t.Fatalf("anonymous settings = %+v", a)
	}
}

func TestHistoryWithoutGPUListsEveryCard(t *testing.T) {
	f := setup(t, false)
	res, err := f.client.Get(f.url + "/api/v1/history")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var m map[string][]Point
	if err := json.NewDecoder(res.Body).Decode(&m); err != nil || len(m["GPU-busy"]) == 0 {
		t.Fatalf("history = %v err=%v", m, err)
	}
}

func TestOnlyGPUContainersGetColours(t *testing.T) {
	snap := model.Snapshot{Host: "x",
		GPUs:       []model.GPU{{Assigned: []model.Assigned{{Name: "emby", Via: "all"}, {Name: "old", Via: "all"}}}},
		Containers: []model.ContainerUse{{Name: "emby"}, {Name: "sonarr"}, {Name: "radarr"}}}
	h := New([]Source{source{snap}}, nil, time.Second)
	h.Poll(context.Background())
	c := h.State().Colors
	if c["emby"] == "" || c["old"] == "" || c["emby"] == c["old"] {
		t.Fatalf("colours = %v", c)
	}
	if c["sonarr"] != "" || c["radarr"] != "" {
		t.Fatalf("containers without a GPU must not take a colour: %v", c)
	}
	h.Poll(context.Background())
	if h.State().Colors["emby"] != c["emby"] {
		t.Fatal("colour changed between polls")
	}
	h.Settings().Update(func(s *settings.Settings) { s.Colors["emby"] = "#112233" })
	h.Poll(context.Background())
	if got := h.State().Colors["emby"]; got != "#112233" {
		t.Fatalf("chosen colour ignored: %v", got)
	}
}

type liveSource struct {
	mu   sync.Mutex
	snap model.Snapshot
}

func (s *liveSource) Name() string { return s.snap.Host }
func (s *liveSource) Snapshot(context.Context) (model.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snap, nil
}

func TestSpillSaysWhy(t *testing.T) {
	const gib = 1 << 30
	f := &fakeStates{}
	srv := httptest.NewServer(f)
	defer srv.Close()
	card := func(used uint64, work ...model.Workload) model.Snapshot {
		return model.Snapshot{Host: "h", System: &model.System{CPU: 1, MemTotal: 1}, GPUs: []model.GPU{{
			Device: gpu.Device{UUID: "G", MemTotal: 10 * gib, MemUsed: used}, Overhead: gib / 4, Workloads: work}}}
	}
	src := &liveSource{snap: card(8*gib, model.Workload{Name: "oc", Mem: 5 * gib}, model.Workload{Name: "frigate", Mem: 3 * gib})}
	h := New([]Source{src}, []InstanceConfig{{Name: "ol", URL: srv.URL, Container: "oc"}}, 2*time.Second)
	ctx := context.Background()
	h.Poll(ctx) // baseline, nothing loaded
	f.set(ollama.Model{Name: "big", Size: 6 * gib, SizeVRAM: 4 * gib})
	h.Poll(ctx) // load seen while frigate holds 3 GB
	h.Poll(ctx)
	spill := func() Spill {
		sys := h.State().Systems
		if len(sys) != 1 || len(sys[0].Spill) != 1 {
			t.Fatalf("systems = %+v", sys)
		}
		return sys[0].Spill[0]
	}
	// Card is 9.2 GB used of 10: 0.8 free, needs 2 more.
	src.mu.Lock()
	src.snap = card(9*gib, model.Workload{Name: "oc", Mem: 5 * gib}, model.Workload{Name: "frigate", Mem: 3 * gib})
	src.mu.Unlock()
	h.Poll(ctx)
	if sp := spill(); sp.Fits || !strings.Contains(sp.Reason, "Still blocked") || len(sp.Then) != 1 || sp.Then[0].Name != "frigate" || sp.Then[0].Gone {
		t.Fatalf("blocked: %+v", sp)
	}
	// frigate leaves: there is room now, and the banner says what was in the way.
	src.mu.Lock()
	src.snap = card(5*gib, model.Workload{Name: "oc", Mem: 5 * gib})
	src.mu.Unlock()
	h.Poll(ctx)
	if sp := spill(); !sp.Fits || !strings.Contains(sp.Reason, "load it again") || len(sp.Then) != 1 || !sp.Then[0].Gone {
		t.Fatalf("fits: %+v", sp)
	}
}

func TestAutoReloadOnlyWhenAllowedAndIdle(t *testing.T) {
	const gib = 1 << 30
	var mu sync.Mutex
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ps":
			json.NewEncoder(w).Encode(map[string]any{"models": []ollama.Model{{Name: "big", Size: 6 * gib, SizeVRAM: 4 * gib, ExpiresAt: time.Now().AddDate(300, 0, 0)}}})
		case "/api/generate":
			var b map[string]any
			json.NewDecoder(r.Body).Decode(&b)
			mu.Lock()
			calls = append(calls, fmt.Sprint(b["keep_alive"]))
			mu.Unlock()
			w.Write([]byte("{}"))
		default:
			w.Write([]byte(`{"models":[]}`))
		}
	}))
	defer srv.Close()
	old := autoSettle
	autoSettle = 0
	defer func() { autoSettle = old }()

	run := func(util int, allowed, enabled bool) []string {
		mu.Lock()
		calls = nil
		mu.Unlock()
		snap := model.Snapshot{Host: "h", GPUs: []model.GPU{{Device: gpu.Device{UUID: "G", MemTotal: 10 * gib, MemUsed: 5 * gib, Util: util},
			Workloads: []model.Workload{{Name: "oc", Mem: 4 * gib}}}}}
		h := New([]Source{&liveSource{snap: snap}}, []InstanceConfig{{Name: "ol", URL: srv.URL, Container: "oc"}}, time.Second)
		h.enableAuto(allowed, nil)
		h.Settings().Update(func(s *settings.Settings) { s.AutoReload = enabled })
		h.Poll(context.Background())
		h.Poll(context.Background())
		time.Sleep(200 * time.Millisecond)
		mu.Lock()
		defer mu.Unlock()
		return append([]string{}, calls...)
	}
	if got := run(0, true, true); len(got) != 2 || got[0] != "0" || got[1] != "-1" {
		t.Fatalf("idle card, allowed: calls = %v (want unload, then load keeping it loaded)", got)
	}
	if got := run(80, true, true); len(got) != 0 {
		t.Errorf("busy card: %v", got)
	}
	if got := run(0, false, true); len(got) != 0 {
		t.Errorf("actions off: %v", got)
	}
	if got := run(0, true, false); len(got) != 0 {
		t.Errorf("setting off: %v", got)
	}
}
