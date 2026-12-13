package lint

import (
	"strings"
	"testing"

	"github.com/TRusselo/nvbars/internal/gpu"
	"github.com/TRusselo/nvbars/internal/model"
	"github.com/TRusselo/nvbars/internal/ollama"
)

func card(idx int, name string, as ...model.Assigned) model.GPU {
	return model.GPU{Device: gpu.Device{Index: idx, Name: name}, Assigned: as}
}

func TestCheck(t *testing.T) {
	snaps := []model.Snapshot{
		{Host: "two", GPUs: []model.GPU{
			card(0, "RTX A", model.Assigned{Name: "immich", Via: "index 0", Running: true}, model.Assigned{Name: "emby", Via: "all", Running: true}),
			card(1, "RTX B", model.Assigned{Name: "emby", Via: "all", Running: true}),
		}},
		// "all" is harmless with a single card
		{Host: "one", GPUs: []model.GPU{card(0, "RTX C", model.Assigned{Name: "plex", Via: "all", Running: true})}},
	}
	instances := []model.Instance{{Name: "ollama-1", Loaded: []ollama.Model{
		{Name: "spilled", Size: 4 << 30, SizeVRAM: 3 << 30},
		{Name: "fits", Size: 1 << 30, SizeVRAM: 1 << 30},
	}}}
	got := Check(snaps, instances)
	if len(got) != 3 {
		t.Fatalf("findings = %+v", got)
	}
	want := []struct{ level, subject, contains string }{
		{"warn", "immich", "by index (0)"},
		{"warn", "spilled", "25% of the model on CPU (1.0 GB)"},
		{"info", "emby", "any card on two"},
	}
	for i, w := range want {
		if got[i].Level != w.level || got[i].Subject != w.subject || !strings.Contains(got[i].Message, w.contains) {
			t.Errorf("finding %d = %+v, want %+v", i, got[i], w)
		}
	}
}

func TestStoppedContainersAreQuiet(t *testing.T) {
	snaps := []model.Snapshot{{Host: "h", GPUs: []model.GPU{card(0, "A", model.Assigned{Name: "old", Via: "index 0"})}}}
	if got := Check(snaps, nil); len(got) != 0 {
		t.Fatalf("findings = %+v", got)
	}
}

func TestUnconfiguredOllama(t *testing.T) {
	snaps := []model.Snapshot{{Host: "h", Containers: []model.ContainerUse{
		{Name: "ollama", Image: "ollama/ollama:latest"},
		{Name: "ollama-2", Image: "docker.io/ollama/ollama"},
		{Name: "ollama-webui", Image: "ghcr.io/open-webui/open-webui:main"},
	}}}
	got := Check(snaps, []model.Instance{{Name: "ollama", Host: "h", Container: "ollama"}})
	if len(got) != 1 || got[0].Subject != "ollama-2" || !strings.Contains(got[0].Message, "not watching") {
		t.Fatalf("findings = %+v", got)
	}
	// An instance with no container name might be any of them: stay quiet.
	if got := Check(snaps, []model.Instance{{Name: "x", Host: "h"}}); len(got) != 0 {
		t.Fatalf("vague instance: %+v", got)
	}
}
