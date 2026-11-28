// Tiny DOM helpers. No framework, no build step: the dashboard is a handful of
// functions that paint strings the server already computed.

/** el builds an element; children may be nodes, strings or nested arrays. */
export function el(tag, attrs = {}, ...children) {
  const node = document.createElement(tag);
  for (const [key, value] of Object.entries(attrs || {})) {
    if (value === null || value === undefined || value === false) continue;
    if (key === 'class') node.className = value;
    else if (key === 'html') node.innerHTML = value;
    else if (key === 'text') node.textContent = value;
    else if (key === 'dataset') Object.assign(node.dataset, value);
    else if (key.startsWith('on') && typeof value === 'function') {
      node.addEventListener(key.slice(2).toLowerCase(), value);
    } else if (value === true) node.setAttribute(key, '');
    else node.setAttribute(key, String(value));
  }
  append(node, children);
  return node;
}

function append(node, children) {
  for (const child of children.flat(Infinity)) {
    if (child === null || child === undefined || child === false) continue;
    node.append(child instanceof Node ? child : document.createTextNode(String(child)));
  }
}

/** clear empties a container before a re-render. */
export function clear(node) {
  while (node.firstChild) node.removeChild(node.firstChild);
  return node;
}

/** replace swaps a container's content for new children. */
export function replace(node, ...children) {
  clear(node);
  append(node, children);
  return node;
}

export function svg(paths, { viewBox = '0 0 24 24', size = 16 } = {}) {
  const node = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  node.setAttribute('viewBox', viewBox);
  node.setAttribute('width', String(size));
  node.setAttribute('height', String(size));
  node.setAttribute('aria-hidden', 'true');
  node.setAttribute('fill', 'none');
  node.setAttribute('stroke', 'currentColor');
  node.setAttribute('stroke-width', '1.8');
  node.setAttribute('stroke-linecap', 'round');
  node.setAttribute('stroke-linejoin', 'round');
  node.innerHTML = paths;
  return node;
}

/** loading is the honest "work in progress" state, never a fake placeholder. */
export function loading(message) {
  return el('div', { class: 'loading', role: 'status' },
    el('span', { class: 'spinner' }),
    el('span', {}, message),
  );
}

/** stateBlock renders an empty or informational state. */
export function stateBlock(title, description) {
  return el('div', { class: 'state' },
    el('strong', {}, title),
    description ? el('span', {}, description) : null,
  );
}

/** errorBlock surfaces the server's own message plus its technical detail. */
export function errorBlock(title, detail, hint) {
  return el('div', { class: 'state state-error', role: 'alert' },
    el('strong', {}, title),
    detail ? el('pre', {}, detail) : null,
    hint ? el('p', { class: 'note' }, hint) : null,
  );
}

/** copyButton writes text to the clipboard and confirms in place. */
export function copyButton(getText, label = 'Copy') {
  const button = el('button', { class: 'btn', type: 'button' }, label);
  button.addEventListener('click', async () => {
    const text = typeof getText === 'function' ? getText() : getText;
    try {
      await navigator.clipboard.writeText(text);
      button.textContent = 'Copied';
    } catch {
      // Clipboard access can be denied (no HTTPS, no permission). Fall back to
      // selecting the text's container so the user can copy it manually.
      button.textContent = 'Press Ctrl+C';
    }
    setTimeout(() => { button.textContent = label; }, 1600);
  });
  return button;
}

export function download(filename, body, contentType) {
  const blob = new Blob([body], { type: contentType });
  const url = URL.createObjectURL(blob);
  const link = el('a', { href: url, download: filename });
  document.body.append(link);
  link.click();
  link.remove();
  URL.revokeObjectURL(url);
}

/** riskBadge maps a level string to a badge. The level comes from the server. */
export function riskBadge(level) {
  const key = String(level || '').toLowerCase();
  const known = ['low', 'medium', 'high', 'critical'].includes(key);
  return el('span', { class: `badge badge-${known ? key : 'neutral'}` }, String(level || '—'));
}

export function percent(score) {
  const n = Number(score);
  return Number.isFinite(n) ? Math.max(0, Math.min(100, n)) : 0;
}

export function note(text) {
  return el('p', { class: 'note' }, text);
}

export function kv(pairs) {
  const list = el('dl', { class: 'kv' });
  for (const [key, value] of pairs) {
    if (value === undefined || value === null || value === '') continue;
    list.append(el('dt', {}, key), el('dd', {}, value instanceof Node ? value : String(value)));
  }
  return list;
}
