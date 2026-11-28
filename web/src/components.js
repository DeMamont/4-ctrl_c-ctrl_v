import { el, kv, riskBadge, copyButton, note } from './dom.js';
import { state } from './state.js';

// Shared presentational pieces. Everything here formats server-provided values;
// nothing derives a score, a verdict or an ordering.

export function sectionHead(title, lede, ...actions) {
  return el('div', { class: 'spread' },
    el('div', {},
      el('h1', { class: 'section-title' }, title),
      lede ? el('p', { class: 'section-lede' }, lede) : null),
    actions.length ? el('div', { class: 'row' }, actions) : null,
  );
}

/** scoreTile shows one patch's headline numbers, all from the report. */
export function scoreTile({ label, path, report, tone }) {
  return el('div', { class: `score-tile ${tone || ''}` },
    el('div', { class: 'score-label' }, label),
    el('div', { class: 'score-value' }, `${report.risk_score}`, el('small', {}, '/100')),
    el('div', { class: 'row', style: 'margin-top:6px' }, riskBadge(report.risk_level)),
    el('div', { class: 'score-facts' },
      el('span', {}, path || report.target_path),
      el('span', {}, `${report.findings?.length ?? 0} finding${(report.findings?.length ?? 0) === 1 ? '' : 's'}`),
      el('span', {}, `${report.metrics?.duplication_count ?? 0} duplicated cluster${(report.metrics?.duplication_count ?? 0) === 1 ? '' : 's'}`),
    ),
  );
}

/** provenanceBar names the engine that produced the report (or the fixture). */
export function provenanceBar({ engine, sha256, source, extras = [] }) {
  const items = [];
  if (source) {
    items.push(el('span', { class: `pill ${source === 'engine' ? 'pill-ok' : 'pill-warn'}` },
      el('span', { class: 'dot' }),
      source === 'engine' ? 'live analyzer' : 'captured fixture'));
  }
  if (engine?.tool_version) items.push(el('span', { class: 'pill' }, `engine v${engine.tool_version}`));
  if (engine?.rules_version) items.push(el('span', { class: 'pill' }, `rules v${engine.rules_version}`));
  if (engine?.rules_hash) items.push(el('span', { class: 'pill' }, `rules ${engine.rules_hash}`));
  if (engine?.analyzed_files_count) items.push(el('span', { class: 'pill' }, `${engine.analyzed_files_count} files`));
  for (const language of engine?.languages_detected || []) {
    items.push(el('span', { class: 'pill' }, language));
  }
  for (const extra of extras) items.push(extra);
  if (sha256) {
    items.push(el('span', { class: 'pill', title: 'SHA-256 of the canonical JSON report' },
      `sha256 ${sha256.slice(0, 12)}…`));
  }
  return el('div', { class: 'row' }, items);
}

export function metricsGrid(metrics) {
  const cards = [
    ['duplication_count', 'Duplicated clusters', 'Independent definitions of one rule found by the engine.'],
    ['max_nesting_depth', 'Max nesting depth', 'Deepest branch chain in a single function.'],
    ['magic_numbers', 'Magic numbers', 'Literals outside the rules file allow-list.'],
    ['diff_bloat_ratio', 'Diff bloat ratio', 'Share of churn that adds no logic.'],
    ['empty_test_asserts', 'Empty test asserts', 'Tests that assert nothing.'],
  ];
  return el('div', { class: 'grid grid-3' }, cards.map(([key, label, hint]) => {
    const value = metrics?.[key];
    const shown = typeof value === 'number'
      ? (Number.isInteger(value) ? String(value) : value.toFixed(2))
      : '—';
    return el('div', { class: 'metric-card', title: hint },
      el('div', { class: 'metric-label' }, label),
      el('div', { class: 'metric-value' }, shown),
      el('div', { class: 'metric-note' }, key.replaceAll('_', ' ')),
    );
  }));
}

/** snippet renders one evidence block exactly as the report carries it. */
export function snippet(block, { label } = {}) {
  if (!block || !block.file) return null;
  return el('div', { class: 'snippet' },
    el('div', { class: 'snippet-head' },
      el('span', {}, `${block.file}:${block.start_line}${block.end_line !== block.start_line ? `-${block.end_line}` : ''}`),
      label ? el('span', {}, label) : null),
    el('pre', { class: 'code' }, (block.lines || []).map((line) =>
      el('div', { class: `code-line${line.highlighted ? ' hit' : ''}` },
        el('span', { class: 'ln' }, String(line.number)),
        el('span', { class: 'txt' }, line.content || ' ')))),
  );
}

export function commandBlock(command) {
  return el('div', { class: 'cmd' },
    el('code', {}, command),
    copyButton(() => command, 'Copy'));
}

export function warningsList(warnings) {
  if (!warnings || warnings.length === 0) return null;
  return el('ul', { class: 'warn-list' }, warnings.map((warning) => el('li', {}, warning)));
}

export function gateLine(gate) {
  if (!gate) return null;
  return el('span', { class: `pill ${gate.gate_passed ? 'pill-ok' : 'pill-danger'}` },
    el('span', { class: 'dot' }),
    gate.gate_passed
      ? `gate passes (exit ${gate.exit_code})`
      : `gate fails (exit ${gate.exit_code})`);
}

export function explain(text) {
  return el('p', { class: 'note' }, text);
}

export { kv, note, riskBadge, copyButton };

/** targetPicker lets a single-target tab choose which patch to inspect. */
export function targetPicker(value, onChange, { label = 'patch' } = {}) {
  const select = el('select', {
    'aria-label': 'Target to inspect',
    onchange: (event) => onChange(event.target.value),
  }, state.targets.map((target) => el('option', { value: target.path }, `${target.label} — ${target.path}`)));
  select.value = value;
  return el('div', { class: 'field' }, el('label', {}, label), select);
}
