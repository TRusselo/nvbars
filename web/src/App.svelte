<script>
  import Card from './lib/Card.svelte';
  import Models from './lib/Models.svelte';
  import System from './lib/System.svelte';
  import Events from './lib/Events.svelte';
  import Settings from './lib/Settings.svelte';
  import Help from './lib/Help.svelte';
  import Tip from './lib/Tip.svelte';
  import { api } from './lib/api.js';

  const POLL_MS = 2000;
  const HISTORY_MS = 8000;

  let data = $state.raw(null);
  let history = $state.raw({});
  let offline = $state(false);
  let locked = $state(false); // viewing needs a login and we have none
  let focus = $state(null);
  let host = $state(null);
  let vramFree = $state(true);
  let error = $state('');
  let password = $state('');
  let loginError = $state('');
  let dialog;
  let waiting = null; // action to run once logged in

  async function refresh() {
    try {
      data = await api('snapshot');
      offline = locked = false;
    } catch (e) {
      if (e.status === 401) {
        locked = true;
        data = null;
      } else {
        offline = true;
      }
    }
  }

  async function refreshHistory() {
    if (!data) return;
    try {
      history = await api('history');
    } catch {
      // keep the graphs we have
    }
  }

  // The page is one of three, chosen by the part of the address after #.
  let page = $state(pageOf(location.hash));
  function pageOf(hash) {
    return hash === '#/events' ? 'events' : hash === '#/settings' ? 'settings' : hash === '#/help' ? 'help' : 'dashboard';
  }
  $effect(() => {
    const onhash = () => (page = pageOf(location.hash));
    window.addEventListener('hashchange', onhash);
    return () => window.removeEventListener('hashchange', onhash);
  });

  // Draw the graphs against the time of the latest reading, so they scroll.
  let now = $derived(data ? new Date(data.time).getTime() : Date.now());
  let prefs = $derived(data?.prefs ?? { historyMinutes: 60, sort: 'usage', showStopped: true, autoReload: false, unraidUrl: '' });
  const usageOf = (host) => new Map((data?.systems.find((s) => s.host === host)?.containers ?? []).map((c) => [c.name, c]));
  // Unraid's extras for the highlighted container: web UI, template editor, update note.
  let focusInfo = $derived.by(() => {
    if (!focus || !data) return null;
    for (const g of data.gpus) {
      const a = g.assigned.find((x) => x.name === focus);
      if (a) return a;
    }
    for (const sys of data.systems) {
      const c = sys.containers?.find((x) => x.name === focus);
      if (c) return c;
    }
    return null;
  });
  const unraidBase = () => (prefs.unraidUrl || `${location.protocol}//${location.hostname}`).replace(/\/+$/, '');
  // [IP] in a web UI label means the server's own address: the one this page came from.
  const webuiHref = (w) => w.replaceAll('[IP]', location.hostname);
  const editHref = (t) => unraidBase() + '/Docker/UpdateContainer?xmlTemplate=' + encodeURIComponent('edit:' + t);
  let systems = $derived(data ? data.systems.filter((s) => !host || s.host === host) : []);

  $effect(() => {
    refresh().then(refreshHistory);
    const a = setInterval(refresh, POLL_MS);
    const b = setInterval(refreshHistory, HISTORY_MS);
    return () => {
      clearInterval(a);
      clearInterval(b);
    };
  });

  // Returns true if the action was accepted.
  async function act(action, instance, model) {
    error = '';
    if (!data.authed) {
      waiting = [action, instance, model];
      dialog.showModal();
      return false;
    }
    try {
      await api('actions/' + action, { instance, model });
      return true;
    } catch (e) {
      error = `Could not ${action} ${model} on ${instance}: ${e.message}`;
      return false;
    } finally {
      await refresh();
    }
  }

  async function login(event) {
    event.preventDefault();
    loginError = '';
    try {
      await api('login', { password });
    } catch (e) {
      loginError = e.message;
      return;
    }
    password = '';
    dialog.close();
    await refresh();
    await refreshHistory();
    const next = waiting;
    waiting = null;
    if (next) await act(...next);
  }

  async function logout() {
    await api('logout', {});
    await refresh();
    await refreshHistory();
  }

  // Buttons show when actions are switched on and a password exists to guard them.
  let actions = $derived(!!data && data.actions && data.loginEnabled);
  let cards = $derived(data ? data.gpus.filter((g) => !host || g.host === host) : []);
  let unplaced = $derived(
    data ? data.instances.filter((i) => (!host || i.host === host) && !data.gpus.some((g) => g.uuid === i.gpu)) : []
  );
