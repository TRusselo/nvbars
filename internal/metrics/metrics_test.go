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

func TestWriteInstancesAndHost(t *testing.T) {
	var b strings.Builder
	Write(&b,
		model.Snapshot{Host: "a", System: &model.System{CPU: 50, MemUsed: 10, MemTotal: 20}, Containers: []model.ContainerUse{{Name: "x", CPU: 25, Mem: 5}, {Name: "y", CPU: -1}}},
		model.Snapshot{Host: "b"})
	WriteInstances(&b, []model.Instance{{Name: "ol", Host: "a", OK: true}})
	out := b.String()
	for _, want := range []string{
		`nvbars_host_cpu_ratio{host="a"} 0.5`,
		`nvbars_container_cpu_ratio{host="a",container="x"} 0.25`,
		`nvbars_ollama_up{instance="ol",host="a"} 1`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(out, `container="y"} -`) {
		t.Error("unknown CPU must be left out, not exported as -0.01")
	}
	if strings.Count(out, "# TYPE nvbars_gpu_power_watts") != 1 {
		t.Error("two hosts must share one TYPE line")
	}
}
