<script>
  import { tip } from './tip.svelte.js';
  import { gb } from './format.js';

  // points: server buckets, T in unix seconds. now: ms. minutes: how far back the graph goes.
  let { points, memTotal, now, minutes } = $props();

  const W = 300;
  const H = 56;
  // Until there is a full window of data, show only what there is (at least two
  // minutes), so a fresh start is not an empty graph.
  let span = $derived.by(() => {
    const full = minutes * 60000;
    if (!points.length) return full;
    return Math.min(full, Math.max(120000, now - points[0].t * 1000 + 15000));
  });
  const x = (t, from) => ((t * 1000 - from) / span) * W;
  const y = (v) => H - 2 - (Math.min(100, Math.max(0, v)) / 100) * (H - 4);

  // A curve through the points that does not overshoot (monotone cubic), so a
  // flat stretch stays flat and peaks are not invented.
  function curve(pts) {
    if (pts.length < 2) return '';
    const n = pts.length;
    const dx = [], m = [], t = [];
    for (let i = 0; i < n - 1; i++) {
      dx[i] = pts[i + 1][0] - pts[i][0];
      m[i] = (pts[i + 1][1] - pts[i][1]) / (dx[i] || 1);
    }
    t[0] = m[0];
    t[n - 1] = m[n - 2];
    for (let i = 1; i < n - 1; i++) t[i] = m[i - 1] * m[i] <= 0 ? 0 : (m[i - 1] + m[i]) / 2;
    for (let i = 0; i < n - 1; i++) {
      if (m[i] === 0) { t[i] = 0; t[i + 1] = 0; continue; }
      const a = t[i] / m[i], b = t[i + 1] / m[i], s = a * a + b * b;
      if (s > 9) { const k = 3 / Math.sqrt(s); t[i] = k * a * m[i]; t[i + 1] = k * b * m[i]; }
    }
    let d = `M${pts[0][0].toFixed(1)},${pts[0][1].toFixed(1)}`;
    for (let i = 0; i < n - 1; i++) {
      const h = dx[i] / 3;
      d += `C${(pts[i][0] + h).toFixed(1)},${(pts[i][1] + t[i] * h).toFixed(1)} ${(pts[i + 1][0] - h).toFixed(1)},${(pts[i + 1][1] - t[i + 1] * h).toFixed(1)} ${pts[i + 1][0].toFixed(1)},${pts[i + 1][1].toFixed(1)}`;
    }
    return d;
  }

  let from = $derived(now - span);
  let util = $derived(points.map((p) => [x(p.t, from), y(p.util)]));
  let mem = $derived(points.map((p) => [x(p.t, from), y((p.mem / memTotal) * 100)]));
  let area = $derived(util.length > 1 ? `${curve(util)}L${util.at(-1)[0].toFixed(1)},${H}L${util[0][0].toFixed(1)},${H}Z` : '');

  let label = $derived.by(() => {
    const m = Math.round(span / 60000);
    return m >= 120 ? `${Math.round(m / 60)} h` : `${m} min`;
  });

  function readout(e) {
    if (!points.length || e.clientX === undefined) return null;
    const box = e.currentTarget.getBoundingClientRect();
    const t = (from + ((e.clientX - box.left) / box.width) * span) / 1000;
    let best = points[0];
    for (const p of points) if (Math.abs(p.t - t) < Math.abs(best.t - t)) best = p;
    if (Math.abs(best.t - t) > Math.max(60, span / 1000 / 20)) return null;
    return {
      title: new Date(best.t * 1000).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' }),
      rows: [
        ['Compute', best.util + '%'],
        ['VRAM', `${gb(best.mem)} (${Math.round((best.mem / memTotal) * 100)}%)`],
        ['Encoder', best.enc + '%'],
        ['Decoder', best.dec + '%']
      ],
      note: 'Averaged over a short window, so a brief spike looks smaller here than in the bars.'
    };
  }
</script>

<div class="spark">
  <div class="plot" use:tip={readout} role="img" aria-label="Compute and VRAM over the last {label}">
    <svg viewBox="0 0 {W} {H}" preserveAspectRatio="none">
      {#each [25, 50, 75] as g}<line class="grid" x1="0" x2={W} y1={y(g)} y2={y(g)} />{/each}
      {#if points.length > 1}
        <path class="fill" d={area} />
        <path class="mem" d={curve(mem)} />
        <path class="util" d={curve(util)} />
      {/if}
    </svg>
    {#if points.length < 2}<span class="empty muted">Collecting history…</span>{/if}
  </div>
  <div class="key muted">
    <span><span class="u">compute</span> · <span class="m">VRAM</span></span>
    <span>−{label} … now</span>
  </div>
</div>

<style>
  .spark { display: flex; flex-direction: column; gap: 4px; }
  .plot { position: relative; background: var(--bg); border-radius: 6px; border: 1px solid var(--line); overflow: hidden; }
  svg { display: block; width: 100%; height: 56px; }
  .grid { stroke: var(--line); stroke-width: 1; vector-effect: non-scaling-stroke; }
  path { fill: none; stroke-linejoin: round; stroke-linecap: round; vector-effect: non-scaling-stroke; }
  .util { stroke: var(--link); stroke-width: 1.6; }
  .mem { stroke: #8b94a8; stroke-width: 1.3; stroke-dasharray: 4 3; }
  .fill { fill: var(--link); fill-opacity: 0.1; stroke: none; }
  .empty { position: absolute; inset: 0; display: grid; place-items: center; font-size: 12px; }
  .key { font-size: 11px; display: flex; justify-content: space-between; }
  .u { color: var(--link); }
</style>
