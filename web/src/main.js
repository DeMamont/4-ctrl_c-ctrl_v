import { el, replace, riskBadge } from './dom.js';
import { api } from './api.js';
import { state, subscribe, update } from './state.js';
import { render as renderCompare } from './views/compare.js';
import { render as renderEvidence } from './views/evidence.js';
import { render as renderDeterminism } from './views/determinism.js';
import { render as renderExports } from './views/exports.js';

const TABS = [
  { id: 'compare', step: '01', label: 'Patch Comparison', render: renderCompare },
  { id: 'evidence', step: '02', label: 'Evidence', render: renderEvidence },
  { id: 'determinism', step: '03', label: 'Determinism', render: renderDeterminism },
  { id: 'exports', step: '04', label: 'Exports & Rules', render: renderExports },
];

const panel = document.getElementById('panel');
const tabsNav = document.getElementById('tabs');
const controls = document.getElementById('controls');
const enginePill = document.getElementById('engine-pill');
const statusbar = document.getElementById('statusbar');

function setTheme(theme) {
  document.documentElement.dataset.theme = theme;
  try { localStorage.setItem('greenci.theme', theme); } catch { /* private mode */ }
  update({ theme });
}

function bootTheme() {
  let stored = null;
  try { stored = localStorage.getItem('greenci.theme'); } catch { /* private mode */ }
  const prefersLight = window.matchMedia?.('(prefers-color-scheme: light)').matches;
  setTheme(stored || (prefersLight ? 'light' : 'dark'));
}

function paintTabs() {
  replace(tabsNav, TABS.map((tab) => el('button', {
    class: 'tab',
    type: 'button',
    role: 'tab',
    id: `tab-${tab.id}`,
    'aria-controls': 'panel',
    'aria-selected': String(state.tab === tab.id),
    onclick: () => {
      if (state.tab === tab.id) return;
      update({ tab: tab.id });
      panel.focus({ preventScroll: true });
    },
  },
  el('span', { class: 'step' }, tab.step),
  tab.label,
  )));
}

// The global controls are the four knobs the CLI exposes; anything else is
// per-tab and lives inside the tab.
function paintControls() {
  const targetOption = (target) => el('option', {
    value: target.path,
    selected: false,
  }, `${target.label} — ${target.path}`);

  const targetA = el('select', {
    id: 'target-a',
    'aria-label': 'Patch A target',
    onchange: (event) => {
      update(resetForTarget(event.target.value, 'targetA'));
    },
  }, state.targets.map(targetOption));
  targetA.value = state.targetA;

  const targetB = el('select', {
    id: 'target-b',
    'aria-label': 'Patch B target',
    onchange: (event) => {
      update(resetForTarget(event.target.value, 'targetB'));
    },
  }, state.targets.map(targetOption));
  targetB.value = state.targetB;

  const failOn = el('select', {
    id: 'fail-on',
    'aria-label': 'Fail-on threshold',
    onchange: (event) => update({ failOn: event.target.value }),
  }, ['none', 'low', 'medium', 'high', 'critical'].map((value) =>
    el('option', { value }, value === 'none' ? 'fail-on: none' : `fail-on: ${value}`)));
  failOn.value = state.failOn;

  const context = el('select', {
    id: 'context',
    'aria-label': 'Context lines',
    onchange: (event) => update({ context: Number(event.target.value) }),
  }, [0, 1, 2, 3].map((value) => el('option', { value }, `context: ${value}`)));
  context.value = String(state.context);

  const runs = el('select', {
    id: 'runs',
    'aria-label': 'Verify runs',
    onchange: (event) => update({ runs: Number(event.target.value) }),
  }, [2, 3, 5, 7, 10].map((value) => el('option', { value }, `verify: ${value}×`)));
  runs.value = String(state.runs);

  const customActive = state.customRules
    ? el('span', { class: 'pill pill-warn' }, el('span', { class: 'dot' }), `custom rules: ${state.customRulesLabel || 'sandbox'}`)
    : el('span', { class: 'pill' }, el('span', { class: 'dot' }), 'rules: rules.json');

  replace(controls,
    el('div', { class: 'field' }, el('label', { for: 'target-a' }, 'A'), targetA),
    el('div', { class: 'field' }, el('label', { for: 'target-b' }, 'B'), targetB),
    el('div', { class: 'field' }, el('label', { for: 'fail-on' }, ''), failOn),
    el('div', { class: 'field' }, el('label', { for: 'context' }, ''), context),
    el('div', { class: 'field' }, el('label', { for: 'runs' }, ''), runs),
    customActive,
  );
}

