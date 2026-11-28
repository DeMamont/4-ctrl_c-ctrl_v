import { el, loading, errorBlock, stateBlock, copyButton, download, note, kv } from '../dom.js';
import { api } from '../api.js';
import { state, update } from '../state.js';
import { query, signature } from '../query.js';
import { sectionHead, targetPicker } from '../components.js';

/** currentTarget is the patch every artefact on this tab is generated for. */
function currentTarget() {
  return state.focus || state.targetB || state.targetA;
}

/** render hosts the two deliverables: the review comment and the rules sandbox. */
export function render() {
  ensureRules();
  return el('div', { class: 'stack' },
    sectionHead(
      'Exports & Rules',
      'The artefacts a reviewer actually consumes — and a sandbox for the rules file, so a threshold can be tried without touching the repository.',
      targetPicker(currentTarget(), (value) => update({ focus: value }))),
    previewSection(),
    artefactsSection(),
    rulesSection(),
  );
}

function previewSignature() {
  return signature('preview', currentTarget(), state.failOn, state.context, state.runs, state.customRules);
}

function previewSection() {
  const sig = previewSignature();

  if (state.previewError) {
    return el('section', { class: 'card' },
      el('h2', {}, 'GitHub review comment'),
      errorBlock('Could not build the preview', state.previewError.message, state.previewError.detail));
  }

  if (!state.preview || state.previewSig !== sig) {
    if (state.previewSig !== sig) void loadPreview(sig);
    return el('section', { class: 'card' },
      el('h2', {}, 'GitHub review comment'),
      loading('Rendering the review comment…'));
  }

  const { markdown, html, sha256, source } = state.preview;

  return el('section', { class: 'card' },
    el('div', { class: 'spread', style: 'margin-bottom:12px' },
      el('h2', { style: 'margin:0' }, 'GitHub review comment'),
      el('div', { class: 'row' },
        el('span', { class: `pill ${source === 'engine' ? 'pill-ok' : 'pill-warn'}` },
          el('span', { class: 'dot' }), source === 'engine' ? 'live analyzer' : 'captured fixture'),
        copyButton(() => state.preview.markdown, 'Copy Markdown'),
        el('button', {
          class: 'btn',
          type: 'button',
          onclick: () => download('review.md', state.preview.markdown, 'text/markdown'),
        }, 'Download review.md'))),
    el('p', { class: 'section-lede', style: 'margin-bottom:12px' },
      'Exactly what a bot would post on the pull request. The HTML below is rendered by the Go server, not by this page — the frontend never parses Markdown.'),
    el('div', { class: 'md-preview', html }),
    el('div', { class: 'row', style: 'margin-top:12px' },
      el('span', { class: 'hint' }, `report sha256 ${sha256}`)));
}

function artefactsSection() {
  return el('div', { class: 'grid grid-2' },
    machineSection({
      title: 'SARIF 2.1.0',
      description: 'For the VS Code Problems panel and GitHub code scanning.',
      key: 'sarif',
      fetch: (payload) => api.sarif(payload),
      filename: 'report.sarif',
      contentType: 'application/json',
    }),
    machineSection({
      title: 'Canonical JSON',
      description: 'The bytes the SHA-256 is computed over.',
      key: 'jsonExport',
      fetch: (payload) => api.json(payload),
      filename: 'report.json',
      contentType: 'application/json',
    }),
  );
}

function machineSection({ title, description, key, fetch, filename, contentType }) {
  const sig = signature(key, currentTarget(), state.failOn, state.context, state.customRules);
  const sigKey = `${key}Sig`;
  const errorKey = `${key}Error`;

  if (state[errorKey]) {
    return el('section', { class: 'card' },
      el('h2', {}, title),
      errorBlock(`Could not build ${title}`, state[errorKey].message, state[errorKey].detail));
  }

  if (state[key] === null || state[key] === undefined || state[sigKey] !== sig) {
    if (state[sigKey] !== sig) void loadArtefact(key, sigKey, errorKey, sig, fetch);
    return el('section', { class: 'card' }, el('h2', {}, title), loading(`Rendering ${title}…`));
  }

  const body = state[key];

  return el('section', { class: 'card' },
    el('div', { class: 'spread', style: 'margin-bottom:10px' },
      el('h2', { style: 'margin:0' }, title),
      el('div', { class: 'row' },
        copyButton(() => state[key], 'Copy'),
        el('button', {
          class: 'btn',
          type: 'button',
          onclick: () => download(filename, state[key], contentType),
        }, `Download`))),
    el('p', { class: 'note', style: 'margin:0 0 10px' }, description),
    el('pre', { class: 'raw' }, truncate(body)));
}

function truncate(body) {
  const text = String(body ?? '');
  return text.length > 12000 ? `${text.slice(0, 12000)}\n… (${text.length - 12000} more characters in the download)` : text;
}

