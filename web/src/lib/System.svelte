<script>
  import Bar from './Bar.svelte';
  import { size, pct, stableOrder } from './format.js';

  let { sys, colors, focus, onfocus, prefs } = $props();

  const MB = 2 ** 20;
  // Only containers that use or can use a GPU have a colour of their own. The
  // rest are shades of slate, the biggest few named and the tail lumped, so
  // fifty unrelated containers do not turn the bar into confetti.
  const SLATE = ['#4f5a72', '#626e88'];
  const LUMP = '#394052';
  const REST = '#2b303c';
  const SHOWN = 5;
  const LIGHT = '#e6e8ee';

  let prev = { cpu: [], mem: [] };
  let byName = $derived(new Map(sys.containers.map((c) => [c.name, c])));
  let spillBy = $derived(new Map(sys.spill.map((m) => [m.container || m.instance, 0]).map(([k]) => [k, sys.spill.filter((m) => (m.container || m.instance) === k)])));

  function tipFor(c) {
    const sp = spillBy.get(c.name);
    return () => ({
      title: c.name,
      color: colors[c.name] ?? SLATE[0],
      icon: c.icon,
      sub: c.image,
      rows: [
        ['CPU', c.cpu < 0 ? 'measuring…' : `${pct(c.cpu)} of the host · ${((c.cpu / 100) * sys.cores).toFixed(2)} cores`],
        ['RAM', `${size(c.mem)} · ${pct((c.mem / sys.memTotal) * 100)} of the host`],
        ...(sp ? sp.map((m) => ['!Model overflow', `${m.model} · ${size(m.bytes)} runs from this RAM`]) : [])
      ],
      note: colors[c.name] ? 'Click to highlight everywhere.' : 'Not using a GPU.'
    });
  }

  // The share of a container's RAM that is model overflow, for the stripes.
  function stripeOf(c) {
    const sp = spillBy.get(c.name);
    if (!sp || !c.mem) return 0;
    return Math.min(1, sp.reduce((s, m) => s + m.bytes, 0) / c.mem);
  }

  // kind: 'cpu' or 'mem'. value: a container's amount. total: what the bar spans.
  function segments(kind, value, show, total, used) {
    const items = sys.containers.filter((c) => value(c) > 0);
    const gpu = items.filter((c) => colors[c.name]);
    const other = items.filter((c) => !colors[c.name]).sort((a, b) => value(b) - value(a));
    let order;
    if (prefs.sort === 'name') order = gpu.map((c) => c.name).sort((a, b) => a.localeCompare(b));
    else order = stableOrder(prev[kind], gpu.map((c) => ({ name: c.name, w: kind === 'cpu' ? value(c) : value(c) / MB })), kind === 'cpu' ? 0.3 : 64);
    prev[kind] = order;

    const sum = items.reduce((s, c) => s + value(c), 0);
    // Container and host readings are taken at slightly different moments.
    const scale = kind === 'cpu' && sum > used && sum > 0 ? used / sum : 1;
    const out = [];
    const seg = (c, color, extra = {}) => ({
      key: c.name, name: c.name, pct: ((value(c) * scale) / total) * 100, color, label: c.name, sub: show(value(c)), icon: c.icon,
      summary: show(value(c)), tip: tipFor(c), stripe: kind === 'mem' ? stripeOf(c) : 0, ...extra
    });
    for (const n of order) out.push(seg(byName.get(n), colors[n]));
    other.slice(0, SHOWN).forEach((c, i) => out.push(seg(c, SLATE[i % 2], { ink: LIGHT })));
    const tail = other.slice(SHOWN);
    if (tail.length) {
      const t = tail.reduce((s, c) => s + value(c), 0);
      out.push({
        key: ' tail', name: ' tail', plain: true, pct: ((t * scale) / total) * 100, color: LUMP, ink: LIGHT,
        label: `${tail.length} other containers`, sub: show(t),
        tip: () => ({
          title: `${tail.length} other containers`,
          rows: tail.slice(0, 12).map((c) => [c.name, show(value(c))]),
          note: tail.length > 12 ? `…and ${tail.length - 12} more. None of them use a GPU.` : 'None of them use a GPU.'
        })
      });
    }
    return { out, taken: sum * scale };
  }

  let known = $derived(sys.cpu >= 0);
  let cpuSegs = $derived.by(() => {
    if (!known) return [];
    const { out, taken } = segments('cpu', (c) => Math.max(0, c.cpu), pct, 100, sys.cpu);
    const rest = sys.cpu - taken;
    if (rest >= 0.5) {
      out.push({
        key: ' host', name: ' host', plain: true, pct: rest, color: REST, ink: LIGHT, label: 'host, VMs & other',
        tip: () => ({ title: 'Not in Docker', rows: [['CPU', pct(rest)]], note: 'Unraid itself, virtual machines, the array, and anything else outside containers.' })
      });
    }
    return out;
  });
  let memSegs = $derived.by(() => {
    const { out, taken } = segments('mem', (c) => c.mem, size, sys.memTotal, sys.memUsed);
    const rest = sys.memUsed - taken;
    if (rest > 0) {
      out.push({
        key: ' host', name: ' host', plain: true, pct: (rest / sys.memTotal) * 100, color: REST, ink: LIGHT, label: 'host, VMs & other',
        tip: () => ({ title: 'Not in Docker', rows: [['RAM', size(rest)]], note: 'Unraid itself, virtual machines and shared memory. File cache is not counted.' })
      });
    }
    return out;
  });

  let dockerCPU = $derived(sys.containers.reduce((s, c) => s + Math.max(0, c.cpu), 0));
  let dockerMem = $derived(sys.containers.reduce((s, c) => s + c.mem, 0));
  let spillTotal = $derived(sys.spill.reduce((s, m) => s + m.bytes, 0));
