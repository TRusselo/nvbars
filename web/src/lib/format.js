export const gb = (bytes) => (bytes / 2 ** 30).toFixed(1) + ' GB';

// Small sizes read better in MB.
export const size = (bytes) => (bytes < 2 ** 30 ? Math.round(bytes / 2 ** 20) + ' MB' : gb(bytes));

export const shortUUID = (u) => (u.length > 16 ? u.slice(0, 8) + '…' + u.slice(-4) : u);

export const shortName = (n) => n.replace(/^NVIDIA /, '');

export const pct = (v) => (v < 10 && v > 0 ? v.toFixed(1) : Math.round(v)) + '%';

export function unloadsIn(iso) {
  const ms = new Date(iso) - Date.now();
  if (ms > 365 * 24 * 3600e3) return 'stays loaded';
  if (ms < 60e3) return 'unloading soon';
  const min = Math.round(ms / 60e3);
  return min < 90 ? `unloads in ${min} min` : `unloads in ${Math.round(min / 60)} h`;
}

export function spill(m) {
  if (!m.size || m.size_vram >= m.size) return '';
  const cpu = m.size - m.size_vram;
  return `${Math.floor((cpu * 100) / m.size)}% on CPU (${gb(cpu)}): slow`;
}

export function ago(iso) {
  const s = Math.max(0, (Date.now() - new Date(iso)) / 1000);
  if (s < 60) return 'just now';
  if (s < 3600) return `${Math.round(s / 60)} min ago`;
  if (s < 86400) return `${Math.round(s / 3600)} h ago`;
  return `${Math.round(s / 86400)} d ago`;
}

// A stable left-to-right order for the containers on one card. Biggest first,
// but a neighbour only moves ahead when it is clearly bigger (25% and a
// minimum step), so bars do not swap places on every poll.
// items: [{ name, w }]. prev: the order from last time.
export function stableOrder(prev, items, minStep = 64) {
  const w = new Map(items.map((i) => [i.name, i.w]));
  const order = prev.filter((n) => w.has(n));
  const fresh = items.filter((i) => !order.includes(i.name)).sort((a, b) => b.w - a.w || a.name.localeCompare(b.name));
  for (const f of fresh) {
    const at = order.findIndex((n) => w.get(n) < f.w);
    order.splice(at < 0 ? order.length : at, 0, f.name);
  }
  for (let pass = 0; pass < order.length; pass++) {
    let moved = false;
    for (let i = 0; i < order.length - 1; i++) {
      const a = w.get(order[i]);
      const b = w.get(order[i + 1]);
      if (b > a * 1.25 + minStep) {
        [order[i], order[i + 1]] = [order[i + 1], order[i]];
        moved = true;
      }
    }
    if (!moved) break;
  }
  return order;
}

// Copies text and says whether it worked. The Clipboard API only exists on
// https pages and localhost, and nvbars is usually opened over plain http on
// a LAN address, so fall back to selecting a hidden field and copying that.
export async function copyText(text) {
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // fall through to the older method
  }
  const box = document.createElement('textarea');
  box.value = text;
  box.setAttribute('readonly', '');
  box.style.cssText = 'position:fixed;top:0;left:0;opacity:0;pointer-events:none';
  document.body.appendChild(box);
  box.select();
  box.setSelectionRange(0, text.length);
  let ok = false;
  try {
    ok = document.execCommand('copy');
  } catch {
    ok = false;
  }
  box.remove();
  return ok;
}
