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
| `NVBARS_SETTINGS` | `/data/settings.json` in Docker | Options changed on the Settings page: graph length, bar order, Ollama servers added there, colours. Empty keeps them in memory only. |
| `NVBARS_KEYS` | `apikeys.json` beside the settings file | API keys made on the Settings page (only their SHA-256 fingerprints are stored). |
| `NVBARS_EVENTS_LOG` | `/data/events.jsonl` in Docker | The model history (loaded, unloaded and why). Empty keeps it in memory only. |
| `NVBARS_UNRAID_TEMPLATES` | `/unraid/templates` in Docker | Optional read-only mount of `/boot/config/plugins/dockerMan/templates-user`, so "Edit in Unraid" finds each template by its `<Name>`. |
| `NVBARS_UNRAID_UPDATE_STATUS` | `/unraid/unraid-update-status.json` in Docker | Optional read-only mount of `/var/lib/docker/unraid-update-status.json`, for "image update available". |
| `NVBARS_CONFIG` | | Path to a YAML file ([example](config.example.yaml)); variables override it |

Prometheus metrics for the local cards are at `/metrics`.

## API keys

Programs (an Unraid dashboard widget, Home Assistant, scripts) use API keys instead of the password. Log in, open **Settings → Access and API keys**, name the key and pick a scope:

- **read**: everything the dashboard shows (`GET /api/v1/snapshot`, `/history`, `/events`, `/lint`, `/metrics`, `/settings`).
- **actions**: read, plus `POST /api/v1/actions/{unload,load,pull}` when `NVBARS_ACTIONS=true`.

The key (`nvb_…`) is shown once. Send it as `Authorization: Bearer nvb_…`:

```sh
curl -H "Authorization: Bearer nvb_…" http://192.168.1.12:9800/api/v1/snapshot
```

Keys cannot change settings or manage keys; that needs a login. Revoking a key takes effect at once. Actions done with a key are logged as `key <name> from <address>`. `GET /api/v1/whoami` tells a program whether its key is accepted.

Viewing is open to anyone who can reach nvbars unless **Require a login or an API key to view** is turned on (it needs `NVBARS_PASSWORD`, so you cannot lock yourself out).

## Troubleshooting

**`ERROR: driverInitFileInfo … result=11` / `ERROR: init … result=11` at startup.** Printed once by NVIDIA's `libnvidia-sandboxutils` when it cannot initialise inside a container. NVML carries on without it; if the dashboard shows your cards, ignore it.

**A container has no icon.** nvbars uses the container's `net.unraid.docker.icon` label as is. If that URL no longer works (Unraid may still show its own cached copy), update the Icon URL in the container's template.

## Settings page and model history

Anything that does not have to be in the container's configuration can be changed on the **Settings** page after logging in (set `NVBARS_PASSWORD`): how far back the graphs reach, the order of the bars, whether stopped containers are listed, how long model history is kept, container colours, and extra Ollama servers. Servers given in `NVBARS_OLLAMA` stay read-only there; a name set in both places uses the one from the configuration. Settings are saved in `/data/settings.json`, so keep `/data` on a volume or they are lost with the container.

The **Model history** page lists when each model was loaded or unloaded. Ollama does not report why a model left, so nvbars infers it: an expired keep-alive timer is an *idle timeout*, a model that left while another arrived was *evicted to make room*, and anything else is a *request or restart*. Only unloads and loads done from nvbars are marked as certain.

## CPU, memory and Docker use

Each host also shows its CPU and memory, with each running container's share as a coloured segment (read from the Docker API, read-only). The *Overflow* bar shows models that did not fit in video memory and run from RAM. The `/metrics` endpoint (on the hub, covering every host) also exports these, plus Ollama server and model gauges (`nvbars_ollama_*`).

## Automatic reload of overflowed models

A model that did not fit in video memory when it loaded stays partly on the CPU even after the card has room again. With **Reload models that spilled into RAM** switched on (Settings, needs `NVBARS_ACTIONS=true` and a password), nvbars unloads such a model and loads it again once the room has lasted about 45 seconds and the card's compute use is under 10%. It reloads each model at most once per 10 minutes, and retries only if the card has gained room since the last attempt. A model set to stay loaded is loaded with keep-alive `-1` again. The reload uses Ollama's default context size, and anything running on that model at that moment is interrupted. Each reload is written to the audit log and shown in the model history.
