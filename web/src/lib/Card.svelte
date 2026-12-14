<script>
  import Bar from './Bar.svelte';
  import Spark from './Spark.svelte';
  import Models from './Models.svelte';
  import Icon from './Icon.svelte';
  import { tip } from './tip.svelte.js';
  import { gb, size, shortName, shortUUID, stableOrder, pct, copyText } from './format.js';

  let { gpu, instances, colors, pulls, history, now, prefs, usage, focus, vramFree, actions, onfocus, ontogglevram, onaction } = $props();

  let copied = $state(false);

  let failed = $state(false);

  async function copy() {
    const ok = await copyText(gpu.uuid);
    copied = ok;
    failed = !ok;
    setTimeout(() => (copied = failed = false), 2000);
  }

  const color = (name) => colors[name] || '#8a93a6';
  const MB = 2 ** 20;
  const GREY = '#5b6170';

  // One order for all four bars, so a container sits in the same place in each.
  // By default biggest VRAM first, with hysteresis so bars do not trade places
  // on every poll; "name" sorts alphabetically instead.
  let prevOrder = [];
  let order = $derived.by(() => {
    let o;
    if (prefs.sort === 'name') {
      o = gpu.workloads.map((w) => w.name).sort((a, b) => a.localeCompare(b));
    } else {
      o = stableOrder(prevOrder, gpu.workloads.map((w) => ({ name: w.name, w: w.mem / MB + w.sm + w.enc + w.dec })));
    }
    prevOrder = o;
    return o;
  });
  let byName = $derived(new Map(gpu.workloads.map((w) => [w.name, w])));
  let assigned = $derived(new Map(gpu.assigned.map((a) => [a.name, a])));

  const sessions = (w) => (w.sessions ? ` ×${w.sessions}` : '');
  const loadedModels = (name) => instances.filter((i) => (i.container || i.name) === name).flatMap((i) => i.loaded);

  // What the popover says about one container on this card.
  function info(name) {
    const w = byName.get(name);
    const a = assigned.get(name);
    const u = usage.get(name);
    const rows = [];
    if (w) {
      rows.push(['VRAM', `${size(w.mem)} · ${pct((w.mem / gpu.memTotal) * 100)} of the card`]);
      rows.push(['Compute', w.sm + '%']);
      rows.push(['Encoder', w.enc + '%' + (w.sessions ? ` · ${w.sessions} session${w.sessions > 1 ? 's' : ''}` : '')]);
      rows.push(['Decoder', w.dec + '%']);
      rows.push(['GPU processes', String(w.procs)]);
    } else {
      rows.push(['On this card', 'not using it right now']);
    }
    if (a) {
      rows.push(['Allowed via', a.via === 'unlisted' ? 'no grant found (it is using the card anyway)' : a.via]);
      if (!a.running) rows.push(['State', 'stopped']);
    }
    if (u) {
      rows.push(['Docker CPU', u.cpu < 0 ? '…' : pct(u.cpu) + ' of the host']);
      rows.push(['Docker RAM', size(u.mem)]);
    }
    const links = a ?? u;
    if (links?.update === 'available') rows.push(['!Image', 'update available (per Unraid)']);
    for (const m of loadedModels(name)) {
      const out = m.size > m.size_vram;
      rows.push([out ? '!Model (spills)' : 'Model', `${m.name} · ${size(m.size_vram)}${out ? ` + ${size(m.size - m.size_vram)} on CPU` : ''}`]);
    }
    return {
      title: name === 'host' ? 'host (not in a container)' : name,
      color: color(name),
      icon: a?.icon,
      sub: a?.image,
      rows,
      note: links?.webui || links?.template ? 'Click to highlight everywhere; the bar that appears has its web UI and Unraid links.' : 'Click to highlight everywhere.'
    };
  }

  const entry = (name, pctOf, label, extra = {}) => ({
    key: name, name, pct: pctOf, color: color(name), label, icon: assigned.get(name)?.icon, tip: () => info(name), ...extra
  });

  // One segment per container, plus "other" for load NVML did not pin on a
  // process. Per-process samples can overshoot, so scale down to fit.
  function split(key, total, suffix = () => '') {
    const parts = order.map((n) => byName.get(n)).filter((w) => w[key] > 0);
    const sum = parts.reduce((s, w) => s + w[key], 0);
    const scale = sum > 100 ? 100 / sum : 1;
    const out = parts.map((w) => entry(w.name, w[key] * scale, w.name + suffix(w), { summary: w[key] + '%', sub: w[key] + '%' }));
    if (total - sum >= 1) {
      out.push({
        key: ' other', name: ' other', plain: true, pct: total - sum, color: GREY, label: 'other',
        tip: () => ({ title: 'Unattributed', rows: [[key, `${total - sum}%`]], note: 'Load the driver reports for the card that it cannot pin on a process: very short jobs, or processes in a VM.' })
      });
    }
    return out;
  }

  let free = $derived(Math.max(0, gpu.memTotal - gpu.memUsed));

  let vram = $derived.by(() => {
    const p = (b) => (b / gpu.memTotal) * 100;
    const out = [{
      key: ' reserved', name: ' reserved', plain: true, pct: p(gpu.overhead), color: '#444a58', label: 'driver reserved',
      tip: () => ({
        title: 'Driver reserved',
        rows: [['Size', size(gpu.overhead)]],
        note: "Video memory in use that no process owns: the driver's own reserve, plus the display and any VM. nvidia-smi counts it as used, so this matches it."
      })
    }];
    for (const n of order) {
      const w = byName.get(n);
      if (w.mem <= 0) continue;
      const models = loadedModels(n).map((m) => m.name);
      out.push(entry(n, p(w.mem), n, { sub: models.length ? models.join(', ') : size(w.mem), summary: size(w.mem) }));
    }
    return out;
  });

  // Chips: using the card now (in bar order), then running but idle, then stopped.
  let chips = $derived.by(() => {
    const rank = (a) => (!a.running ? 2 : a.active ? 0 : 1);
    const pos = (a) => (rank(a) === 0 ? order.indexOf(a.name) : 0);
    return gpu.assigned
      .filter((a) => prefs.showStopped || a.running)
      .toSorted((a, b) => rank(a) - rank(b) || pos(a) - pos(b) || a.name.localeCompare(b.name));
  });
  let activeCount = $derived(gpu.assigned.filter((a) => a.active).length);
  let stoppedCount = $derived(gpu.assigned.filter((a) => !a.running).length);

  function chipTip(a) {
    const t = info(a.name);
    return () => t;
  }

  let narrow = $derived(gpu.pcieWidth > 0 && gpu.pcieWidth < gpu.pcieMaxWidth);
  let pcieHint = $derived(
    narrow ? 'Running at fewer lanes than the card supports: check the slot or riser'
      : gpu.pcieGen < gpu.pcieMaxGen ? 'Link speed drops at idle to save power; normal'
      : 'Running at full link speed'
  );

  const cardTip = () => ({
    title: shortName(gpu.name),
    sub: `${gpu.host} · GPU ${gpu.index}`,
    rows: [
      ['Temperature', gpu.tempC + '°C'],
      ['Power', `${Math.round(gpu.powerW)} W of ${Math.round(gpu.powerLimitW)} W limit`],
      ['Fan', gpu.fanPct >= 0 ? gpu.fanPct + '%' : 'none reported'],
      ['Performance state', 'P' + gpu.pstate + (gpu.pstate === 0 ? ' (full speed)' : gpu.pstate >= 8 ? ' (idle)' : '')],
      ['Clocks', `${gpu.clockSmMHz} MHz core · ${gpu.clockMemMHz} MHz memory`],
      [gpu.throttled ? '!Throttle' : 'Throttle', gpu.throttle || 'unknown'],
      ['PCIe now', `Gen${gpu.pcieGen} x${gpu.pcieWidth}`],
      ['PCIe maximum', `Gen${gpu.pcieMaxGen} x${gpu.pcieMaxWidth}`]
    ],
    note: pcieHint
  });
  const vramTip = () => ({
    title: 'Video memory',
    rows: [
      ['Used', `${gb(gpu.memUsed)} of ${gb(gpu.memTotal)}`],
      ['Free', gb(free)],
      ['Owned by processes', gb(gpu.memUsed - gpu.overhead)],
      ['Driver reserved', gb(gpu.overhead)]
    ],
    note: 'Click to switch between free and used.'
  });
