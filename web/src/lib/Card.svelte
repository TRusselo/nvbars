<script>
  import Bar from './Bar.svelte';
  import Spark from './Spark.svelte';
  import Models from './Models.svelte';
  import { gb, shortName, shortUUID } from './format.js';

  let { gpu, instances, colors, pulls, history, focus, vramFree, actions, onfocus, ontogglevram, onaction } = $props();

  let copied = $state(false);

  async function copy() {
    try {
      await navigator.clipboard.writeText(gpu.uuid);
    } catch {
      // Clipboard needs HTTPS or localhost; show the full ID to copy by hand.
      window.prompt('GPU UUID', gpu.uuid);
      return;
    }
    copied = true;
    setTimeout(() => (copied = false), 1500);
  }

  const color = (name) => colors[name] || '#8a93a6';

  // One segment per container, plus "other" for load NVML did not pin on a
  // process. Per-process samples can overshoot, so scale down to fit.
  function split(key, total, suffix = () => '') {
    const parts = gpu.workloads.filter((w) => w[key] > 0);
    const sum = parts.reduce((s, w) => s + w[key], 0);
    const scale = sum > 100 ? 100 / sum : 1;
    const out = parts.map((w) => ({
      key: w.name, name: w.name, pct: w[key] * scale, color: color(w.name),
      label: w.name + suffix(w), title: `${w.name}${suffix(w)} ${w[key]}%`
    }));
    if (total - sum >= 1) {
      out.push({ key: ' other', name: ' other', pct: total - sum, color: '#5b6170', label: 'other', title: `other ${total - sum}%` });
    }
    return out;
  }

  let free = $derived(Math.max(0, gpu.memTotal - gpu.memUsed));

  let vram = $derived.by(() => {
    const pct = (b) => (b / gpu.memTotal) * 100;
    const out = [{ key: ' overhead', name: ' overhead', pct: pct(gpu.overhead), color: '#4a505e', label: '', title: `driver / host overhead ${gb(gpu.overhead)}` }];
    for (const w of gpu.workloads.filter((w) => w.mem > 0)) {
      const models = instances.filter((i) => (i.container || i.name) === w.name).flatMap((i) => i.loaded.map((m) => m.name));
      const label = models.length ? `${w.name} · ${models.join(', ')}` : w.name;
      out.push({ key: w.name, name: w.name, pct: pct(w.mem), color: color(w.name), label, title: `${label} ${gb(w.mem)}` });
    }
    return out;
  });

  const sessions = (w) => (w.sessions ? ` ×${w.sessions}` : '');

  let activeCount = $derived(gpu.assigned.filter((a) => a.active).length);
  let narrow = $derived(gpu.pcieWidth > 0 && gpu.pcieWidth < gpu.pcieMaxWidth);
  let pcieHint = $derived(
    narrow ? 'Running at fewer lanes than the card supports: check the slot or riser'
      : gpu.pcieGen < gpu.pcieMaxGen ? 'Link speed drops at idle to save power; normal'
      : 'Running at full link speed'
  );
</script>

<section class="panel">
  <header>
    <div class="who">
      <span class="mono muted small">{gpu.host} · GPU {gpu.index}</span>
      <h2>{shortName(gpu.name)}</h2>
      <div class="ids mono small">
        <button class="uuid muted" onclick={copy} title="{gpu.uuid} (click to copy)" aria-label="Copy GPU UUID">
          {shortUUID(gpu.uuid)} <span class="copied">{copied ? 'copied' : '⧉'}</span>
        </button>
        <span class={narrow ? 'warn' : 'muted'} title={pcieHint}>
          PCIe Gen{gpu.pcieGen} x{gpu.pcieWidth} · max Gen{gpu.pcieMaxGen} x{gpu.pcieMaxWidth}
        </span>
      </div>
    </div>
    <div class="stats mono muted small">
      <span class="temp">{gpu.tempC}°C</span>
      <span>{Math.round(gpu.powerW)} / {Math.round(gpu.powerLimitW)} W</span>
      <span>{gpu.fanPct >= 0 ? `fan ${gpu.fanPct}% · ` : ''}P{gpu.pstate}</span>
      <span title="SM / memory clock">{gpu.clockSmMHz} / {gpu.clockMemMHz} MHz</span>
      <span class:warn={gpu.throttled}>throttle: {gpu.throttle || 'unknown'}</span>
    </div>
  </header>

  <div class="bars">
    <Bar label="Compute" value="{gpu.util}%" segments={split('sm', gpu.util)} {focus} />
    <Bar label="VRAM" value={vramFree ? `${gb(free)} free` : `${gb(gpu.memUsed)} / ${gb(gpu.memTotal)}`} segments={vram} {focus} ontoggle={ontogglevram} />
    <Bar label="Encoder" value="{gpu.encUtil}%" segments={split('enc', gpu.encUtil, sessions)} {focus} />
    <Bar label="Decoder" value="{gpu.decUtil}%" segments={split('dec', gpu.decUtil)} {focus} />
  </div>

  <Spark points={history} memTotal={gpu.memTotal} />

  <div class="can">
    <span class="muted small">Can use this card · <span class="count">{activeCount} active</span></span>
    <div class="chips">
      {#each gpu.assigned as a (a.name)}
        <button
          class="chip"
          class:idle={!a.active}
          style:border-color={focus === a.name ? color(a.name) : undefined}
          aria-pressed={focus === a.name}
          onclick={() => onfocus(a.name)}
        >
          <span class="dot ring" style:border-color={color(a.name)} style:background={a.active ? color(a.name) : 'transparent'}></span>
          {#if a.icon}
            <img src={a.icon} alt="" width="14" height="14" referrerpolicy="no-referrer" onerror={(e) => e.currentTarget.remove()} />
          {/if}
          <span>{a.name}</span>
          <span class="via">{a.via}</span>
        </button>
      {:else}
        <span class="muted small">No containers are assigned to this card</span>
      {/each}
    </div>
  </div>

  {#each instances as instance (instance.name)}
    <div class="models">
      <Models
        {instance}
        color={color(instance.container || instance.name)}
        {free}
        {actions}
        pulls={pulls.filter((p) => p.instance === instance.name)}
        {onaction}
      />
    </div>
  {/each}
</section>

<style>
  header { display: flex; justify-content: space-between; gap: 12px; align-items: flex-start; }
  .who { display: flex; flex-direction: column; gap: 4px; min-width: 0; }
  h2 { font-size: 17px; font-weight: 600; }
  .small { font-size: 12px; }
  .ids { display: flex; flex-wrap: wrap; gap: 4px 12px; align-items: center; }
  .uuid { border: none; padding: 2px 0; min-height: 24px; font-family: var(--mono); font-size: 12px; }
  .copied { color: var(--good); }
  .stats { text-align: right; display: flex; flex-direction: column; gap: 2px; white-space: nowrap; }
  .temp { font: 600 20px 'Inter Variable', sans-serif; color: var(--text); }
  .bars { display: flex; flex-direction: column; gap: 10px; }
  .can { display: flex; flex-direction: column; gap: 8px; }
  .count { color: var(--text); }
  .chips { display: flex; flex-wrap: wrap; gap: 6px; }
  .chip { display: inline-flex; align-items: center; gap: 6px; border-radius: 999px; padding: 4px 10px; font-size: 13px; background: var(--track); }
  .chip.idle { background: transparent; color: var(--muted); border-style: dashed; }
  .ring { border: 1.5px solid; }
  .via { color: #7f8899; font-size: 11px; }
  .models { border-top: 1px solid var(--line); padding-top: 14px; }
</style>
