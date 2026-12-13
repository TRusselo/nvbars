<script>
  import { gb, size, unloadsIn, spill } from './format.js';
  import { tip } from './tip.svelte.js';

  let { instance, color, free, actions, pulls, onaction } = $props();

  let open = $state(false);
  let name = $state('');
  let busy = $state('');

  async function run(action, model) {
    busy = action + model;
    try {
      return await onaction(action, instance.name, model);
    } finally {
      busy = '';
    }
  }

  async function pull(event) {
    event.preventDefault();
    if (name.trim() && (await run('pull', name.trim()))) name = '';
  }

  function modelTip(m, loaded) {
    const d = m.details ?? {};
    const rows = [['Size', size(m.size)]];
    if (loaded) {
      const out = m.size > m.size_vram;
      rows.push([out ? '!On the GPU' : 'On the GPU', `${size(m.size_vram)} (${Math.round((m.size_vram * 100) / (m.size || 1))}%)`]);
      if (out) rows.push(['!On the CPU', size(m.size - m.size_vram)]);
      if (m.context_length) rows.push(['Context', m.context_length + ' tokens']);
      rows.push(['Keep-alive', unloadsIn(m.expires_at)]);
    }
    if (d.parameter_size) rows.push(['Parameters', d.parameter_size]);
    if (d.quantization_level) rows.push(['Quantization', d.quantization_level]);
    if (d.family) rows.push(['Family', d.family]);
    if (m.digest) rows.push(['Digest', m.digest.slice(0, 12)]);
    if (!loaded && m.modified_at) rows.push(['Downloaded', new Date(m.modified_at).toLocaleDateString()]);
    return () => ({ title: m.name, sub: instance.name + ' · Ollama', rows });
  }

  const isLoaded = (m) => instance.loaded.some((l) => l.name === m);
</script>

<div class="inst">
  <span class="title"><span class="dot" style:background={color}></span> {instance.name} <span class="muted">· Ollama</span></span>

  {#if !instance.ok}
    <span class="warn">Not reachable</span>
  {:else}
    {#if !instance.loaded.length}
      <span class="muted">No models loaded</span>
    {/if}
    {#each instance.loaded as m (m.name)}
      <div class="loaded" use:tip={modelTip(m, true)} role="group" aria-label={m.name}>
        <div class="info">
          <span class="mono">{m.name}</span>
          <span class="sub muted">{gb(m.size_vram)} on GPU · {unloadsIn(m.expires_at)}</span>
          {#if spill(m)}<span class="sub warn">{spill(m)}</span>{/if}
        </div>
        {#if actions}
          <button disabled={busy === 'unload' + m.name} onclick={() => run('unload', m.name)}>
            {busy === 'unload' + m.name ? 'Unloading…' : 'Unload'}
          </button>
        {/if}
      </div>
    {/each}

    {#each pulls as p (p.model)}
      <span class="sub" class:warn={p.error}>
        <span class="mono">{p.model}</span>: {p.error || `${p.status}${p.percent && !p.done ? ` ${p.percent}%` : ''}`}
      </span>
    {/each}

    <button class="link" aria-expanded={open} onclick={() => (open = !open)}>
      {open ? 'Hide downloaded models' : `Downloaded models (${instance.downloaded.length})`}
    </button>
    {#if open}
      <div class="list">
        {#each instance.downloaded as d (d.name)}
          {@const loaded = isLoaded(d.name)}
          {@const fits = free === null || d.size <= free}
          <div class="item" use:tip={modelTip(d, false)} role="group" aria-label={d.name}>
            <span class="mono model">{d.name}</span>
            <span class="sub muted">{gb(d.size)}</span>
            {#if actions}
              <button class="small" disabled={loaded || !fits || busy === 'load' + d.name} onclick={() => run('load', d.name)}>
                {#if loaded}Loaded{:else if busy === 'load' + d.name}Loading…{:else if fits}Load{:else}Won't fit ({gb(free)} free){/if}
              </button>
            {:else if loaded}
              <span class="sub muted">loaded</span>
            {/if}
          </div>
        {/each}
        {#if actions}
          <form onsubmit={pull}>
            <input bind:value={name} aria-label="Model to pull on {instance.name}" placeholder="Add model, e.g. gemma3:4b" />
            <button type="submit" disabled={!name.trim()}>Pull</button>
          </form>
        {/if}
      </div>
    {/if}
  {/if}
</div>

<style>
  .inst { display: flex; flex-direction: column; gap: 10px; }
  .title { font-size: 13px; font-weight: 600; }
  .title .muted { font-weight: 400; }
  .loaded { display: flex; align-items: center; gap: 10px; padding: 8px 10px; background: var(--raised); border-radius: 8px; }
  .info { display: flex; flex-direction: column; gap: 2px; flex: 1; min-width: 0; overflow-wrap: anywhere; font-size: 13px; }
  .sub { font-size: 12px; }
  .link { align-self: flex-start; border: none; color: var(--link); padding: 4px 0; font-size: 13px; }
  .list { display: flex; flex-direction: column; gap: 4px; }
  .item { display: flex; align-items: center; gap: 10px; font-size: 13px; padding: 4px 2px; }
  .model { flex: 1; min-width: 0; overflow-wrap: anywhere; }
  .small { font-size: 12px; padding: 4px 10px; }
  form { display: flex; gap: 8px; margin-top: 4px; }
  input { flex: 1; font-size: 13px; }
</style>
