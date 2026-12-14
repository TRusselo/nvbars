<script>
  import Icon from './Icon.svelte';
  import { tip } from './tip.svelte.js';

  // segments: [{ key, name, pct, color, label, sub, icon, tip: () => popover, plain }]
  let { label, value, segments, focus, onfocus, ontoggle, valueTip } = $props();

  // One popover for the whole bar. The segments resize on every reading, so
  // a resting pointer would otherwise land on a neighbour (or on nothing) at
  // each refresh and the popover would jump or close. The segment is only
  // looked up again when the pointer really moves; refreshes keep showing the
  // same container with new numbers.
  let current = null; // key of the segment the popover is about
  let seen = null; // the last pointer event, to tell a move from a refresh
  function barTip(e) {
    if (e.clientX !== undefined && e !== seen) {
      seen = e;
      current = document.elementFromPoint(e.clientX, e.clientY)?.closest('.seg')?.dataset.key ?? null;
    } else if (e.clientX === undefined) {
      current = document.activeElement?.closest?.('.seg')?.dataset.key ?? null; // keyboard focus
    }
    return segments.find((s) => s.key === current)?.tip?.() ?? null;
  }
</script>

<div class="row">
  <span class="label">{label}</span>
  <div class="track" role="group" aria-label={label} use:tip={barTip}>
    {#each segments as s (s.key)}
      <button
        class="seg"
        class:plain={s.plain}
        style:width="{s.pct}%"
        style:background={s.color}
        style:opacity={focus && s.name !== focus ? 0.22 : 1}
        style:color={s.ink}
        aria-label="{s.label}: {s.summary ?? ''}"
        aria-pressed={focus === s.name}
        tabindex={s.plain ? -1 : 0}
        onclick={() => !s.plain && onfocus?.(s.name)}
        data-key={s.key}
      >
        {#if s.stripe}<span class="stripe" style:width="{s.stripe * 100}%"></span>{/if}
        <span class="in">
          {#if !s.plain}<Icon icon={s.icon} name={s.name} color="rgb(0 0 0 / 0.3)" ink={s.ink ? "#fff" : "#fff"} size={16} />{/if}
          <span class="txt">{s.label}</span>
          {#if s.sub}<span class="subtxt">{s.sub}</span>{/if}
        </span>
      </button>
    {/each}
  </div>
  {#if ontoggle}
    <button class="value toggle mono" onclick={ontoggle} use:tip={valueTip ?? (() => null)}>{value}</button>
  {:else}
    <span class="value mono" use:tip={valueTip ?? (() => null)}>{value}</span>
  {/if}
</div>

<style>
  .row { display: flex; align-items: center; gap: 10px; }
  .label { width: 64px; flex: none; font-size: 12px; color: var(--muted); }
  .track { flex: 1; min-width: 0; height: 26px; background: var(--track); border-radius: 6px; overflow: hidden; display: flex; }
  /* Each segment is its own container, so its text adapts to the room it has:
     name and models, then name, then just the icon, then nothing. */
  .seg {
    container-type: inline-size; flex: none; min-width: 0; height: 100%; padding: 0; border: none; border-radius: 0;
    border-right: 1px solid var(--card); color: #10131a; font-size: 11.5px; font-weight: 600; text-align: left;
    overflow: hidden; transition: width 0.5s ease, opacity 0.2s; cursor: pointer; min-height: 0;
  }
  .seg:hover:not(:disabled) { border-color: var(--card); filter: brightness(1.12); }
  .seg.plain { cursor: default; }
  /* Very small shares stay wide enough to point at. */
  .seg:not(.plain) { min-width: 6px; }
  .seg:focus-visible { outline-offset: -2px; }
  .seg { position: relative; }
  /* The part of a segment that is really model overflow: amber stripes at its right end. */
  .stripe {
    position: absolute; right: 0; top: 0; bottom: 0; pointer-events: none;
    background: repeating-linear-gradient(135deg, #f3b35b 0 4px, rgb(16 19 26 / 0.55) 4px 8px);
    border-left: 2px solid #f3b35b;
  }
  .in { position: relative; display: flex; align-items: center; gap: 5px; height: 100%; padding: 0 5px; white-space: nowrap; width: 100%; }
  .txt { overflow: hidden; text-overflow: ellipsis; min-width: 0; }
  .subtxt { display: none; font-weight: 500; opacity: 0.75; overflow: hidden; text-overflow: ellipsis; min-width: 0; }
  @container (min-width: 190px) { .subtxt { display: inline; } }
  @container (max-width: 46px) { .txt { display: none; } .in { justify-content: center; padding: 0; } }
  @container (max-width: 18px) { .in { display: none; } }
  .value { width: 108px; flex: none; text-align: right; white-space: nowrap; font-size: 12px; color: #c9ced8; }
  .toggle { border: none; padding: 2px 0; min-height: 24px; text-decoration: underline dotted #5b6170; text-underline-offset: 3px; }
  @media (max-width: 480px) {
    .label { width: 52px; }
    .value { width: 86px; }
  }
</style>
