### NEW - UNDER DEVELOPMENT 
##### PRs welcome - human and AI - FRs welcome in issue section.

# <img width="64" height="64" alt="icon" src="https://github.com/user-attachments/assets/4cdf7655-682a-4d1c-9647-0a3ff713401d" /> nvbars

A dashboard for NVIDIA GPUs shared between containers. For each card it answers:

- **What can use it?** Containers that are assigned the GPU, and how (UUID, index, or "all").
- **What is using it now?** Processes on the card, mapped back to their containers.
- **How is it split?** Compute, VRAM, encoder and decoder bars with one colour per container.

It also lists the models each [Ollama](https://ollama.com) server has loaded, and can unload, load and pull them. It works across several hosts, is not tied to any one OS, and is read-only until you turn actions on.

[<img src="https://github.com/user-attachments/assets/2d889b1b-d810-42e5-834c-73a92b9e0966" width="25%">](https://buymeacoffee.com/hfaumogyb)   

## Try it without a GPU

```sh
cd web && bun install && bun run build && cd ..
go run ./cmd/nvbars --demo        # http://localhost:9800, password: demo
```

## Install

UNRAID: install via Community Apps

BUILD: See [docs/deploy.md](docs/deploy.md).

v0.1.0 actual
<img width="1401" height="1095" alt="Screenshot_20261213_025048" src="https://github.com/user-attachments/assets/618a0cd4-179e-4b6e-8bb8-37cfb1e5531a" />

mockup:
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

An Unraid dashboard widget, a Home Assistant integration, moving models between instances, reload unloaded models, move models from CPU/Mem to GPU/Vram when GPU frees up, more actions, more history, more config warnings and suggestions, container controls, other model runtimes, expand API, and AMD/Intel GPUs.

## License

Copyright (C) 2026 TRusselo. [GPL-3.0](LICENSE).
