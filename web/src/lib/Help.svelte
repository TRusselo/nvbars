<script>
  // A plain-language guide to every part of the dashboard. Static text only.
</script>

<article class="help">
  <h2>Help</h2>
  <p class="muted">What each part of nvbars shows, and what each setting does.</p>

  <section>
    <h3>The cards</h3>
    <p>There is one card per NVIDIA GPU, grouped by host. Each card has four meters, a usage graph and a list of containers.</p>
    <ul>
      <li><strong>Compute (3D)</strong>: how busy the GPU's processing cores are.</li>
      <li><strong>VRAM</strong>: the card's own memory, split into one coloured segment per container. A grey segment is memory the driver reserves; nvbars shows it because it is real, and it is why VRAM here reads a little higher than <code>nvidia-smi</code>. Empty space is free.</li>
      <li><strong>Encoder / Decoder</strong>: video encode and decode load, split by container the same way.</li>
      <li><strong>Can use this card</strong>: chips for containers configured to be allowed on this GPU (for example through <code>NVIDIA_VISIBLE_DEVICES</code>), with a count of how many are active now. Stopped ones are greyed out and can be hidden in Settings.</li>
      <li><strong>Graph</strong>: recent usage history under the bars.</li>
    </ul>
    <p>Hover or tap a bar segment for exact numbers. Click a bar segment or chip to highlight that container on every card; Clear removes the highlight. The copy button next to a GPU's ID copies its UUID.</p>
    <p class="muted small">A GPU passed through to a virtual machine is invisible to the host, so nvbars cannot show it.</p>
  </section>

  <section>
    <h3>Unraid links</h3>
    <p>Click a container (a bar segment or a chip) to highlight it. The bar that appears above the cards then offers:</p>
    <ul>
      <li><strong>Open web UI</strong>: the address from the container's Unraid web UI setting.</li>
      <li><strong>Edit in Unraid</strong>: opens the container's template in Unraid, for example to change which GPU it uses (<code>NVIDIA_VISIBLE_DEVICES</code>; a card's UUID can be copied from its header). Set Unraid's address in Settings if it is not this page's address.</li>
      <li><strong>Image update available</strong>, when Unraid's last update check found one.</li>
    </ul>
    <p>The update note and exact template lookup need two optional read-only folders in the container (see the template's advanced settings). Without them, links assume Unraid's usual template file name, <code>my-&lt;name&gt;.xml</code>.</p>
  </section>

  <section>
    <h3>Colours</h3>
    <p>Only containers that use or can use a GPU get a colour, and a container keeps the same colour on every card and host. Everything else is grey: the five biggest are named and the rest are grouped as "N other containers". You can change a colour in Settings.</p>
  </section>

  <section>
    <h3>CPU and memory panel</h3>
    <p>The full-width panel above the cards shows the host's CPU and RAM, with each container's share. Models that did not fit in VRAM and spilled into system RAM appear as amber stripes inside the container's RAM segment.</p>
  </section>

  <section>
    <h3>Ollama models</h3>
    <p>Each card lists the models Ollama has loaded on it, how much sits in VRAM, and how long until it unloads, plus a "Downloaded models" list. You can unload a loaded model, load a downloaded one if it fits, and pull a new one. These actions only work when the server is started with <code>NVBARS_ACTIONS=true</code> and you are logged in.</p>
    <h4>Overflow</h4>
    <p>When part of a model is in system RAM instead of VRAM it runs much slower, so nvbars shows an amber banner with the reason:</p>
    <ul>
      <li><strong>Too big for this card</strong>: it would not fit even on an empty card.</li>
      <li><strong>Still blocked</strong>: other things are using the memory it needs.</li>
      <li><strong>Room now</strong>: it would fit today, so reloading it would fix it.</li>
    </ul>
    <p>The banner also lists what shared the card when the model loaded, and marks what has since gone.</p>
    <h4>Automatic reload</h4>
    <p>An opt-in setting. When a spilled model could now fit, nvbars waits 45 seconds, checks there is at least 256 MB of spare room and the card is under 10% busy, then reloads it, keeping the same keep-alive. It tries each model at most once every 10 minutes. It needs actions enabled and a password, and every reload is recorded in Model history.</p>
  </section>

  <section>
    <h3>Model history</h3>
    <p>A log of models loading and unloading, with the card and a reason. When nvbars did it, the reason is certain. Otherwise it is inferred: the idle timeout ran out, another model took its place in the same poll, or it was a request or a restart. Inferred reasons are best guesses.</p>
  </section>

  <section>
    <h3>Settings</h3>
    <ul>
      <li><strong>Graph length, order of bars, show stopped containers, event retention</strong>: display and logging preferences.</li>
      <li><strong>Colours</strong>: override a container's colour.</li>
      <li><strong>Ollama servers</strong>: the servers nvbars asks about loaded models. Name and URL are required. Examples: <code>http://192.168.1.12:11434</code> for Ollama's default port 11434. A badge shows whether each is reachable.</li>
    </ul>
    <p>Changes are saved to <code>/data/settings.json</code> and need the login password. Servers listed from the <code>NVBARS_OLLAMA</code> variable are read-only here; change them in the container's configuration.</p>
    <h4>Docker container name and host name (both optional)</h4>
    <p>nvbars finds which GPU a container uses through Docker. If an Ollama server runs as a Docker container on a host nvbars watches, enter that container's name and its models appear in that container's bar on the right card. With no container name, nvbars can only link the server to a card when its host has exactly one GPU and you fill in the host name. Otherwise the server is listed under "Ollama instances not tied to a card": it is monitored and its models work, they are just not drawn on a card. Ollama that is not in Docker (for example a service on another PC) is in that last group unless that machine runs an nvbars agent.</p>
  </section>

  <section>
    <h3>Access and API keys</h3>
    <p>By default anyone who can reach nvbars can view it; changing settings and running actions needs the login password. In Settings you can also require a login to view the dashboard at all (only possible when a password is set).</p>
    <p>Programs such as the Unraid dashboard widget, Home Assistant or your own scripts use an <strong>API key</strong> instead of the password. Make one in Settings, under "Access and API keys":</p>
    <ul>
      <li><strong>Read only</strong>: can view everything the dashboard shows. Use this for widgets.</li>
      <li><strong>Read + actions</strong>: can also unload, load and pull models, if <code>NVBARS_ACTIONS=true</code>.</li>
    </ul>
    <p>The key is shown once; nvbars stores only a fingerprint of it, so a lost key cannot be recovered, only replaced. A program sends it as <code>Authorization: Bearer nvb_…</code>. Keys can never change settings or make other keys. Revoking a key stops it at once, the list shows when each key was last used, and actions name the key that ran them in the action log.</p>
  </section>

  <section>
    <h3>Several hosts</h3>
    <p>One nvbars is the hub. Other machines run nvbars in agent mode with a token, and the hub lists them in <code>NVBARS_AGENTS</code> as <code>name,url,token</code>, separated by semicolons. The firewall on an agent's machine must allow the hub to reach the agent's port (9800 by default).</p>
  </section>

  <section>
    <h3>Container settings</h3>
    <p>Settings that must exist before nvbars starts are environment variables:</p>
    <ul>
      <li><code>NVBARS_MODE</code>: <code>both</code>, <code>hub</code> or <code>agent</code>. <code>NVBARS_LISTEN</code>: address and port. <code>NVBARS_HOST</code>: this host's display name.</li>
      <li><code>NVBARS_PASSWORD</code>: login password for the web UI. <code>NVBARS_TOKEN</code>: shared secret an agent requires.</li>
      <li><code>NVBARS_ACTIONS</code>: <code>true</code> allows unloading, loading and pulling models. Off by default.</li>
      <li><code>NVBARS_OLLAMA</code>: <code>name,url[,container[,host]]</code> entries separated by semicolons. <code>NVBARS_AGENTS</code>: see above.</li>
      <li><code>NVBARS_SETTINGS</code>, <code>NVBARS_EVENTS_LOG</code>, <code>NVBARS_AUDIT_LOG</code>, <code>NVBARS_KEYS</code>: where settings, model history, the action log and API keys are stored (keys default to <code>apikeys.json</code> beside the settings file). Put them on a persistent volume such as <code>/data</code>, or they are lost when the container is recreated.</li>
      <li><code>NVBARS_DOCKER_SOCKET</code>: path to the Docker socket, mounted read-only. nvbars follows Docker's event stream, so starts and stops show at once and the container list is not re-read on every refresh.</li>
      <li><code>NVBARS_UNRAID_TEMPLATES</code>, <code>NVBARS_UNRAID_UPDATE_STATUS</code>: where the optional Unraid mounts are (default <code>/unraid/templates</code> and <code>/unraid/unraid-update-status.json</code>).</li>
    </ul>
    <p>Prometheus metrics for all hosts are served at <code>/metrics</code>. <code>/healthz</code> answers "ok" while nvbars runs, and the image uses it as its Docker health check.</p>
  </section>
</article>

<style>
  .help { max-width: 760px; display: flex; flex-direction: column; gap: 6px; line-height: 1.55; }
  h2 { font-size: 17px; font-weight: 600; margin: 0; }
  h3 { font-size: 14px; font-weight: 600; margin: 16px 0 4px; }
  h4 { font-size: 13px; font-weight: 600; margin: 10px 0 2px; color: var(--muted); }
  p { margin: 4px 0; }
  ul { margin: 4px 0; padding-left: 20px; display: flex; flex-direction: column; gap: 4px; }
  code { font-family: var(--mono); font-size: 12px; background: var(--raised); padding: 1px 5px; border-radius: 4px; }
  .small { font-size: 12px; }
</style>
