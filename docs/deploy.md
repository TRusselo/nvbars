# Deploying nvbars

Run one container on each machine with an NVIDIA GPU. One of them also serves the UI.

Requirements: the NVIDIA driver and the NVIDIA Container Toolkit (on Unraid, the "Nvidia Driver" plugin).

## Build

```sh
docker build -t nvbars .
```

## Run (one machine: agent + hub)

```sh
docker run -d --name nvbars \
  --gpus all \
  --pid=host \
  -p 9800:9800 \
  -v /var/run/docker.sock:/var/run/docker.sock:ro \
  -v nvbars-data:/data \
  -e NVBARS_HOST=myserver \
  -e NVBARS_OLLAMA="ollama,http://192.168.1.10:11434,ollama" \
  nvbars
```

Then open `http://<server>:9800`.

| Flag | Why |
| --- | --- |
| `--gpus all` | Gives access to NVML. With `--runtime=nvidia` instead, also set `-e NVIDIA_VISIBLE_DEVICES=all`. |
| `--pid=host` | NVML reports host process IDs; without this they cannot be matched to containers. |
| `docker.sock` | Read to get container names and GPU settings. |

**About the Docker socket:** access to it is effectively root on the host, and mounting it `:ro` does **not** limit what can be sent through it. nvbars' Docker client refuses everything except `GET` requests, and keeps only the `NVIDIA_*` environment variables of each container. If you want that limit enforced outside nvbars, put a socket proxy in front of it.

## Unraid

nvbars is not in Community Apps yet, and no image is published. Until then, build one on the server and use the template:

```sh
docker build -t ghcr.io/trusselo/nvbars:latest https://github.com/TRusselo/nvbars.git
wget -O /boot/config/plugins/dockerMan/templates-user/my-nvbars.xml \
  https://raw.githubusercontent.com/TRusselo/nvbars/main/templates/nvbars.xml
```

In the **Docker** tab choose **Add Container**, pick **nvbars** under Template, fill in your Ollama server if you have one, and press **Apply**.

## More than one machine

On each extra machine, run an agent with a shared token:

```sh
docker run -d --name nvbars-agent --gpus all --pid=host -p 9800:9800 \
  -v /var/run/docker.sock:/var/run/docker.sock:ro \
  -e NVBARS_MODE=agent -e NVBARS_HOST=desktop -e NVBARS_TOKEN=<long-random-string> \
  nvbars
```

and point the hub at it:

```sh
-e NVBARS_AGENTS="desktop,http://desktop.lan:9800,<long-random-string>"
```

Agent traffic is plain HTTP, so keep it on a trusted network.

## Turning actions on

nvbars is read-only until you set **both**:

```sh
-e NVBARS_ACTIONS=true -e NVBARS_PASSWORD=<password>
```

That allows loading, unloading and pulling Ollama models after logging in. Every action is appended to `/data/audit.jsonl`.

The dashboard itself (GPU stats, container and model names) is visible without logging in. Do not expose port 9800 to the internet.

## Settings

| Variable | Default | Meaning |
| --- | --- | --- |
| `NVBARS_MODE` | `both` | `agent`, `hub` or `both` |
| `NVBARS_LISTEN` | `:9800` | Listen address |
| `NVBARS_HOST` | hostname | This machine's name in the UI |
| `NVBARS_TOKEN` | | Token a hub must send to read this agent. Required in `agent` mode. |
| `NVBARS_AGENTS` | | Other agents: `name,url,token;…` |
| `NVBARS_OLLAMA` | | Ollama servers: `name,url[,container[,host]];…` |
| `NVBARS_ACTIONS` | `false` | Allow load / unload / pull |
| `NVBARS_PASSWORD` | | Login password for actions |
| `NVBARS_AUDIT_LOG` | `/data/audit.jsonl` in Docker | Where actions are recorded |
| `NVBARS_CONFIG` | | Path to a YAML file ([example](config.example.yaml)); variables override it |

Prometheus metrics for the local cards are at `/metrics`.

## Troubleshooting

**`ERROR: driverInitFileInfo … result=11` / `ERROR: init … result=11` at startup.** Printed once by NVIDIA's `libnvidia-sandboxutils` when it cannot initialise inside a container. NVML carries on without it; if the dashboard shows your cards, ignore it.

**A container has no icon.** nvbars uses the container's `net.unraid.docker.icon` label as is. If that URL no longer works (Unraid may still show its own cached copy), update the Icon URL in the container's template.
