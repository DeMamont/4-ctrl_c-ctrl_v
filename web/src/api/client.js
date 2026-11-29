// The single HTTP surface of the dashboard.
//
// Every number on screen originates in one of these endpoints: the frontend
// formats what the pipeline returned and never computes risk, sorts findings or
// renders Markdown/SARIF itself.

export class ApiError extends Error {
  constructor(message, { status = 0, detail = '' } = {}) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.detail = detail;
  }
}

/**
 * @typedef {Object} ResponseMeta
 * @property {'engine'|'fixture'} source where the report came from
 * @property {string} sha256 canonical JSON hash
 * @property {string} reproduce_command CLI command that replays the run
 * @property {string[]} warnings
 */

/**
 * @typedef {Object} RulesOrigin
 * @property {boolean} custom true when a sandbox document was sent
 * @property {string} [label] that document's name
 * @property {string} [path] the repository file, when nothing was sent
 */

/**
 * @typedef {Object} RulesField
 * @property {string} key canonical dot path
 * @property {string} label short name for the input
 * @property {'number'|'strings'} kind which input to render
 * @property {any} default the value a run uses when nothing sets it
 * @property {number} [min] lower bound the analyzer clamps to
 * @property {number} [max] upper bound
 * @property {string} [unit] what the number counts
 * @property {string} effect what moving this value does to a report
 * @property {boolean} [advanced] rarely touched; hidden behind a disclosure
 * @property {string[]} order every accepted spelling, weakest first
 */

/**
 * @typedef {Object} RulesResponse
 * @property {string} path
 * @property {boolean} exists
 * @property {boolean} valid
 * @property {object|null} content
 * @property {string} raw
 * @property {string} sha256
 * @property {boolean} defaults
 * @property {object} default_document
 * @property {object} effective the document a run would use
 * @property {RulesField[]} schema the knobs that change a score
 * @property {string[]} [warnings]
 */

/**
 * @typedef {Object} AnalyzeResponse
 * @property {FinalReport} report
 * @property {GateDecision} gate
 * @property {'engine'|'fixture'} source
 * @property {RulesOrigin} rules which document produced this report
 * @property {string} sha256
 * @property {string} reproduce_command
 * @property {string[]} warnings
 */

/**
 * @typedef {Object} GateDecision
 * @property {string} fail_on
 * @property {boolean} gate_passed
 * @property {number} exit_code
 * @property {string} reason
 * @property {string} effective_risk_level
 * @property {string} escalating_severity
 */

/**
 * @typedef {Object} UploadResponse
 * @property {{path: string, label: string, kind: string, engine_ready: boolean, files?: string[]}} target
 * @property {string[]} files
 * @property {string} [note]
 */

async function request(path, { method = 'GET', body, signal, contentType = 'json' } = {}) {
  const init = { method, signal, headers: {}, cache: 'no-store' };
  if (body !== undefined && !(body instanceof FormData)) {
    init.headers['Content-Type'] = 'application/json';
    init.body = typeof body === 'string' ? body : JSON.stringify(body);
  } else if (body !== undefined) {
    // FormData sets its own multipart boundary; naming a Content-Type here
    // would strip it and the server could not parse the parts.
    init.body = body;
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
  health: (signal) => request('/api/health', { signal }),

  targets: (signal) => request('/api/targets', { signal }),

  /**
   * upload attaches real source files as a new target. The server stores them in
   * the workspace and returns the target, which the session then selects — that
   * new path is what re-triggers every report.
   */
  upload: (files, signal) => {
    const body = new FormData();
    for (const file of files) body.append('file', file, file.name);
    return request('/api/targets/upload', { method: 'POST', body, signal });
  },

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

/** errorInfo normalises whatever a rejected promise carried into UI props. */
export function errorInfo(error) {
  if (!error) return null;
  return {
    message: error.message || String(error),
    detail: error.detail || '',
    status: error.status || 0,
  };
}
