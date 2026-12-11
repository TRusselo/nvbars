package hub

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TRusselo/nvbars/internal/auth"
	"github.com/TRusselo/nvbars/internal/gpu"
	"github.com/TRusselo/nvbars/internal/model"
)

type source struct{ snap model.Snapshot }

func (s source) Name() string                                     { return s.snap.Host }
func (s source) Snapshot(context.Context) (model.Snapshot, error) { return s.snap, nil }

func fakeOllama(t *testing.T, posts *atomic.Int32) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ps":
			io.WriteString(w, `{"models":[{"name":"m:1b","size":100,"size_vram":100}]}`)
		case "/api/tags":
			io.WriteString(w, `{"models":[{"name":"m:1b","size":100}]}`)
		default:
			posts.Add(1)
			io.WriteString(w, `{"status":"success"}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

type fixture struct {
	url    string
	client *http.Client
	posts  *atomic.Int32
	audit  string
}

func setup(t *testing.T, tier1 bool) fixture {
	posts := &atomic.Int32{}
	snap := model.Snapshot{Host: "box", GPUs: []model.GPU{
		{Device: gpu.Device{UUID: "GPU-idle", Index: 0}, Assigned: []model.Assigned{{Name: "ollama", Via: "all"}}},
		{Device: gpu.Device{UUID: "GPU-busy", Index: 1, MemUsed: 50},
			Workloads: []model.Workload{{Name: "ollama", Mem: 40}},
			Assigned:  []model.Assigned{{Name: "ollama", Via: "all", Active: true}}},
	}}
	audit := filepath.Join(t.TempDir(), "audit.jsonl")
	h := New([]Source{source{snap}}, []InstanceConfig{{Name: "ol", URL: fakeOllama(t, posts), Container: "ollama"}}, time.Second)
	h.Poll(context.Background())
	srv := httptest.NewServer(NewServer(h, auth.New("secret"), Options{WorkloadActions: tier1, AuditPath: audit}))
	t.Cleanup(srv.Close)
	jar, _ := cookiejar.New(nil)
	return fixture{srv.URL, &http.Client{Jar: jar}, posts, audit}
}

func (f fixture) post(t *testing.T, path, body string) int {
	t.Helper()
	res, err := f.client.Post(f.url+path, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

const unload = `{"instance":"ol","model":"m:1b"}`

func TestSnapshotAPI(t *testing.T) {
	f := setup(t, false)
	res, err := f.client.Get(f.url + "/api/v1/snapshot")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var s struct {
		State
		Authed bool
	}
	if err := json.NewDecoder(res.Body).Decode(&s); err != nil {
		t.Fatal(err)
	}
	if len(s.GPUs) != 2 || s.Authed {
		t.Fatalf("state = %+v", s)
	}
	// The instance is placed on the card its container is actually using,
	// not merely the first card it is allowed on.
	if len(s.Instances) != 1 || s.Instances[0].GPU != "GPU-busy" || !s.Instances[0].OK {
		t.Errorf("instances = %+v", s.Instances)
	}
	if s.Colors["ollama"] == "" {
		t.Error("no colour for ollama")
	}
}

func TestActionsNeedLogin(t *testing.T) {
	f := setup(t, true)
	if code := f.post(t, "/api/v1/actions/unload", unload); code != http.StatusUnauthorized {
		t.Errorf("without login: %d", code)
	}
	if code := f.post(t, "/api/v1/login", `{"password":"wrong"}`); code != http.StatusUnauthorized {
		t.Errorf("bad password: %d", code)
	}
	if f.posts.Load() != 0 {
		t.Error("an action reached ollama")
	}
}

func TestActionsOffByDefault(t *testing.T) {
	f := setup(t, false)
	if code := f.post(t, "/api/v1/login", `{"password":"secret"}`); code != http.StatusOK {
		t.Fatalf("login: %d", code)
	}
	if code := f.post(t, "/api/v1/actions/unload", unload); code != http.StatusForbidden {
		t.Errorf("tier off: %d", code)
	}
	if f.posts.Load() != 0 {
		t.Error("an action reached ollama")
	}
}

func TestUnloadIsAudited(t *testing.T) {
	f := setup(t, true)
	f.post(t, "/api/v1/login", `{"password":"secret"}`)
	if code := f.post(t, "/api/v1/actions/unload", unload); code != http.StatusOK {
		t.Fatalf("unload: %d", code)
	}
	if f.posts.Load() != 1 {
		t.Errorf("ollama got %d posts", f.posts.Load())
	}
	b, err := os.ReadFile(f.audit)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"action":"unload"`, `"instance":"ol"`, `"model":"m:1b"`, `"result":"ok"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("audit log lacks %s: %s", want, b)
		}
	}
}

func TestBadActions(t *testing.T) {
	f := setup(t, true)
	f.post(t, "/api/v1/login", `{"password":"secret"}`)
	for path, body := range map[string]string{
		"/api/v1/actions/delete": unload,
		"/api/v1/actions/unload": `{"instance":"nope","model":"m"}`,
		"/api/v1/actions/load":   `{"instance":"ol","model":""}`,
	} {
		if code := f.post(t, path, body); code < 400 || code >= 500 {
			t.Errorf("%s %s: %d", path, body, code)
		}
	}
}

func TestCrossOriginPostRefused(t *testing.T) {
	f := setup(t, true)
	f.post(t, "/api/v1/login", `{"password":"secret"}`)
	req, _ := http.NewRequest("POST", f.url+"/api/v1/actions/unload", strings.NewReader(unload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	res, err := f.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden || f.posts.Load() != 0 {
		t.Errorf("cross-origin: %d, posts %d", res.StatusCode, f.posts.Load())
	}
}

func TestAgentAPINeedsToken(t *testing.T) {
	snap := model.Snapshot{Host: "far"}
	srv := httptest.NewServer(AgentHandler(source{snap}, "tok"))
	defer srv.Close()
	if _, err := Remote("far", srv.URL, "wrong").Snapshot(context.Background()); err == nil {
		t.Error("wrong token accepted")
	}
	got, err := Remote("renamed", srv.URL, "tok").Snapshot(context.Background())
	if err != nil || got.Host != "renamed" {
		t.Errorf("snapshot = %+v, %v", got, err)
	}
}
