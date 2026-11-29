// Formatting helpers. Everything here turns a server-provided value into text;
// nothing decides a score, a verdict or an ordering.

export function shortHash(hash, length = 12) {
  if (!hash) return '';
  return hash.length <= length ? hash : `${hash.slice(0, length)}…`;
}

export function count(n, one, many) {
  return `${n} ${n === 1 ? one : many}`;
}

/** metricValue renders a number without inventing precision. */
export function metricValue(value) {
  if (typeof value !== 'number' || !Number.isFinite(value)) return '—';
  return Number.isInteger(value) ? String(value) : value.toFixed(2);
}

export function riskTone(level) {
  const key = String(level || '').toLowerCase();
  return ['low', 'medium', 'high', 'critical'].includes(key) ? key : 'neutral';
}

/** shortPath names a patch: the attached file, the fixture label, or its directory. */
export function shortPath(path) {
  return path ? String(path) : '—';
}

/** deltaTone colours a comparison delta by its direction, not its magnitude. */
export function deltaTone(delta) {
  if (!delta || delta === '0' || delta === '+0') return 'delta-flat';
  return String(delta).startsWith('-') ? 'delta-down' : 'delta-up';
}

/** truncate keeps a large payload readable without hiding that it was cut. */
export function truncate(text, limit = 12000) {
  const value = String(text ?? '');
  if (value.length <= limit) return value;
  return `${value.slice(0, limit)}\n… (${value.length - limit} more characters in the download)`;
}

export async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    return false;
  }
}
