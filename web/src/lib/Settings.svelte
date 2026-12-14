{#snippet badge(name)}
  {@const st = statusOf(name)}
  {#if st}
    <span class="status" class:down={!st.ok}>{st.ok ? `reachable · ${st.downloaded.length} models` : 'unreachable: check the address and port'}</span>
  {/if}
{/snippet}

<script>
  import { api } from './api.js';
  import ApiKeys from './ApiKeys.svelte';

  let { authed, loginEnabled, actions, colors, instances = [], onlogin, onsaved } = $props();

  let cfg = $state(null);
  let draft = $state(null);
  let msg = $state('');
  let err = $state('');
  let adding = $state({ name: '', url: '', container: '', host: '' });

  async function load() {
    try {
      const got = await api('settings');
      draft = {
        historyMinutes: got.historyMinutes, eventDays: got.eventDays, sort: got.sort,
        showStopped: got.showStopped, autoReload: got.autoReload, unraidUrl: got.unraidUrl ?? '', ollama: structuredClone(got.ollama), colors: structuredClone(got.colors)
      };
      cfg = got;
    } catch (e) {
      err = e.message;
    }
  }
  $effect(() => {
    authed; // reload when logging in or out: URLs are only sent to a logged-in viewer
    load();
  });

  const HISTORY = [[5, '5 minutes'], [15, '15 minutes'], [30, '30 minutes'], [60, '1 hour'], [180, '3 hours'], [360, '6 hours'], [720, '12 hours'], [1440, '24 hours']];
  const EVENTS = [[1, '1 day'], [7, '7 days'], [30, '30 days'], [90, '90 days'], [365, '1 year']];

  async function save(patch) {
    msg = err = '';
    try {
      await api('settings', patch, 'PUT');
      msg = 'Saved.';
      await load();
      onsaved?.();
    } catch (e) {
      err = e.message;
    }
  }

  async function addServer(event) {
    event.preventDefault();
    const next = [...draft.ollama, { ...adding }];
    await save({ ollama: next });
    if (!err) adding = { name: '', url: '', container: '', host: '' };
  }
  // The server being edited, by its name when the edit started.
  let editing = $state(null);
  const edit = (o) => (editing = { was: o.name, name: o.name, url: o.url, container: o.container ?? '', host: o.host ?? '' });
  async function saveEdit(event) {
    event.preventDefault();
    const { was, ...next } = editing;
    await save({ ollama: draft.ollama.map((o) => (o.name === was ? next : o)) });
    if (!err) editing = null;
  }
  const statusOf = (name) => instances.find((i) => i.name === name);

  const removeServer = (name) => save({ ollama: draft.ollama.filter((o) => o.name !== name) });

  let names = $derived(Object.keys(colors).filter((n) => n !== 'host').sort((a, b) => a.localeCompare(b)));
  let dirty = $derived(
    !!cfg && (draft.historyMinutes !== cfg.historyMinutes || draft.eventDays !== cfg.eventDays || draft.sort !== cfg.sort || draft.showStopped !== cfg.showStopped || draft.autoReload !== cfg.autoReload || draft.unraidUrl !== (cfg.unraidUrl ?? ''))
  );
</script>

<section class="panel">
  <h2>Settings</h2>
  {#if !cfg}
    <p class="muted">{err || 'Loading…'}</p>
  {:else}
    {#if !cfg.persistent}
      <p class="banner warn">These are kept in memory only, so they reset when nvbars restarts. Set <code>NVBARS_SETTINGS</code> (the image does this by default, with <code>/data</code> as a volume).</p>
    {/if}
    {#if !authed}
      <p class="banner">
        <span>{loginEnabled ? 'Log in to change settings.' : 'Set NVBARS_PASSWORD to be able to change settings from here.'}</span>
        {#if loginEnabled}<button class="end" onclick={onlogin}>Log in</button>{/if}
      </p>
    {/if}

    <fieldset disabled={!authed}>
      <legend>Display</legend>
      <label>
        <span>Graph history</span>
        <select bind:value={draft.historyMinutes}>{#each HISTORY as [v, l]}<option value={v}>{l}</option>{/each}</select>
        <small class="muted">How far back the graphs reach. Kept in memory, so a restart starts them empty.</small>
      </label>
      <label>
        <span>Order of bars</span>
        <select bind:value={draft.sort}>
          <option value="usage">Biggest VRAM first</option>
          <option value="name">By name</option>
        </select>
        <small class="muted">The same order is used in every bar of a card.</small>
      </label>
      <label class="check">
        <input type="checkbox" bind:checked={draft.showStopped} />
        <span>Show stopped containers under “Can use this card” (greyed out)</span>
      </label>
    </fieldset>

    <fieldset disabled={!authed}>
      <legend>Models</legend>
      <label class="check">
        <input type="checkbox" bind:checked={draft.autoReload} disabled={!actions} />
        <span>Reload models that spilled into RAM once the card has room</span>
      </label>
      <small class="muted">
        {#if actions}
          nvbars unloads the model and loads it again after the room has lasted about a minute and the card is idle (under 10% compute), at most once per 10 minutes per model. A model set to stay loaded stays loaded. The reload resets its context size to Ollama's default, and anything running on that model at that moment is interrupted.
        {:else}
          Needs workload actions turned on (NVBARS_ACTIONS=true) and a password, because it unloads and loads models.
        {/if}
      </small>
    </fieldset>

    <fieldset disabled={!authed}>
      <legend>Unraid</legend>
      <label>
        <span>Unraid web address</span>
        <input bind:value={draft.unraidUrl} placeholder={`${location.protocol}//${location.hostname}`} aria-label="Unraid web address" />
        <small class="muted">Where “Edit in Unraid” links go. Leave empty if Unraid is at this page's address on the normal port.</small>
      </label>
    </fieldset>

    <fieldset disabled={!authed}>
      <legend>Model history</legend>
      <label>
        <span>Keep events for</span>
        <select bind:value={draft.eventDays}>{#each EVENTS as [v, l]}<option value={v}>{l}</option>{/each}</select>
      </label>
    </fieldset>

    {#if authed}
      <div class="actions">
        <button disabled={!dirty} onclick={() => save({ historyMinutes: draft.historyMinutes, eventDays: draft.eventDays, sort: draft.sort, showStopped: draft.showStopped, autoReload: draft.autoReload, unraidUrl: draft.unraidUrl })}>Save</button>
        {#if msg}<span class="good">{msg}</span>{/if}
        {#if err}<span class="warn" role="alert">{err}</span>{/if}
      </div>
    {/if}

    {#if authed}
      <ApiKeys requireKey={cfg.requireKey} {loginEnabled} onchange={(on) => save({ requireKey: on })} />
    {/if}

    <fieldset disabled={!authed}>
      <legend>Ollama servers</legend>
      <ul class="servers">
        {#each cfg.fixed as o (o.name)}
          <li>
            <span><strong>{o.name}</strong> <span class="muted mono small">{o.url}</span></span>
            {@render badge(o.name)}
            <span class="muted small">{o.container ? 'container ' + o.container : ''} · set in the container's configuration</span>
          </li>
        {/each}
        {#each draft.ollama as o (o.name)}
          {#if editing?.was === o.name}
            <li class="editing">
              <form onsubmit={saveEdit}>
                <input bind:value={editing.name} aria-label="Name" required pattern="[A-Za-z0-9][A-Za-z0-9._\-]*" />
                <input bind:value={editing.url} aria-label="URL" required />
                <input bind:value={editing.container} placeholder="Docker container name (optional)" aria-label="Docker container name" />
                <input bind:value={editing.host} placeholder="Host name (optional)" aria-label="Host name" />
                <span class="row">
                  <button type="submit">Save</button>
                  <button type="button" onclick={() => (editing = null)}>Cancel</button>
                </span>
              </form>
            </li>
          {:else}
            <li>
              <span><strong>{o.name}</strong> <span class="muted mono small">{o.url || 'hidden until you log in'}</span></span>
              {@render badge(o.name)}
              <span class="muted small">{o.container ? 'container ' + o.container : 'no container set'}{o.host ? ' · host ' + o.host : ''}</span>
              {#if authed}
                <button class="small-btn" onclick={() => edit(o)}>Edit</button>
                <button class="small-btn" onclick={() => removeServer(o.name)}>Remove</button>
              {/if}
            </li>
          {/if}
        {/each}
        {#if !cfg.fixed.length && !draft.ollama.length}<li class="muted">None yet.</li>{/if}
      </ul>
      {#if authed}
        <form onsubmit={addServer}>
          <input bind:value={adding.name} placeholder="Name, e.g. ollama-2" aria-label="Name" required pattern="[A-Za-z0-9][A-Za-z0-9._\-]*" />
          <input bind:value={adding.url} placeholder="URL, e.g. http://192.168.1.12:11434" aria-label="URL" required />
          <input bind:value={adding.container} placeholder="Docker container name (optional: links it to a card)" aria-label="Docker container name" />
          <input bind:value={adding.host} placeholder="Host name (optional)" aria-label="Host name" />
          <button type="submit">Add</button>
        </form>
        <small class="muted">Only the name and URL are needed. The Docker container name is optional: it lets nvbars place this server under the card that container uses, so its models show in that container's bar. Leave it empty for a server that isn't a Docker container on a host nvbars watches (for example a remote PC); it is still listed and its models still work. <a href="#/help">More in Help</a>.</small>
      {/if}
    </fieldset>

    <fieldset disabled={!authed}>
      <legend>Colours</legend>
      <p class="muted small">Containers that use or can use a GPU keep one colour on every card and host. Change one if two look alike. Other containers are shown in grey.</p>
      <div class="swatches">
        {#each names as n (n)}
          <label class="swatch">
            <input
              type="color"
              value={cfg.colors[n] ?? colors[n]}
              onchange={(e) => save({ colors: { [n]: e.currentTarget.value } })}
              aria-label="Colour of {n}"
            />
            <span>{n}</span>
          </label>
        {/each}
      </div>
    </fieldset>
  {/if}
</section>

<style>
  h2 { font-size: 17px; font-weight: 600; }
  fieldset { border: 1px solid var(--line); border-radius: 10px; padding: 12px 14px; display: flex; flex-direction: column; gap: 12px; margin: 0; min-width: 0; }
  fieldset:disabled { opacity: 0.7; }
  legend { color: var(--muted); font-size: 12px; padding: 0 6px; }
  label { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 12px; }
  label > span { width: 130px; }
  label.check > span { width: auto; }
  small { font-size: 12px; }
  select { background: var(--bg); color: inherit; border: 1px solid #2c3240; border-radius: 8px; padding: 6px 8px; font: inherit; }
  .banner { margin: 0; display: flex; align-items: center; gap: 12px; padding: 10px 14px; border-radius: 10px; background: var(--raised); border: 1px solid var(--line); }
  .end { margin-left: auto; }
  .actions { display: flex; gap: 12px; align-items: center; }
  .good { color: var(--good); }
  code { font-family: var(--mono); font-size: 12px; }
  .servers { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 8px; }
  .servers li { display: flex; flex-wrap: wrap; gap: 4px 14px; align-items: center; padding: 8px 10px; background: var(--raised); border-radius: 8px; }
  .servers li > :last-child { margin-left: auto; }
  .servers li > .small-btn:nth-last-child(2) { margin-left: auto; }
  .servers li > .small-btn:last-child { margin-left: 0; }
  .status { font-size: 12px; color: var(--good); }
  .status.down { color: var(--warn); }
  li.editing { display: block; }
  li.editing form { display: grid; grid-template-columns: repeat(auto-fit, minmax(170px, 1fr)); gap: 8px; }
  .row { display: flex; gap: 8px; }
  .small-btn { font-size: 12px; padding: 3px 10px; min-height: 28px; }
  form { display: grid; grid-template-columns: repeat(auto-fit, minmax(190px, 1fr)); gap: 8px; }
  form button { justify-self: start; }
  .swatches { display: grid; grid-template-columns: repeat(auto-fill, minmax(190px, 1fr)); gap: 8px 14px; }
  .swatch { gap: 8px; flex-wrap: nowrap; }
  .swatch span { width: auto; overflow: hidden; text-overflow: ellipsis; }
  input[type='color'] { width: 34px; height: 26px; padding: 0; border-radius: 6px; background: none; }
  input[type='checkbox'] { width: 16px; height: 16px; }
</style>
