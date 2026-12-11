# nvbars

A dashboard for NVIDIA GPUs shared between containers. For each card it answers:

- **What can use it?** Containers that are assigned the GPU, and how (UUID, index, or "all").
- **What is using it now?** Processes on the card, mapped back to their containers.
- **How is it split?** Compute, VRAM, encoder and decoder bars with one colour per container.

It also lists the models each [Ollama](https://ollama.com) server has loaded, and can unload, load and pull them. It works across several hosts, is not tied to any one OS, and is read-only until you turn actions on.

## Try it without a GPU

```sh
cd web && bun install && bun run build && cd ..
go run ./cmd/nvbars --demo        # http://localhost:9800, password: demo
```

## Install

See [docs/deploy.md](docs/deploy.md).

![nvbars showing three GPUs with per-container bars (sample data)](docs/screenshot.png)

## What you get

- One card per GPU: temperature, power, fan, clocks, P-state, throttle reason, PCIe link, and about an hour of history.
- Config checks: containers pinned by GPU index, containers that can use every GPU, models partly running on the CPU.
- An HTTP API (`/api/v1/snapshot`, `/api/v1/history`, `/api/v1/lint`) that returns everything the UI shows.
- Prometheus metrics at `/metrics`.

## Development

Needs Go 1.27+, [bun](https://bun.sh) and a C compiler (NVML bindings use cgo).

```sh
CGO_CFLAGS=-Wno-deprecated-declarations go test ./...
cd web && bun run dev             # UI with hot reload; run `nvbars --demo` alongside
```

NVML behaviour on consumer cards is recorded in [docs/nvml-notes.md](docs/nvml-notes.md).

## Not yet

An Unraid dashboard widget, a Home Assistant integration, moving models between instances, container controls, other model runtimes, and AMD/Intel GPUs.

## License

Copyright (C) 2026 TRusselo. [GPL-3.0](LICENSE).
