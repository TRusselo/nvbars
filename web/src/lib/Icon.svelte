<script>
  // The container's icon if it has one and it loads, else a coloured letter.
  let { icon = '', name, color = '#8a93a6', size = 16, ink = '#10131a' } = $props();
  let broken = $state(false);
  let letter = $derived((name || '?').replace(/^[^A-Za-z0-9]+/, '').charAt(0).toUpperCase() || '?');
</script>

{#if icon && !broken}
  <img
    src={icon}
    alt=""
    width={size}
    height={size}
    loading="lazy"
    referrerpolicy="no-referrer"
    style:width="{size}px"
    style:height="{size}px"
    onerror={() => (broken = true)}
  />
{:else}
  <span class="mono-icon" style:width="{size}px" style:height="{size}px" style:background={color} style:font-size="{Math.round(size * 0.62)}px" style:color={ink} aria-hidden="true">{letter}</span>
{/if}

<style>
  img { border-radius: 4px; object-fit: contain; flex: none; background: rgb(0 0 0 / 0.15); }
  .mono-icon {
    display: inline-grid; place-items: center; border-radius: 4px; flex: none; font-weight: 700;
    box-shadow: inset 0 0 0 1px rgb(0 0 0 / 0.25);
  }
</style>