</script>

<section class="panel">
  <header>
    <div class="who">
      <span class="mono muted small">{gpu.host} · GPU {gpu.index}</span>
      <h2>{shortName(gpu.name)}</h2>
      <div class="ids mono small">
        <button class="uuid muted" onclick={copy} title="{gpu.uuid} (click to copy)" aria-label="Copy GPU UUID">
          {shortUUID(gpu.uuid)} <span class="copied">{copied ? 'copied' : failed ? 'copy failed, hover for the full ID' : '⧉'}</span>
        </button>
        <span class={narrow ? 'warn' : 'muted'} title={pcieHint}>
          PCIe Gen{gpu.pcieGen} x{gpu.pcieWidth} · max Gen{gpu.pcieMaxGen} x{gpu.pcieMaxWidth}
        </span>
      </div>
    </div>
    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
    <div class="stats mono muted small" use:tip={cardTip} tabindex="0" role="group" aria-label="Card details">
      <span class="temp">{gpu.tempC}°C</span>
      <span>{Math.round(gpu.powerW)} / {Math.round(gpu.powerLimitW)} W</span>
      <span>{gpu.fanPct >= 0 ? `fan ${gpu.fanPct}% · ` : ''}P{gpu.pstate}</span>
      <span title="SM / memory clock">{gpu.clockSmMHz} / {gpu.clockMemMHz} MHz</span>
      <span class:warn={gpu.throttled}>throttle: {gpu.throttle || 'unknown'}</span>
    </div>
  </header>

  <div class="bars">
    <Bar label="Compute" value="{gpu.util}%" segments={split('sm', gpu.util)} {focus} {onfocus} />
    <Bar
      label="VRAM"
      value={vramFree ? `${gb(free)} free` : `${gb(gpu.memUsed)} / ${gb(gpu.memTotal)}`}
      segments={vram}
      {focus}
      {onfocus}
      ontoggle={ontogglevram}
      valueTip={vramTip}
    />
    <Bar label="Encoder" value="{gpu.encUtil}%" segments={split('enc', gpu.encUtil, sessions)} {focus} {onfocus} />
    <Bar label="Decoder" value="{gpu.decUtil}%" segments={split('dec', gpu.decUtil)} {focus} {onfocus} />
  </div>

  <Spark points={history} memTotal={gpu.memTotal} {now} minutes={prefs.historyMinutes} />

  <div class="can">
    <span class="muted small">
      Can use this card · <span class="count">{activeCount} active</span>
      {#if stoppedCount && prefs.showStopped} · {stoppedCount} stopped{/if}
    </span>
    <div class="chips">
      {#each chips as a (a.name)}
        <button
          class="chip"
          class:idle={a.running && !a.active}
          class:stopped={!a.running}
          style:border-color={focus === a.name ? color(a.name) : undefined}
          aria-pressed={focus === a.name}
          onclick={() => onfocus(a.name)}
          use:tip={chipTip(a)}
        >
          <span class="dot ring" style:border-color={color(a.name)} style:background={a.active ? color(a.name) : 'transparent'}></span>
          <Icon icon={a.icon} name={a.name} color={color(a.name)} size={14} />
          <span>{a.name}</span>
          <span class="via">{a.running ? a.via : 'stopped'}</span>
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
  .stats { text-align: right; display: flex; flex-direction: column; gap: 2px; white-space: nowrap; cursor: help; }
  .temp { font: 600 20px 'Inter Variable', sans-serif; color: var(--text); }
  .bars { display: flex; flex-direction: column; gap: 10px; }
  .can { display: flex; flex-direction: column; gap: 8px; }
  .count { color: var(--text); }
  .chips { display: flex; flex-wrap: wrap; gap: 6px; }
  .chip { display: inline-flex; align-items: center; gap: 6px; border-radius: 999px; padding: 4px 10px; font-size: 13px; background: var(--track); }
  .chip.idle { background: transparent; color: var(--muted); border-style: dashed; }
  .chip.stopped { background: transparent; color: #6c7384; border-style: dotted; border-color: #2c3240; }
  .chip.stopped :global(img), .chip.stopped :global(.mono-icon) { filter: grayscale(1); opacity: 0.55; }
  .ring { border: 1.5px solid; }
  .via { color: #7f8899; font-size: 11px; }
  .models { border-top: 1px solid var(--line); padding-top: 14px; }
</style>
