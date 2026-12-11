<script>
  let { points, memTotal } = $props();

  const path = (values) =>
    values.map((v, i) => `${(i / Math.max(1, values.length - 1)) * 100},${23 - (Math.min(100, v) / 100) * 22}`).join(' ');

  let span = $derived(points.length > 1 ? Math.round((points.at(-1).t - points[0].t) / 60) : 0);
</script>

{#if points.length > 1}
  <div class="spark">
    <svg viewBox="0 0 100 24" preserveAspectRatio="none" role="img" aria-label="Compute and VRAM history">
      <polyline class="mem" points={path(points.map((p) => (p.mem / memTotal) * 100))} />
      <polyline class="util" points={path(points.map((p) => p.util))} />
    </svg>
    <span class="key muted">
      <span class="u">compute</span> · <span class="m">VRAM</span> · {span < 1 ? 'last minute' : `last ${span} min`}
    </span>
  </div>
{/if}

<style>
  .spark { display: flex; flex-direction: column; gap: 4px; }
  svg { width: 100%; height: 32px; }
  polyline { fill: none; stroke-width: 1.5; vector-effect: non-scaling-stroke; }
  .util { stroke: var(--link); }
  .mem { stroke: #6b7385; }
  .key { font-size: 11px; }
  .u { color: var(--link); }
</style>
