<script>
  // API keys for programs (the Unraid widget, Home Assistant, scripts). Only a
  // logged-in person can see, make or revoke them.
  import { api } from './api.js';
  import { copyText } from './format.js';

  let { requireKey, loginEnabled, onchange } = $props();

  let keys = $state([]);
  let persistent = $state(true);
  let name = $state('');
  let scope = $state('read');
  let made = $state(null); // { key, secret } shown once
  let copied = $state(false);
  let err = $state('');
  let confirming = $state(null); // id of the key whose Revoke was pressed once

  async function load() {
    try {
      const got = await api('keys');
      keys = got.keys;
      persistent = got.persistent;
    } catch (e) {
      err = e.message;
    }
  }
  $effect(() => {
    load();
  });

  async function create(event) {
    event.preventDefault();
    err = '';
    copied = false;
    try {
      made = await api('keys', { name: name.trim(), scope });
      name = '';
      await load();
    } catch (e) {
      err = e.message;
    }
  }

  // The first press asks, the second revokes: no browser pop-up.
  async function revoke(k) {
    if (confirming !== k.id) {
      confirming = k.id;
      return;
    }
    confirming = null;
    err = '';
    try {
      await api('keys/' + encodeURIComponent(k.id), {}, 'DELETE');
      if (made?.key.id === k.id) made = null;
      await load();
    } catch (e) {
      err = e.message;
    }
  }

  async function copy() {
    copied = await copyText(made.secret);
    if (!copied) err = 'Could not copy. Select the key and copy it by hand.';
  }

  const when = (t) => (t ? new Date(t).toLocaleString() : 'never');
</script>

<fieldset>
  <legend>Access and API keys</legend>
  <label class="check">
    <input type="checkbox" checked={requireKey} disabled={!loginEnabled} onchange={(e) => onchange(e.currentTarget.checked)} />
    <span>Require a login or an API key to view the dashboard</span>
  </label>
  <small class="muted">
    Off: anyone who can reach this address can see the dashboard; only actions and settings need the password. On: viewing needs a login too, and programs need a key.
  </small>

  {#if !persistent}
    <p class="banner warn">Keys are kept in memory only and are lost when nvbars restarts. Set <code>NVBARS_SETTINGS</code> or <code>NVBARS_KEYS</code> to a file on a volume.</p>
  {/if}

  <ul class="keys">
    {#each keys as k (k.id)}
      <li>
        <span><strong>{k.name}</strong> <span class="muted mono small">{k.hint}…</span></span>
        <span class="scope" class:act={k.scope === 'actions'}>{k.scope === 'actions' ? 'read + actions' : 'read only'}</span>
        <span class="muted small">made {when(k.created)} · last used {when(k.lastUsed)}</span>
        {#if confirming === k.id}
          <span class="warn small">Anything using it stops working at once.</span>
          <button class="small-btn danger" onclick={() => revoke(k)}>Yes, revoke</button>
          <button class="small-btn" onclick={() => (confirming = null)}>Cancel</button>
        {:else}
          <button class="small-btn" onclick={() => revoke(k)}>Revoke</button>
        {/if}
      </li>
    {:else}
      <li class="muted">No keys yet.</li>
    {/each}
  </ul>

  {#if made}
    <div class="made" role="status">
      <p><strong>Copy this key now.</strong> nvbars keeps only a fingerprint of it, so it cannot be shown again.</p>
      <div class="row">
        <code class="secret">{made.secret}</code>
        <button class="small-btn" onclick={copy}>{copied ? 'Copied' : 'Copy'}</button>
        <button class="small-btn" onclick={() => (made = null)}>Done</button>
      </div>
    </div>
  {/if}

  <form onsubmit={create}>
    <input bind:value={name} placeholder="What uses it, e.g. Unraid widget" aria-label="Key name" required maxlength="60" />
    <select bind:value={scope} aria-label="What the key may do">
      <option value="read">Read only</option>
      <option value="actions">Read + actions (unload, load, pull)</option>
    </select>
    <button type="submit">Create key</button>
  </form>
  <small class="muted">
    A program sends the key in an <code>Authorization: Bearer …</code> header. Keys cannot change settings or make other keys. Actions also need <code>NVBARS_ACTIONS=true</code>. Every action is logged with the key's name.
  </small>
  {#if err}<span class="warn" role="alert">{err}</span>{/if}
</fieldset>

<style>
  fieldset { border: 1px solid var(--line); border-radius: 10px; padding: 12px 14px; display: flex; flex-direction: column; gap: 12px; margin: 0; min-width: 0; }
  legend { color: var(--muted); font-size: 12px; padding: 0 6px; }
  label.check { display: flex; align-items: center; gap: 8px; }
  small, .small { font-size: 12px; }
  code { font-family: var(--mono); font-size: 12px; }
  .keys { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 8px; }
  .keys li { display: flex; flex-wrap: wrap; gap: 4px 14px; align-items: center; padding: 8px 10px; background: var(--raised); border-radius: 8px; }
  .keys li > .small-btn:first-of-type, .keys li > .warn { margin-left: auto; }
  .danger { border-color: var(--warn); color: var(--warn); }
  .scope { font-size: 12px; color: var(--muted); }
  .scope.act { color: var(--warn); }
  .made { border: 1px solid var(--good); border-radius: 8px; padding: 10px 12px; display: flex; flex-direction: column; gap: 8px; }
  .made p { margin: 0; }
  .row { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
  .secret { background: var(--bg); padding: 6px 8px; border-radius: 6px; word-break: break-all; user-select: all; flex: 1 1 320px; }
  .small-btn { font-size: 12px; padding: 3px 10px; min-height: 28px; }
  form { display: grid; grid-template-columns: repeat(auto-fit, minmax(200px, 1fr)); gap: 8px; }
  form button { justify-self: start; }
  select { background: var(--bg); color: inherit; border: 1px solid #2c3240; border-radius: 8px; padding: 6px 8px; font: inherit; }
</style>