</script>

<section class="panel">
  <header>
    <div class="who">
      <span class="mono muted small">{sys.host} · host</span>
      <h2>CPU &amp; memory</h2>
    </div>
    <div class="stats mono muted small">
      <span>{sys.cores} cores · load {sys.load1.toFixed(1)}</span>
      <span title="Containers only">Docker: {known ? pct(dockerCPU) + ' CPU · ' : ''}{size(dockerMem)}</span>
    </div>
  </header>

  <div class="bars">
    <Bar label="CPU" value={known ? pct(sys.cpu) : 'measuring…'} segments={cpuSegs} {focus} {onfocus} />
    <Bar label="RAM" value="{size(sys.memUsed)} / {size(sys.memTotal)}" segments={memSegs} {focus} {onfocus} />
  </div>
  {#if sys.spill.length}
    <div class="spill" role="alert">
      <strong>⚠ Model overflow · {size(spillTotal)} running from RAM on the CPU</strong>
      <span>
        Counted in the container's RAM above (amber stripes). Slow until the model fits on the card.
        {prefs.autoReload ? 'Automatic reload is on: it will be reloaded once there is room and the card is idle.' : 'Automatic reload is off (Settings).'}
      </span>
      {#each sys.spill as m (m.instance + m.model)}
        <div class="one">
          <span class="mono">{m.model}</span>
          <span>{size(m.bytes)} of {size(m.size)} on {m.instance}</span>
          {#if m.reason}<span class:ok={m.fits}>{m.reason}</span>{/if}
          {#if m.now?.length}
            <span class="muted">Holding the card now: {m.now.map((o) => `${o.name} ${size(o.mem)}`).join(', ')}.</span>
          {/if}
          {#if m.then?.length}
            <span class="muted">
              When it loaded, the card also held:
              {m.then.map((o) => `${o.name} ${size(o.mem)}${o.gone ? ' (gone now)' : ''}`).join(', ')}.
            </span>
          {/if}
        </div>
      {/each}
    </div>
  {/if}
  {#if sys.swapTotal && sys.swapUsed > 64 * MB}
    <span class="muted small">Swap in use: {size(sys.swapUsed)} of {size(sys.swapTotal)}</span>
  {/if}
</section>

<style>
  header { display: flex; justify-content: space-between; gap: 12px; align-items: flex-start; }
  .who { display: flex; flex-direction: column; gap: 4px; }
  h2 { font-size: 17px; font-weight: 600; }
  .small { font-size: 12px; }
  .stats { display: flex; flex-direction: column; gap: 2px; text-align: right; white-space: nowrap; }
  .bars { display: flex; flex-direction: column; gap: 10px; }
  .spill { display: flex; flex-direction: column; gap: 2px; padding: 10px 12px; border-radius: 10px; border: 1px solid #5a4426; background: rgb(243 179 91 / 0.1); color: var(--warn); font-size: 13px; }
  .spill > span { color: #e8cfa3; font-size: 12.5px; }
  .one { display: flex; flex-direction: column; gap: 2px; margin-top: 6px; padding-top: 6px; border-top: 1px solid #5a4426; font-size: 12.5px; color: #e8cfa3; }
  .one .mono { color: var(--warn); font-size: 13px; }
  .one .ok { color: var(--good); }
  .one .muted { color: #b9a98a; }
</style>