function rulesSection() {
  const rules = state.rules;
  const draft = state.rulesDraft ?? (rules?.raw || '');

  const status = state.sandbox
    ? el('div', { class: 'sim-summary', style: 'margin-top:12px' }, state.sandbox)
    : null;

  const editor = rules?.error
    ? errorBlock('Could not read rules.json', rules.error.message, rules.error.detail)
    : el('textarea', {
      spellcheck: 'false',
      rows: '16',
      'aria-label': 'Rules JSON',
      oninput: (event) => { state.rulesDraft = event.target.value; },
    }, draft || '{\n  \n}');

  // The buttons read the live textarea rather than the value captured when this
  // section was rendered: typing does not repaint, so a captured `draft` would
  // be one edit behind.
  const currentDraft = () => editor.value ?? draft;

  return el('section', { class: 'card' },
    el('div', { class: 'spread', style: 'margin-bottom:12px' },
      el('h2', { style: 'margin:0' }, 'Rules sandbox'),
      el('div', { class: 'row' },
        rules?.exists
          ? el('span', { class: 'pill pill-ok' }, el('span', { class: 'dot' }), 'rules.json')
          : el('span', { class: 'pill pill-warn' }, el('span', { class: 'dot' }), 'engine defaults'),
        rules?.sha256 ? el('span', { class: 'hint' }, `sha256 ${rules.sha256.slice(0, 12)}…`) : null)),

    el('p', { class: 'section-lede', style: 'margin-bottom:12px' },
      'Edit the rules and apply them to the next run. Your edits are written to a private temp file — the repository rules.json is never modified.'),

    editor,

    el('div', { class: 'row', style: 'margin-top:12px' },
      el('button', {
        class: 'btn btn-primary',
        type: 'button',
        onclick: () => applyRules(currentDraft(), 'sandbox'),
      }, 'Apply to this session'),
      el('button', {
        class: 'btn',
        type: 'button',
        disabled: !state.customRules,
        onclick: () => {
          state.rulesDraft = rules?.raw || '';
          update({
            customRules: null, customRulesLabel: '', sandbox: null,
            compare: null, compareSig: null, analyze: null, analyzeSig: null,
            verify: null, verifySig: null, preview: null, previewSig: null,
            sarif: null, sarifSig: null, jsonExport: null, jsonExportSig: null,
            status: 'rules reset to the repository file',
          });
        },
      }, 'Reset to repository rules'),
      el('button', {
        class: 'btn',
        type: 'button',
        onclick: () => {
          if (!rules?.raw) return;
          state.rulesDraft = rules.raw;
          update({ status: 'rules editor reset to rules.json' });
        },
      }, 'Revert editor')),

    status,

    el('div', { class: 'grid grid-2', style: 'margin-top:16px' },
      el('div', {},
        el('div', { class: 'hint', style: 'margin-bottom:6px' }, 'how the sandbox works'),
        el('ul', { class: 'note', style: 'margin:0; padding-left:18px' },
          el('li', {}, 'The JSON is validated by the same code the CLI uses.'),
          el('li', {}, 'Applied rules travel with every later request as custom_rules.'),
          el('li', {}, 'Nothing is written next to rules.json; the temp file is removed after the run.'))),
      rules?.exists === false
        ? el('div', {},
          el('div', { class: 'hint', style: 'margin-bottom:6px' }, 'note'),
          el('p', { class: 'note', style: 'margin:0' },
            'No rules.json in this checkout. The analyzer falls back to its built-in defaults; paste a JSON object here to override them for the session.'))
        : null),
  );
}

function applyRules(text, label) {
  const trimmed = String(text || '').trim();
  if (!trimmed) {
    update({ sandbox: 'Nothing to apply: the editor is empty.', status: 'sandbox: empty rules' });
    return;
  }
  let parsed;
  try {
    parsed = JSON.parse(trimmed);
  } catch (error) {
    update({ sandbox: `Not valid JSON: ${error.message}`, status: 'sandbox: invalid JSON' });
    return;
  }
  if (parsed === null || typeof parsed !== 'object' || Array.isArray(parsed)) {
    update({ sandbox: 'The rules document must be a JSON object.', status: 'sandbox: invalid shape' });
    return;
  }
  // Captured fixtures were produced with the repository rules. Reusing them
  // under different rules would show a score those rules never produced, so the
  // server refuses - say why here instead of letting a 422 look like a bug.
  if (state.engine && state.engine.mode !== 'engine') {
    update({
      sandbox: 'Sandbox rules need a live analyzer. This server is showing captured fixtures, which were scanned with rules.json — re-run without them to compare a different rules document.',
      status: 'sandbox: needs a live analyzer',
    });
    return;
  }

  update({
    customRules: parsed,
    customRulesLabel: label,
    sandbox: null,
    compare: null, compareSig: null, analyze: null, analyzeSig: null,
    verify: null, verifySig: null, preview: null, previewSig: null,
    sarif: null, sarifSig: null, jsonExport: null, jsonExportSig: null,
    status: 'sandbox rules applied to this session',
  });
}

function loadPreview(sig) {
  return query(sig, () => api.markdownPreview({
    target: currentTarget(),
    fail_on: state.failOn,
    context: state.context,
    runs: state.runs,
    custom_rules: state.customRules,
  }), ({ data, error }) => {
    if (error) {
      update({ previewError: error, previewSig: null });
      return;
    }
    update({ preview: data, previewSig: sig, previewError: null });
  });
}

function loadArtefact(key, sigKey, errorKey, sig, fetch) {
  return query(sig, () => fetch({
    target: currentTarget(),
    fail_on: state.failOn,
    context: state.context,
    custom_rules: state.customRules,
  }), ({ data, error }) => {
    if (error) {
      update({ [errorKey]: error, [sigKey]: null });
      return;
    }
    update({ [key]: data, [sigKey]: sig, [errorKey]: null });
  });
}

/** ensureRules loads the repository rules document the sandbox starts from. */
function ensureRules() {
  if (state.rules || state.rulesError) return;
  void query(signature('rules'), () => api.rules(), ({ data, error }) => {
    if (error) {
      update({ rulesError: error, rules: { error } });
      return;
    }
    update({ rules: data, rulesDraft: data.raw || '' });
  });
}