</script>

<main>
  <header>
    <div>
      <h1>nvbars</h1>
      <p class="muted">
        {#if data}
          {data.gpus.length} {data.gpus.length === 1 ? 'GPU' : 'GPUs'} on {data.hosts.length}
          {data.hosts.length === 1 ? 'host' : 'hosts'} · click a container to highlight it everywhere
        {:else}
          {locked ? "Locked" : "Connecting…"}
        {/if}
      </p>
    </div>
    <nav class="pages" aria-label="Pages">
      <a href="#/" aria-current={page === 'dashboard' ? 'page' : undefined}>Dashboard</a>
      <a href="#/events" aria-current={page === 'events' ? 'page' : undefined}>Model history</a>
      <a href="#/settings" aria-current={page === 'settings' ? 'page' : undefined}>Settings</a>
      <a href="#/help" aria-current={page === 'help' ? 'page' : undefined}>Help</a>
    </nav>
    {#if data}
      <nav aria-label="Hosts">
        <button class="pill" aria-pressed={!host} onclick={() => (host = null)}>All hosts</button>
        {#each data.hosts as h (h.name)}
          <button class="pill" class:down={!h.ok} aria-pressed={host === h.name} onclick={() => (host = h.name)}>
            {h.name}{h.ok ? '' : ' · offline'}
          </button>
        {/each}
        <span class="badge" class:on={actions}>{actions ? 'Actions: on' : 'Read-only'}</span>
        {#if data.loginEnabled}
          {#if data.authed}
            <button class="pill" onclick={logout}>Log out</button>
          {:else}
            <button class="pill" onclick={() => dialog.showModal()}>Log in</button>
          {/if}
        {/if}
      </nav>
    {/if}
  </header>

  {#if locked}
    <div class="banner" role="alert">
      <span>Viewing this dashboard needs a login.</span>
      <button class="end" onclick={() => dialog.showModal()}>Log in</button>
    </div>
  {/if}
  {#if offline}
    <p class="banner warn" role="alert">Cannot reach the hub. Showing the last data received.</p>
  {/if}
  {#if error}
    <div class="banner warn" role="alert">
      <span>{error}</span>
      <button onclick={() => (error = '')}>Dismiss</button>
    </div>
  {/if}
  {#each data?.hosts ?? [] as h (h.name)}
    {#if !h.ok}
      <p class="banner warn">{h.name}: {h.error}</p>
    {/if}
    {#each h.warnings ?? [] as w}
      <p class="banner warn">{h.name}: {w}</p>
    {/each}
  {/each}
  {#if focus}
    <div class="banner">
      <span class="muted">Highlighting</span>
      <strong>{focus}</strong>
      {#if focusInfo?.update === 'available'}<span class="warn small">Image update available</span>{/if}
      <span class="end links">
        {#if focusInfo?.webui}<a href={webuiHref(focusInfo.webui)} target="_blank" rel="noopener">Open web UI</a>{/if}
        {#if focusInfo?.template}<a href={editHref(focusInfo.template)} target="_blank" rel="noopener" title="Opens the container's template in Unraid, where its GPU (NVIDIA_VISIBLE_DEVICES) is set">Edit in Unraid</a>{/if}
        <button onclick={() => (focus = null)}>Clear</button>
      </span>
    </div>
  {/if}

  {#if page === 'events'}
    <Events colors={data?.colors ?? {}} />
  {:else if page === 'help'}
    <Help />
  {:else if page === 'settings'}
    {#if data}
      <Settings authed={data.authed} loginEnabled={data.loginEnabled} actions={actions} instances={data.instances} colors={data.colors} onlogin={() => dialog.showModal()} onsaved={refresh} />
    {/if}
  {:else}
  {#if systems.length}
    <div class="wide">
      {#each systems as sys (sys.host)}
        <System {sys} colors={data.colors} {focus} {prefs} onfocus={(name) => (focus = focus === name ? null : name)} />
      {/each}
    </div>
  {/if}
  <div class="grid">
    {#each cards as gpu (gpu.uuid)}
      <Card
        {gpu}
        instances={data.instances.filter((i) => i.gpu === gpu.uuid)}
        colors={data.colors}
        pulls={data.pulls}
        history={history[gpu.uuid] ?? []}
        {now}
        {prefs}
        usage={usageOf(gpu.host)}
        {focus}
        {vramFree}
        {actions}
        onfocus={(name) => (focus = focus === name ? null : name)}
        ontogglevram={() => (vramFree = !vramFree)}
        onaction={act}
      />
    {/each}
  </div>

  {#if unplaced.length}
    <h2>Ollama instances not tied to a card</h2>
    <div class="grid">
      {#each unplaced as instance (instance.name)}
        <section class="panel">
          <Models
            {instance}
            color={data.colors[instance.container || instance.name]}
            free={null}
            {actions}
            pulls={data.pulls.filter((p) => p.instance === instance.name)}
            onaction={act}
          />
        </section>
      {/each}
    </div>
  {/if}

  {#if data?.lint.length}
    <section class="panel">
      <h2>Config checks</h2>
      {#each data.lint as f}
        <div class="finding">
          <span class="level" class:warn={f.level === 'warn'}>{f.level.toUpperCase()}</span>
          <span><strong>{f.subject}</strong> {f.message}</span>
        </div>
      {/each}
    </section>
  {/if}
  {/if}
</main>

<Tip />

<dialog bind:this={dialog} onclose={() => (loginError = '')}>
  <form onsubmit={login}>
    <h2>Log in</h2>
    <label for="password" class="muted">Admin password</label>
    <input id="password" type="password" autocomplete="current-password" bind:value={password} required />
    {#if loginError}<span class="warn" role="alert">{loginError}</span>{/if}
    <div class="buttons">
      <button type="button" onclick={() => { waiting = null; dialog.close(); }}>Cancel</button>
      <button type="submit">Log in</button>
    </div>
  </form>
</dialog>

<style>
  main { max-width: 1440px; margin: 0 auto; padding: 32px 32px 48px; display: flex; flex-direction: column; gap: 20px; }
  @media (max-width: 600px) { main { padding: 20px 12px 32px; } }
  header { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: 16px; }
  h1 { font-size: 26px; letter-spacing: -0.01em; }
  h2 { font-size: 15px; font-weight: 600; }
  header p { margin: 4px 0 0; }
  nav { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
  .pages { display: flex; gap: 4px; margin-right: auto; margin-left: 12px; }
  .pages a { color: var(--muted); text-decoration: none; padding: 6px 12px; border-radius: 8px; font-size: 14px; }
  .pages a:hover { color: var(--text); }
  .pages a[aria-current='page'] { background: var(--track); color: var(--text); }
  .pill { border-radius: 999px; font-size: 13px; color: var(--muted); border-color: #2c3240; }
  .pill[aria-pressed='true'] { background: var(--track); color: var(--text); }
  .pill.down { color: var(--warn); }
  .badge { padding: 6px 12px; border-radius: 999px; border: 1px solid #2c3240; color: var(--muted); font-size: 13px; }
  .badge.on { border-color: #3a4a2e; color: var(--good); }
  .banner { margin: 0; display: flex; align-items: center; gap: 12px; padding: 10px 14px; border-radius: 10px; background: var(--card); border: 1px solid var(--line); overflow-wrap: anywhere; }
  .banner button, .end { margin-left: auto; }
  .links { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 16px; }
  .links button { margin-left: 0; }
  .links a { font-size: 13px; }
  .wide { display: flex; flex-direction: column; gap: 20px; }
  .grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(480px, 100%), 1fr)); gap: 20px; align-items: start; }
  .finding { display: flex; gap: 10px; align-items: baseline; }
  .level { color: var(--link); font-size: 12px; width: 52px; flex: none; }
  .level.warn { color: var(--warn); }
  dialog { background: var(--card); color: var(--text); border: 1px solid var(--line-strong); border-radius: 14px; padding: 20px; width: min(340px, 90vw); }
  dialog::backdrop { background: rgb(0 0 0 / 0.6); }
  dialog form { display: flex; flex-direction: column; gap: 12px; }
  .buttons { display: flex; justify-content: flex-end; gap: 8px; }
</style>
