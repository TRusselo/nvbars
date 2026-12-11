export const gb = (bytes) => (bytes / 2 ** 30).toFixed(1) + ' GB';

export const shortUUID = (u) => (u.length > 16 ? u.slice(0, 8) + '…' + u.slice(-4) : u);

export const shortName = (n) => n.replace(/^NVIDIA /, '');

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
