package docker

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestWebUI(t *testing.T) {
	cases := []struct {
		label, network, ip string
		ports              map[string]string
		want               string
	}{
		{"http://[IP]:[PORT:5000]", "bridge", "172.17.0.5", map[string]string{"5000": "5001"}, "http://[IP]:5001"},
		{"http://[IP]:[PORT:11434]/", "bridge", "", nil, "http://[IP]:11434/"},
		{"http://[IP]:[PORT:8080]/", "br0", "192.168.1.40", map[string]string{"8080": "9090"}, "http://192.168.1.40:8080/"},
		{"http://[IP]:[PORT:8123]", "host", "", nil, "http://[IP]:8123"},
	}
	for _, c := range cases {
		if got := WebUI(c.label, c.network, c.ip, c.ports); got != c.want {
			t.Errorf("WebUI(%q, %q) = %q, want %q", c.label, c.network, got, c.want)
		}
	}
}

// With the event stream connected, polls reuse the list until an event.
func TestEventsAvoidRelisting(t *testing.T) {
	var lists atomic.Int32
	events := make(chan string, 4)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /containers/json", func(w http.ResponseWriter, r *http.Request) {
		lists.Add(1)
		json.NewEncoder(w).Encode([]map[string]any{{"Id": "a", "State": "running"}})
	})
	mux.HandleFunc("GET /containers/{id}/json", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"Id": "a", "Name": "/ollama", "Config": map[string]any{
			"Labels": map[string]string{webuiLabel: "http://[IP]:[PORT:11434]/", managedLabel: "dockerman"},
		}})
	})
	mux.HandleFunc("GET /events", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		for {
			select {
			case <-r.Context().Done():
				return
			case ev := <-events:
				w.Write([]byte(`{"Type":"container","Action":"` + ev + `"}` + "\n"))
				w.(http.Flusher).Flush()
			}
		}
	})
	sock := filepath.Join(t.TempDir(), "d.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })

	c := New(sock)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.Watch(ctx)
	waitFor(t, c.watching.Load)

	cs, err := c.Containers(ctx)
	if err != nil || len(cs) != 1 || cs[0].WebUI != "http://[IP]:11434/" || cs[0].Managed != "dockerman" {
		t.Fatalf("containers: %+v %v", cs, err)
	}
	base := lists.Load()
	for range 5 {
		c.Containers(ctx)
	}
	if lists.Load() != base {
		t.Fatalf("listed again without an event: %d -> %d", base, lists.Load())
	}
	events <- "exec_start: sh -c true" // not a container change
	events <- "die"
	waitFor(t, c.dirty.Load)
	c.Containers(ctx)
	if lists.Load() != base+1 {
		t.Fatalf("event did not cause one new list: %d -> %d", base, lists.Load())
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for range 200 {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out")
}
