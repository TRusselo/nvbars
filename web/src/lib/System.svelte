<script>
  import Bar from './Bar.svelte';
  import { size, pct, stableOrder } from './format.js';

  let { sys, colors, focus, onfocus, prefs } = $props();

  const color = (name) => colors[name] || '#8a93a6';
  const GREY = '#444a58';
  const MB = 2 ** 20;

  let prevCPU = [];
  let prevMem = [];
  let byName = $derived(new Map(sys.containers.map((c) => [c.name, c])));

  function ordered(key, prev, weight) {
    const names = sys.containers.filter((c) => weight(c) > 0).map((c) => c.name);
    if (prefs.sort === 'name') return names.sort((a, b) => a.localeCompare(b));
    return stableOrder(prev, names.map((n) => ({ name: n, w: weight(byName.get(n)) })), key === 'cpu' ? 0.3 : 64);
  }

  function tipFor(c) {
    return () => ({
      title: c.name,
      color: color(c.name),
      icon: c.icon,
      sub: c.image,
      rows: [
        ['CPU', c.cpu < 0 ? 'measuring…' : `${pct(c.cpu)} of the host · ${((c.cpu / 100) * sys.cores).toFixed(2)} cores`],
        ['RAM', `${size(c.mem)} · ${pct((c.mem / sys.memTotal) * 100)} of the host`]
      ],
      note: 'Click to highlight everywhere.'
    });
  }

  let cpuOrder = $derived.by(() => (prevCPU = ordered('cpu', prevCPU, (c) => Math.max(0, c.cpu))));
  let memOrder = $derived.by(() => (prevMem = ordered('mem', prevMem, (c) => c.mem / MB)));

  let known = $derived(sys.cpu >= 0);
  let cpuSegs = $derived.by(() => {
    if (!known) return [];
    const parts = cpuOrder.map((n) => byName.get(n));
    const sum = parts.reduce((s, c) => s + c.cpu, 0);
    // Container and host readings are taken at slightly different moments.
    const scale = sum > sys.cpu && sum > 0 ? sys.cpu / sum : 1;
    const out = parts.map((c) => ({
      key: c.name, name: c.name, pct: c.cpu * scale, color: color(c.name), label: c.name, sub: pct(c.cpu), icon: c.icon,
      summary: pct(c.cpu), tip: tipFor(c)
    }));
    const rest = sys.cpu - sum * scale;
    if (rest >= 0.5) {
      out.push({
        key: ' host', name: ' host', plain: true, pct: rest, color: GREY, label: 'host, VMs & other',
        tip: () => ({ title: 'Not in Docker', rows: [['CPU', pct(rest)]], note: 'Unraid itself, virtual machines, the array, and anything else outside containers.' })
      });
    }
    return out;
  });

  let memSegs = $derived.by(() => {
    const parts = memOrder.map((n) => byName.get(n));
    const sum = parts.reduce((s, c) => s + c.mem, 0);
    const out = parts.map((c) => ({
      key: c.name, name: c.name, pct: (c.mem / sys.memTotal) * 100, color: color(c.name), label: c.name, sub: size(c.mem), icon: c.icon,
      summary: size(c.mem), tip: tipFor(c)
    }));
    const rest = sys.memUsed - sum;
    if (rest > 0) {
      out.push({
        key: ' host', name: ' host', plain: true, pct: (rest / sys.memTotal) * 100, color: GREY, label: 'host, VMs & other',
        tip: () => ({ title: 'Not in Docker', rows: [['RAM', size(rest)]], note: 'Unraid itself, virtual machines and shared memory. File cache is not counted.' })
      });
    }
    return out;
  });

  let dockerCPU = $derived(sys.containers.reduce((s, c) => s + Math.max(0, c.cpu), 0));
  let dockerMem = $derived(sys.containers.reduce((s, c) => s + c.mem, 0));

  // Models that did not fit in the card sit here, in the Ollama container's RAM.
  let spillTotal = $derived(sys.spill.reduce((s, m) => s + m.bytes, 0));
  let spillSegs = $derived(
    sys.spill.map((m) => ({
      key: m.instance + m.model, name: m.container || m.instance, pct: (m.bytes / sys.memTotal) * 100, color: '#f3b35b',
      label: m.model, sub: size(m.bytes), icon: byName.get(m.container)?.icon, summary: size(m.bytes),
      tip: () => ({
        title: m.model,
        sub: `${m.instance} · Ollama`,
        rows: [['!In RAM instead of VRAM', size(m.bytes)], ['Model size', size(m.size)], ['On the GPU', `${Math.round(((m.size - m.bytes) * 100) / m.size)}%`]],
        note: 'The part that did not fit in video memory runs on the CPU, which is much slower. Unload something else on the card, or use a smaller model.'
      })
    }))
  );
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
    <Bar
      label="Overflow"
      value={spillTotal ? size(spillTotal) : 'none'}
      segments={spillSegs}
      {focus}
      {onfocus}
      valueTip={() => ({ title: 'Model overflow', note: 'Part of a model that did not fit in video memory and runs from RAM on the CPU. Empty is good.' })}
    />
  </div>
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
</style>
