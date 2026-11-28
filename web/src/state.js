// App state + a tiny subscription bus. Views are pure render functions over this
// state; they never mutate a report, they only display what the API returned.

const listeners = new Set();

export const state = {
  tab: 'compare',
  theme: 'dark',
  // ready flips once the target list has been read; views hold off until then
  // so the dashboard never fires a request with an empty target.
  ready: false,
  targets: [],
  engine: null,
  targetA: '',
  targetB: '',
  // focus is the patch the single-target tabs look at. It follows patch B by
  // default because that is where the interesting report is.
  focus: '',
  failOn: 'none',
  context: 1,
  runs: 5,
  customRules: null,
  customRulesLabel: '',
  // Per-view responses plus the signature of the inputs they were produced for,
  // so a re-render can tell a finished response from a stale one.
  compare: null,
  compareSig: null,
  compareError: null,
  analyze: null,
  analyzeSig: null,
  analyzeError: null,
  verify: null,
  verifySig: null,
  verifyError: null,
  simulate: null,
  simulateSig: null,
  simulateEntry: '',
  preview: null,
  previewSig: null,
  previewError: null,
  sarif: null,
  sarifSig: null,
  sarifError: null,
  jsonExport: null,
  jsonExportSig: null,
  jsonExportError: null,
  rules: null,
  rulesError: null,
  rulesDraft: null,
  sandbox: null,
  sandboxError: null,
  status: '',
};

export function subscribe(fn) {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

export function update(patch) {
  Object.assign(state, patch);
  for (const fn of listeners) fn(state);
}
