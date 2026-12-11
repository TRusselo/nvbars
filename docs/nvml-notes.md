# NVML notes

Probed on a GeForce RTX 3080, driver 620.85, `github.com/NVIDIA/go-nvml` v0.13.5.

| Call | Result on GeForce |
| --- | --- |
| `GetProcessUtilization(since)` | Works: per-PID SM, memory, encoder and decoder %. Only returns PIDs that did work in the window; returns `ERROR_NOT_FOUND` when none did. |
| `GetComputeRunningProcesses` / `GetGraphicsRunningProcesses` | Works, with per-PID memory. The same PID can be in both lists: dedupe by PID. |
| `GetMemoryInfo_v2` | `used` excludes `reserved`. Overhead = used - sum of per-process memory. |
| `GetEncoderSessions` | Works (list of sessions with PID). |
| Temperature, power, enforced limit, fan, clocks, P-state, throttle reasons, PCIe gen/width | All work. |

Build with `CGO_CFLAGS=-Wno-deprecated-declarations` to silence header warnings.
