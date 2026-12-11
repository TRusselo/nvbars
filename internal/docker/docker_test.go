package docker

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// fakeDocker serves the Unraid fixture over a unix socket.
func fakeDocker(t *testing.T, inspects *atomic.Int32) string {
	t.Helper()
	raw, err := os.ReadFile("../../testdata/unraid/containers.json")
	if err != nil {
		t.Fatal(err)
	}
	var cs []map[string]any
	if err := json.Unmarshal(raw, &cs); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /containers/json", func(w http.ResponseWriter, r *http.Request) {
		var list []map[string]any
		for _, c := range cs {
			list = append(list, map[string]any{"Id": c["Id"]})
		}
		json.NewEncoder(w).Encode(list)
	})
	mux.HandleFunc("GET /containers/{id}/json", func(w http.ResponseWriter, r *http.Request) {
		inspects.Add(1)
		for _, c := range cs {
			if c["Id"] == r.PathValue("id") {
				// A real inspect carries unrelated secrets; they must be dropped.
				cfg := c["Config"].(map[string]any)
				cfg["Env"] = append(cfg["Env"].([]any), "DB_PASSWORD=hunter2")
				json.NewEncoder(w).Encode(c)
				return
			}
		}
		http.NotFound(w, r)
	})
	sock := filepath.Join(t.TempDir(), "d.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return sock
}

func TestContainers(t *testing.T) {
	var inspects atomic.Int32
	c := New(fakeDocker(t, &inspects))
	got, err := c.Containers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 11 {
		t.Fatalf("got %d containers, want 11", len(got))
	}
	byName := map[string]Container{}
	for _, x := range got {
		byName[x.Name] = x
		for _, e := range x.Env {
			if !strings.HasPrefix(e, "NVIDIA_") {
				t.Errorf("%s: non-NVIDIA env kept: %s", x.Name, e)
			}
		}
	}
	o, ok := byName["ollama"]
	if !ok || o.Runtime != "runc" || len(o.DeviceRequests) != 1 || !o.Running || o.Icon == "" {
		t.Errorf("ollama parsed wrong: %+v", o)
	}

	// Settings of an existing container never change, so inspect once.
	if _, err := c.Containers(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := inspects.Load(); n != 11 {
		t.Errorf("inspect called %d times, want 11", n)
	}
}

// A busy daemon must not make every container turn into an unknown ID.
func TestKeepsLastListWhenDockerStalls(t *testing.T) {
	var inspects atomic.Int32
	c := New(fakeDocker(t, &inspects))
	if _, err := c.Containers(context.Background()); err != nil {
		t.Fatal(err)
	}
	stalled, cancel := context.WithCancel(context.Background())
	cancel()
	got, err := c.Containers(stalled)
	if err == nil || len(got) != 11 {
		t.Errorf("got %d containers, err %v; want the 11 known ones and an error", len(got), err)
	}
}

func TestSelfLabel(t *testing.T) {
	dockerfile, err := os.ReadFile("../../Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(dockerfile), "LABEL "+selfLabel+"=") {
		t.Errorf("the Dockerfile does not set %s, so nvbars would list itself", selfLabel)
	}
}

func TestRefusesWrites(t *testing.T) {
	var inspects atomic.Int32
	c := New(fakeDocker(t, &inspects))
	req, _ := http.NewRequest(http.MethodPost, "http://docker/containers/x/stop", nil)
	if _, err := c.http.Do(req); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Errorf("POST was not refused: %v", err)
	}
}
