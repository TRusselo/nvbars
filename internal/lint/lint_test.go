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
			card(0, "RTX A", model.Assigned{Name: "immich", Via: "index 0"}, model.Assigned{Name: "emby", Via: "all"}),
			card(1, "RTX B", model.Assigned{Name: "emby", Via: "all"}),
		}},
		// "all" is harmless with a single card
		{Host: "one", GPUs: []model.GPU{card(0, "RTX C", model.Assigned{Name: "plex", Via: "all"})}},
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
