<script>
  import { tipState } from './tip.svelte.js';
  import Icon from './Icon.svelte';

  let w = $state(0);
  let h = $state(0);

  // Keep the popover on screen: right of the pointer, else left; below, else above.
  let left = $derived.by(() => {
    const room = window.innerWidth - 8;
    return tipState.x + 14 + w > room ? Math.max(8, tipState.x - 14 - w) : tipState.x + 14;
  });
  let top = $derived.by(() => {
    const room = window.innerHeight - 8;
    return tipState.y + 16 + h > room ? Math.max(8, tipState.y - 12 - h) : tipState.y + 16;
  });
</script>

{#if tipState.open && tipState.data}
  {@const d = tipState.data}
  <div class="tip" role="tooltip" style:left="{left}px" style:top="{top}px" bind:clientWidth={w} bind:clientHeight={h}>
    {#if d.title}
      <div class="head">
        {#if d.color || d.icon}<Icon icon={d.icon} name={d.title} color={d.color} size={18} />{/if}
        <strong>{d.title}</strong>
      </div>
    {/if}
    {#if d.sub}<div class="sub muted">{d.sub}</div>{/if}
    {#if d.rows?.length}
      <dl>
        {#each d.rows as [k, v]}
          <dt>{k}</dt>
          <dd class:warn={String(v).startsWith('!')}>{String(v).replace(/^!/, '')}</dd>
        {/each}
      </dl>
    {/if}
    {#if d.note}<p class="note muted">{d.note}</p>{/if}
  </div>
{/if}

<style>
  .tip {
    position: fixed; z-index: 50; pointer-events: none; max-width: min(340px, calc(100vw - 16px));
    background: #1f2430; border: 1px solid var(--line-strong); border-radius: 10px; padding: 10px 12px;
    box-shadow: 0 8px 28px rgb(0 0 0 / 0.5); font-size: 12.5px; display: flex; flex-direction: column; gap: 6px;
  }
  .head { display: flex; align-items: center; gap: 8px; overflow-wrap: anywhere; }
  .head strong { font-size: 13.5px; }
  .sub { font-size: 11.5px; overflow-wrap: anywhere; margin-top: -2px; }
  dl { margin: 0; display: grid; grid-template-columns: auto 1fr; gap: 3px 14px; }
  dt { color: var(--muted); white-space: nowrap; }
  dd { margin: 0; font-family: var(--mono); font-size: 12px; text-align: right; overflow-wrap: anywhere; }
  .note { margin: 0; font-size: 11.5px; line-height: 1.35; }
</style>
