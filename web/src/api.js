// Every number on this dashboard comes from these endpoints. There is no local
// calculation anywhere in the frontend: the API is the same pipeline the CLI runs.

class ApiError extends Error {
  constructor(message, { status = 0, detail = '' } = {}) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.detail = detail;
  }
}

async function request(path, { method = 'GET', body, signal, contentType } = {}) {
  const init = { method, signal, headers: {}, cache: 'no-store' };
  if (body !== undefined) {
    init.headers['Content-Type'] = 'application/json';
    init.body = typeof body === 'string' ? body : JSON.stringify(body);
  }

  let response;
  try {
    response = await fetch(path, init);
  } catch (error) {
    if (error.name === 'AbortError') throw error;
    throw new ApiError('Cannot reach the local greenci server.', {
      detail: `${error.message}\n\nIs the server still running? Start it with: make web`,
    });
  }

  if (!response.ok) {
    let payload = null;
    try {
      payload = await response.json();
    } catch {
      // Non-JSON error body: fall through to the status text.
    }
    throw new ApiError(payload?.error || `Request failed (${response.status})`, {
      status: response.status,
      detail: payload?.detail || response.statusText || '',
    });
  }

  if (contentType === 'text') return response.text();
  return response.json();
}

export const api = {
  ApiError,

  health: (signal) => request('/api/health', { signal }),

  targets: (signal) => request('/api/targets', { signal }),

  rules: (signal) => request('/api/rules', { signal }),

  analyze: (payload, signal) => request('/api/analyze', { method: 'POST', body: payload, signal }),

  compare: (payload, signal) => request('/api/compare', { method: 'POST', body: payload, signal }),

  verify: (payload, signal) => request('/api/verify', { method: 'POST', body: payload, signal }),

  simulate: (payload, signal) => request('/api/simulate', { method: 'POST', body: payload, signal }),

  markdownPreview: (payload, signal) =>
    request('/api/export/markdown?preview=1', { method: 'POST', body: payload, signal }),

  markdown: (payload, signal) =>
    request('/api/export/markdown', { method: 'POST', body: payload, signal, contentType: 'text' }),

  sarif: (payload, signal) =>
    request('/api/export/sarif', { method: 'POST', body: payload, signal, contentType: 'text' }),

  json: (payload, signal) =>
    request('/api/export/json', { method: 'POST', body: payload, signal, contentType: 'text' }),
};
