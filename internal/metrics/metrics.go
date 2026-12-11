// Package metrics writes a snapshot in the Prometheus text format.
package metrics

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/TRusselo/nvbars/internal/model"
)

var escape = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

func labels(kv ...string) string {
	parts := make([]string, 0, len(kv)/2)
	for i := 0; i < len(kv); i += 2 {
		parts = append(parts, kv[i]+`="`+escape.Replace(kv[i+1])+`"`)
	}
	return "{" + strings.Join(parts, ",") + "}"
}

// Write emits gauges for every card and every container using one.
func Write(w io.Writer, s model.Snapshot) {
	gpuGauge := func(name, help string, value func(model.GPU) float64) {
		fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s gauge\n", name, help, name)
		for _, g := range s.GPUs {
			fmt.Fprintf(w, "%s%s %s\n", name,
				labels("host", s.Host, "gpu", strconv.Itoa(g.Index), "uuid", g.UUID, "name", g.Name),
				strconv.FormatFloat(value(g), 'f', -1, 64))
		}
	}
	gpuGauge("nvbars_gpu_temperature_celsius", "GPU core temperature.", func(g model.GPU) float64 { return float64(g.TempC) })
	gpuGauge("nvbars_gpu_power_watts", "Power draw.", func(g model.GPU) float64 { return g.PowerW })
	gpuGauge("nvbars_gpu_power_limit_watts", "Enforced power limit.", func(g model.GPU) float64 { return g.PowerLimitW })
	gpuGauge("nvbars_gpu_memory_used_bytes", "VRAM in use.", func(g model.GPU) float64 { return float64(g.MemUsed) })
	gpuGauge("nvbars_gpu_memory_total_bytes", "VRAM size.", func(g model.GPU) float64 { return float64(g.MemTotal) })
	gpuGauge("nvbars_gpu_utilization_ratio", "Compute utilization, 0-1.", func(g model.GPU) float64 { return float64(g.Util) / 100 })
	gpuGauge("nvbars_gpu_encoder_utilization_ratio", "NVENC utilization, 0-1.", func(g model.GPU) float64 { return float64(g.EncUtil) / 100 })
	gpuGauge("nvbars_gpu_decoder_utilization_ratio", "NVDEC utilization, 0-1.", func(g model.GPU) float64 { return float64(g.DecUtil) / 100 })

	workGauge := func(name, help string, value func(model.Workload) float64) {
		fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s gauge\n", name, help, name)
		for _, g := range s.GPUs {
			for _, x := range g.Workloads {
				fmt.Fprintf(w, "%s%s %s\n", name, labels("host", s.Host, "uuid", g.UUID, "container", x.Name),
					strconv.FormatFloat(value(x), 'f', -1, 64))
			}
		}
	}
	workGauge("nvbars_container_memory_bytes", "VRAM held by a container.", func(x model.Workload) float64 { return float64(x.Mem) })
	workGauge("nvbars_container_sm_ratio", "Compute used by a container, 0-1.", func(x model.Workload) float64 { return float64(x.SM) / 100 })
	workGauge("nvbars_container_encoder_ratio", "NVENC used by a container, 0-1.", func(x model.Workload) float64 { return float64(x.Enc) / 100 })
	workGauge("nvbars_container_decoder_ratio", "NVDEC used by a container, 0-1.", func(x model.Workload) float64 { return float64(x.Dec) / 100 })
	workGauge("nvbars_container_encoder_sessions", "Open NVENC sessions.", func(x model.Workload) float64 { return float64(x.Sessions) })
}
