<script>
  let { label, value, segments, focus, ontoggle } = $props();
</script>

<div class="row">
  <span class="label">{label}</span>
  <div class="track" role="img" aria-label="{label}: {segments.map((s) => s.title).join(', ') || 'idle'}">
    {#each segments as s (s.key)}
      <div
        class="seg"
        title={s.title}
        style:width="{s.pct}%"
        style:background={s.color}
        style:opacity={focus && s.name !== focus ? 0.22 : 1}
      >{s.pct >= 10 ? s.label : ''}</div>
    {/each}
  </div>
  {#if ontoggle}
    <button class="value toggle mono" onclick={ontoggle} title="Switch between free and used">{value}</button>
  {:else}
    <span class="value mono">{value}</span>
  {/if}
</div>

<style>
  .row { display: flex; align-items: center; gap: 10px; }
  .label { width: 64px; flex: none; font-size: 12px; color: var(--muted); }
  .track { flex: 1; min-width: 0; height: 22px; background: var(--track); border-radius: 6px; overflow: hidden; display: flex; }
  .seg {
    flex: none; line-height: 22px; font-size: 11px; font-weight: 600; color: #10131a;
    white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
    border-right: 1px solid var(--card); text-indent: 6px;
    transition: width 0.4s;
  }
  .value { width: 108px; flex: none; text-align: right; white-space: nowrap; font-size: 12px; color: #c9ced8; }
  .toggle { border: none; padding: 2px 0; min-height: 24px; text-decoration: underline dotted #5b6170; text-underline-offset: 3px; }
  @media (max-width: 480px) {
    .label { width: 52px; }
    .value { width: 86px; }
  }
</style>
