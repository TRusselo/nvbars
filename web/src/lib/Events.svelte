<script>
  import { api } from './api.js';
  import { size, ago } from './format.js';

  let { colors } = $props();

  let list = $state.raw([]);
  let error = $state('');
  let instance = $state('');
  let kind = $state('');

  const KINDS = {
    loaded: ['Loaded', 'good'],
    unloaded: ['Unloaded', ''],
    instance_down: ['Ollama down', 'bad'],
    instance_up: ['Ollama back', 'good'],
    pulled: ['Downloaded', 'good'],
    pull_failed: ['Download failed', 'bad'],
    reload_failed: ['Reload failed', 'bad']
  };

  async function load() {
    try {
      list = await api('events?limit=500');
      error = '';
    } catch (e) {
      error = e.message;
    }
  }
  $effect(() => {
    load();
    const t = setInterval(load, 5000);
    return () => clearInterval(t);
  });

  let instances = $derived([...new Set(list.map((e) => e.instance))].sort());
  let shown = $derived(list.filter((e) => (!instance || e.instance === instance) && (!kind || e.kind === kind)));
</script>

<section class="panel">
  <header>
    <div>
      <h2>Model history</h2>
      <p class="muted">When models were loaded and unloaded, and the likely reason. Reasons marked “probably” are worked out from what Ollama reported, since Ollama does not say why.</p>
    </div>
    <div class="filters">
      <select bind:value={instance} aria-label="Ollama server">
        <option value="">All servers</option>
        {#each instances as i}<option>{i}</option>{/each}
      </select>
      <select bind:value={kind} aria-label="Kind of event">
        <option value="">All events</option>
        {#each Object.entries(KINDS) as [k, [label]]}<option value={k}>{label}</option>{/each}
      </select>
    </div>
  </header>

  {#if error}<p class="warn" role="alert">{error}</p>{/if}
  {#if !shown.length}
    <p class="muted">Nothing yet. Events show up here as models come and go; the first look after a restart is not counted.</p>
  {:else}
    <div class="scroll">
      <table>
        <thead><tr><th>When</th><th>What</th><th>Model</th><th>Server · card</th><th>Why</th><th class="r">VRAM</th></tr></thead>
        <tbody>
          {#each shown as e (e.time + e.kind + e.model + e.instance)}
            {@const [label, tone] = KINDS[e.kind] ?? [e.kind, '']}
            <tr>
              <td title={new Date(e.time).toLocaleString()}>
                <span class="mono">{new Date(e.time).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}</span>
                <span class="muted small">{ago(e.time)}</span>
              </td>
              <td><span class="kind {tone}">{label}</span></td>
              <td class="mono model">{e.model ?? ''}</td>
              <td>
                <span class="dot" style:background={colors[e.instance] ?? '#8a93a6'}></span>
                {e.instance}{#if e.card}<span class="muted small"> · {e.card}</span>{/if}
              </td>
              <td>
                {e.certain ? '' : e.kind === 'unloaded' || e.kind === 'loaded' ? 'Probably: ' : ''}{e.reason}
                {#if e.detail}<div class="muted small">{e.detail}</div>{/if}
              </td>
              <td class="r mono">{e.size ? (e.vram < e.size ? size(e.vram) + ' / ' : '') + size(e.size) : ''}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
</section>

<style>
  header { display: flex; flex-wrap: wrap; justify-content: space-between; gap: 12px; align-items: flex-start; }
  h2 { font-size: 17px; font-weight: 600; }
  p { margin: 4px 0 0; max-width: 62ch; }
  .filters { display: flex; gap: 8px; }
  select { background: var(--bg); color: inherit; border: 1px solid #2c3240; border-radius: 8px; padding: 6px 8px; font: inherit; }
  .scroll { overflow-x: auto; }
  table { width: 100%; border-collapse: collapse; font-size: 13px; }
  th { text-align: left; color: var(--muted); font-weight: 500; font-size: 12px; padding: 6px 10px; border-bottom: 1px solid var(--line); white-space: nowrap; }
  td { padding: 8px 10px; border-bottom: 1px solid var(--line); vertical-align: top; }
  .r { text-align: right; white-space: nowrap; }
  .small { font-size: 12px; }
  .model { overflow-wrap: anywhere; }
  .kind { padding: 2px 8px; border-radius: 999px; border: 1px solid var(--line-strong); font-size: 12px; white-space: nowrap; }
  .kind.good { color: var(--good); border-color: #3a4a2e; }
  .kind.bad { color: var(--warn); border-color: #5a4426; }
</style>
