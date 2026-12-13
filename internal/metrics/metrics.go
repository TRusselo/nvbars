// Package metrics writes a snapshot in the Prometheus text format.
package metrics

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/TRusselo/nvbars/internal/model"
	"github.com/TRusselo/nvbars/internal/ollama"
)

type loadedModel = ollama.Model

var escape = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

func labels(kv ...string) string {
	parts := make([]string, 0, len(kv)/2)
	for i := 0; i < len(kv); i += 2 {
		parts = append(parts, kv[i]+`="`+escape.Replace(kv[i+1])+`"`)
	}
	return "{" + strings.Join(parts, ",") + "}"
}

// Write emits gauges for every card and every container using one, for each
// snapshot given, plus the host's CPU and memory and what each container takes.
func Write(w io.Writer, snaps ...model.Snapshot) {
	gauge := func(name, help string, each func(emit func(value float64, kv ...string))) {
		fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s gauge\n", name, help, name)
		each(func(v float64, kv ...string) {
			fmt.Fprintf(w, "%s%s %s\n", name, labels(kv...), strconv.FormatFloat(v, 'f', -1, 64))
		})
	}
	gpuGauge := func(name, help string, value func(model.GPU) float64) {
		gauge(name, help, func(emit func(float64, ...string)) {
			for _, s := range snaps {
				for _, g := range s.GPUs {
					emit(value(g), "host", s.Host, "gpu", strconv.Itoa(g.Index), "uuid", g.UUID, "name", g.Name)
				}
			}
		})
	}
	gpuGauge("nvbars_gpu_temperature_celsius", "GPU core temperature.", func(g model.GPU) float64 { return float64(g.TempC) })
	gpuGauge("nvbars_gpu_power_watts", "Power draw.", func(g model.GPU) float64 { return g.PowerW })
	gpuGauge("nvbars_gpu_power_limit_watts", "Enforced power limit.", func(g model.GPU) float64 { return g.PowerLimitW })
	gpuGauge("nvbars_gpu_memory_used_bytes", "VRAM in use.", func(g model.GPU) float64 { return float64(g.MemUsed) })
	gpuGauge("nvbars_gpu_memory_total_bytes", "VRAM size.", func(g model.GPU) float64 { return float64(g.MemTotal) })
	gpuGauge("nvbars_gpu_memory_reserved_bytes", "VRAM in use that no process owns (driver reserved).", func(g model.GPU) float64 { return float64(g.Overhead) })
	gpuGauge("nvbars_gpu_utilization_ratio", "Compute utilization, 0-1.", func(g model.GPU) float64 { return float64(g.Util) / 100 })
	gpuGauge("nvbars_gpu_encoder_utilization_ratio", "NVENC utilization, 0-1.", func(g model.GPU) float64 { return float64(g.EncUtil) / 100 })
	gpuGauge("nvbars_gpu_decoder_utilization_ratio", "NVDEC utilization, 0-1.", func(g model.GPU) float64 { return float64(g.DecUtil) / 100 })

	workGauge := func(name, help string, value func(model.Workload) float64) {
		gauge(name, help, func(emit func(float64, ...string)) {
			for _, s := range snaps {
				for _, g := range s.GPUs {
					for _, x := range g.Workloads {
						emit(value(x), "host", s.Host, "uuid", g.UUID, "container", x.Name)
					}
				}
			}
		})
	}
	workGauge("nvbars_container_memory_bytes", "VRAM held by a container.", func(x model.Workload) float64 { return float64(x.Mem) })
	workGauge("nvbars_container_sm_ratio", "Compute used by a container, 0-1.", func(x model.Workload) float64 { return float64(x.SM) / 100 })
	workGauge("nvbars_container_encoder_ratio", "NVENC used by a container, 0-1.", func(x model.Workload) float64 { return float64(x.Enc) / 100 })
	workGauge("nvbars_container_decoder_ratio", "NVDEC used by a container, 0-1.", func(x model.Workload) float64 { return float64(x.Dec) / 100 })
	workGauge("nvbars_container_encoder_sessions", "Open NVENC sessions.", func(x model.Workload) float64 { return float64(x.Sessions) })

	sysGauge := func(name, help string, value func(model.System) (float64, bool)) {
		gauge(name, help, func(emit func(float64, ...string)) {
			for _, s := range snaps {
				if s.System == nil {
					continue
				}
				if v, ok := value(*s.System); ok {
					emit(v, "host", s.Host)
				}
			}
		})
	}
	sysGauge("nvbars_host_cpu_ratio", "Host CPU use across all cores, 0-1.", func(x model.System) (float64, bool) { return x.CPU / 100, x.CPU >= 0 })
	sysGauge("nvbars_host_load1", "Host 1-minute load average.", func(x model.System) (float64, bool) { return x.Load1, true })
	sysGauge("nvbars_host_memory_used_bytes", "Host memory in use, not counting file cache.", func(x model.System) (float64, bool) { return float64(x.MemUsed), true })
	sysGauge("nvbars_host_memory_total_bytes", "Host memory size.", func(x model.System) (float64, bool) { return float64(x.MemTotal), true })

	useGauge := func(name, help string, value func(model.ContainerUse) (float64, bool)) {
		gauge(name, help, func(emit func(float64, ...string)) {
			for _, s := range snaps {
				for _, c := range s.Containers {
					if v, ok := value(c); ok {
						emit(v, "host", s.Host, "container", c.Name)
					}
				}
			}
		})
	}
	useGauge("nvbars_container_cpu_ratio", "Container CPU use across all host cores, 0-1.", func(c model.ContainerUse) (float64, bool) { return c.CPU / 100, c.CPU >= 0 })
	useGauge("nvbars_container_ram_bytes", "Container memory in use, not counting file cache.", func(c model.ContainerUse) (float64, bool) { return float64(c.Mem), true })
}

// WriteInstances emits gauges for Ollama servers and the models loaded in them.
func WriteInstances(w io.Writer, instances []model.Instance) {
	fmt.Fprint(w, "# HELP nvbars_loadedModelup 1 if the Ollama server answered.\n# TYPE nvbars_loadedModelup gauge\n")
	for _, in := range instances {
		up := 0
		if in.OK {
			up = 1
		}
		fmt.Fprintf(w, "nvbars_loadedModelup%s %d\n", labels("instance", in.Name, "host", in.Host), up)
	}
	each := func(name, help string, value func(m loadedModel) float64) {
		fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s gauge\n", name, help, name)
		for _, in := range instances {
			for _, m := range in.Loaded {
				fmt.Fprintf(w, "%s%s %s\n", name, labels("instance", in.Name, "host", in.Host, "gpu", in.GPU, "model", m.Name),
					strconv.FormatFloat(value(m), 'f', -1, 64))
			}
		}
	}
	each("nvbars_loadedModelmodel_loaded", "1 for each model in memory.", func(loadedModel) float64 { return 1 })
	each("nvbars_loadedModelmodel_size_bytes", "Total size of a loaded model.", func(m loadedModel) float64 { return float64(m.Size) })
	each("nvbars_loadedModelmodel_vram_bytes", "Part of a loaded model in video memory.", func(m loadedModel) float64 { return float64(m.SizeVRAM) })
}
