package agent

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/TRusselo/nvbars/internal/docker"
	"github.com/TRusselo/nvbars/internal/gpu"
	"github.com/TRusselo/nvbars/internal/model"
)

type cards []gpu.Device

func (c cards) Collect() ([]gpu.Device, error) { return c, nil }

type lister struct {
	cs  []docker.Container
	err error
}

func (l lister) Containers(context.Context) ([]docker.Container, error) { return l.cs, l.err }

type pids map[uint32]string

func (p pids) Lookup(pid uint32) string { return p[pid] }

const u0 = "GPU-0"

func nvidia(id, name, devices string) docker.Container {
	return docker.Container{ID: id, Name: name, Running: true, Runtime: "nvidia", Env: []string{"NVIDIA_VISIBLE_DEVICES=" + devices}}
}

func TestSnapshot(t *testing.T) {
	stopped := nvidia("d", "stopped", "all")
	stopped.Running = false
	a := &Agent{
		Host: "box",
		GPUs: cards{{Index: 0, UUID: u0, MemTotal: 1000, MemUsed: 700, Processes: []gpu.Process{
			{PID: 1, Mem: 100, SM: 10, Enc: 60, EncSessions: 1},
			{PID: 2, Mem: 200, SM: 5, Enc: 60, EncSessions: 2},
			{PID: 3, Mem: 50},
			{PID: 4, Mem: 25},
		}}},
		Docker: lister{cs: []docker.Container{nvidia("a", "tdarr", "0"), nvidia("b", "immich", "all"), stopped}},
		Procs:  pids{1: "a", 2: "a", 4: "ffffffffffffffffffff"},
	}
	s, err := a.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	g := s.GPUs[0]
	if g.Overhead != 700-375 {
		t.Errorf("overhead = %d", g.Overhead)
	}
	wantW := []model.Workload{
		{Name: "ffffffffffff", Mem: 25, Procs: 1},
		{Name: "host", Mem: 50, Procs: 1},
		// two processes of one container are added up, capped at 100%
		{Name: "tdarr", Mem: 300, SM: 15, Enc: 100, Sessions: 3, Procs: 2},
	}
	if !reflect.DeepEqual(g.Workloads, wantW) {
		t.Errorf("workloads = %+v", g.Workloads)
	}
	wantA := []model.Assigned{
		{Name: "immich", Via: "all", Running: true},
		{Name: "stopped", Via: "all"},
		{Name: "tdarr", Via: "index 0", Running: true, Active: true},
		{Name: "ffffffffffff", Via: "unlisted", Running: true, Active: true},
		{Name: "host", Via: "host", Running: true, Active: true},
	}
	if !reflect.DeepEqual(g.Assigned, wantA) {
		t.Errorf("assigned = %+v", g.Assigned)
	}
}

// nvbars is given every GPU so it can read them; listing it would be noise.
func TestSnapshotHidesItself(t *testing.T) {
	self := nvidia("s", "nvbars", "all")
	self.Self = true
	a := &Agent{Host: "box", GPUs: cards{{UUID: u0}}, Docker: lister{cs: []docker.Container{self, nvidia("b", "immich", "all")}}, Procs: pids{}}
	s, err := a.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := s.GPUs[0].Assigned; !reflect.DeepEqual(got, []model.Assigned{{Name: "immich", Via: "all", Running: true}}) {
		t.Errorf("assigned = %+v", got)
	}
}

func TestSnapshotWithStaleContainers(t *testing.T) {
	a := &Agent{Host: "box",
		GPUs:   cards{{UUID: u0, Processes: []gpu.Process{{PID: 1, Mem: 1}}}},
		Docker: lister{cs: []docker.Container{nvidia("a", "tdarr", "all")}, err: errors.New("timeout")},
		Procs:  pids{1: "a"},
	}
	s, err := a.Snapshot(context.Background())
	if err != nil || s.GPUs[0].Workloads[0].Name != "tdarr" {
		t.Fatalf("snapshot = %+v, %v", s, err)
	}
	if len(s.Warnings) != 1 || !strings.Contains(s.Warnings[0], "last known containers") {
		t.Errorf("warnings = %q", s.Warnings)
	}
}

func TestSnapshotWithoutDocker(t *testing.T) {
	a := &Agent{Host: "box", GPUs: cards{{UUID: u0}}, Docker: lister{err: errors.New("no socket")}, Procs: pids{}}
	s, err := a.Snapshot(context.Background())
	if err != nil || len(s.GPUs) != 1 || len(s.Warnings) != 1 {
		t.Errorf("snapshot = %+v, %v", s, err)
	}
}
