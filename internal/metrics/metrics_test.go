package metrics

import (
	"strings"
	"testing"

	"github.com/TRusselo/nvbars/internal/gpu"
	"github.com/TRusselo/nvbars/internal/model"
)

func TestWrite(t *testing.T) {
	var b strings.Builder
	Write(&b, model.Snapshot{Host: "box", GPUs: []model.GPU{{
		Device:    gpu.Device{UUID: "GPU-x", Name: `A "quoted" card`, TempC: 59, Util: 33},
		Workloads: []model.Workload{{Name: "tdarr", Mem: 1024}},
	}}})
	for _, want := range []string{
		`nvbars_gpu_temperature_celsius{host="box",gpu="0",uuid="GPU-x",name="A \"quoted\" card"} 59`,
		`nvbars_gpu_utilization_ratio{host="box",gpu="0",uuid="GPU-x",name="A \"quoted\" card"} 0.33`,
		`nvbars_container_memory_bytes{host="box",uuid="GPU-x",container="tdarr"} 1024`,
		"# TYPE nvbars_gpu_power_watts gauge",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("missing %s in:\n%s", want, b.String())
		}
	}
}