function paintEngine() {
  const engine = state.engine;
  if (!engine) {
    replace(enginePill, el('span', { class: 'pill' }, el('span', { class: 'dot' }), 'engine: probing…'));
    return;
  }
  const live = engine.mode === 'engine';
  replace(enginePill, el('span', {
    class: `pill ${live ? 'pill-ok' : 'pill-warn'}`,
    title: engine.detail || engine.command,
  },
  el('span', { class: 'dot' }),
  live ? 'live analyzer' : 'captured fixtures',
  ));
}

function paintStatusBar() {
  const parts = [];
  if (state.status) parts.push(el('span', {}, state.status));
  const target = state.tab === 'compare'
    ? `${state.targetA} ↔ ${state.targetB}`
    : state.tab === 'determinism' || state.tab === 'evidence'
      ? (state.focus || state.targetB)
      : state.targetB;
  parts.push(el('span', {}, 'target: ', el('b', {}, target || '—')));
  parts.push(el('span', { class: 'sep' }, '|'));
  parts.push(el('span', {}, 'fail-on: ', el('b', {}, state.failOn)));
  if (state.engine) {
    parts.push(el('span', { class: 'sep' }, '|'));
    parts.push(el('span', {}, 'engine: ', el('b', {}, state.engine.mode === 'engine' ? 'python analyzer' : 'fixtures')));
  }
  parts.push(el('span', { class: 'sep' }, '|'));
  parts.push(el('span', {}, 'offline · no telemetry · no network'));
  replace(statusbar, parts);
}

function paintPanel() {
  if (!state.ready) {
    replace(panel, el('div', { class: 'loading', role: 'status' },
      el('span', { class: 'spinner' }),
      el('span', {}, 'Reading targets and probing the analyzer…')));
    return;
  }
  const tab = TABS.find((entry) => entry.id === state.tab) || TABS[0];
  replace(panel, tab.render());
}

function paintAll() {
  paintTabs();
  paintControls();
  paintEngine();
  paintStatusBar();
  paintPanel();
}

// The header is rebuilt only when its own inputs change; the panel repaints on
// every state change so a view can show its own loading state.
let headerKey = '';
subscribe(() => {
  const key = `${state.tab}|${state.focus}|${state.targetA}|${state.targetB}|${state.failOn}|${state.context}|${state.runs}|${state.theme}|${state.engine?.mode}|${state.customRulesLabel}|${state.status}|${state.targets.length}`;
  if (key === headerKey) {
    paintPanel();
    return;
  }
  headerKey = key;
  paintTabs();
  paintControls();
  paintEngine();
  paintStatusBar();
  paintPanel();
});

document.addEventListener('click', (event) => {
  const action = event.target.closest('[data-action="toggle-theme"]');
  if (action) setTheme(state.theme === 'dark' ? 'light' : 'dark');
});

async function boot() {
  bootTheme();
  replace(panel, el('div', { class: 'loading', role: 'status' },
    el('span', { class: 'spinner' }), el('span', {}, 'Reading targets and probing the analyzer…')));

  try {
    const payload = await api.targets();
    const targets = Array.isArray(payload.targets) ? payload.targets : [];
    if (targets.length === 0) {
      replace(panel, el('div', { class: 'state' },
        el('strong', {}, 'No analyzable target found'),
        el('span', {}, 'The server found no benchmarks/* or greenci/testdata/patch_* directory in the workspace.')));
      return;
    }
    const preferred = (needle) => targets.find((t) => t.path.endsWith(needle))?.path || targets[0].path;
    update({
      targets,
      engine: payload.engine || null,
      targetA: preferred('patch_a'),
      targetB: preferred('patch_b'),
      ready: true,
    });
  } catch (error) {
    if (error.name === 'AbortError') return;
    replace(panel, el('div', { class: 'state state-error', role: 'alert' },
      el('strong', {}, error.message),
      error.detail ? el('pre', {}, error.detail) : null));
  }
}

boot();

// Switching a patch invalidates every response that was computed from it. The
// signatures make that safe; clearing keeps the UI from flashing stale numbers.
function resetForTarget(value, key) {
  return {
    [key]: value,
    focus: '', simulateEntry: '',
    compare: null, compareSig: null, compareError: null,
    analyze: null, analyzeSig: null, analyzeError: null,
    verify: null, verifySig: null, verifyError: null,
    simulate: null, simulateSig: null,
    preview: null, previewSig: null, previewError: null,
    sarif: null, sarifSig: null, sarifError: null,
    jsonExport: null, jsonExportSig: null, jsonExportError: null,
    sandbox: null, sandboxError: null,
  };
}
