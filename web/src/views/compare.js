import { el, replace, loading, errorBlock, riskBadge, note } from '../dom.js';
import { api } from '../api.js';
import { state, update } from '../state.js';
import { query, signature } from '../query.js';
import { sectionHead, provenanceBar, commandBlock, warningsList } from '../components.js';

/** render paints the hero view: verdict, the two scores, the metric table. */
export function render() {
  const sig = signature('compare', state.targetA, state.targetB, state.failOn, state.context, state.customRules);

  if (state.compareError) {
    return el('div', { class: 'stack' },
      header(),
      errorBlock('Comparison failed', state.compareError.message, state.compareError.detail));
  }

  if (!state.compare || state.compareSig !== sig) {
    if (state.compareSig !== sig) void load(sig);
    return el('div', { class: 'stack' },
      header(),
      loading(`Comparing ${state.targetA} against ${state.targetB}…`));
  }

  const { comparison, source, reproduce_command: reproduce, warnings } = state.compare;
  const rows = comparison.metrics || [];
  const regressed = rows.some((row) => row.regression);

  return el('div', { class: 'stack' },
    header(),
    el('section', { class: `hero ${regressed ? 'hero-warn' : 'hero-ok'}` },
      el('div', { class: 'row' },
        el('span', { class: 'badge badge-neutral' }, 'verdict'),
        el('span', { class: 'pill' }, `schema ${comparison.schema_version}`),
        el('span', { class: 'pill' }, comparison.preferred
          ? `preferred: ${shortPath(comparison.preferred)}`
          : 'equivalent'),
        warnings?.length
          ? el('span', { class: 'pill pill-warn' }, `${warnings.length} warning${warnings.length === 1 ? '' : 's'}`)
          : null),
      el('p', { class: 'hero-verdict' }, comparison.verdict),
      el('div', { class: 'hero-scores' },
        scoreTile('Patch A', state.targetA, comparison.a, ''),
        el('div', { class: 'score-arrow', 'aria-hidden': 'true' }, '→'),
        scoreTile('Patch B', state.targetB, comparison.b, regressed ? 'regressed' : 'improved')),
      el('div', { class: 'hero-meta' }, provenanceBar({ engine: comparison.b?.engine, source: source?.b }))),

    el('section', { class: 'card flush' },
      el('table', { class: 'data' },
        el('thead', {},
          el('tr', {},
            el('th', {}, 'Metric'),
            el('th', { class: 'num' }, 'Patch A'),
            el('th', { class: 'num' }, 'Patch B'),
            el('th', { class: 'num' }, 'Delta'),
            el('th', {}, ''))),
        el('tbody', {}, rows.map((row) => el('tr', { class: row.regression ? 'regression' : '' },
          el('td', { class: 'metric-name' }, row.metric),
          el('td', { class: 'num' }, row.a),
          el('td', { class: 'num' }, row.b),
          el('td', { class: 'num' }, el('span', { class: `delta ${deltaClass(row.delta)}` }, row.delta)),
          el('td', {}, row.regression ? el('span', { class: 'badge badge-high' }, 'regression') : null))))) ),

    el('div', { class: 'grid grid-2' },
      el('section', { class: 'card' },
        el('h2', {}, 'What the numbers mean'),
        el('p', { class: 'section-lede' },
          '“Sites Needed per Change” is the column that matters tomorrow: it counts how many places must be edited in lockstep to change one business rule.'),
        el('div', { class: 'stack' },
          note(`Patch A — ${sitesCell(comparison.a)}`),
          note(`Patch B — ${sitesCell(comparison.b)}`))),
      el('section', { class: 'card' },
        el('h2', {}, 'Replay this result offline'),
        commandBlock(reproduce || 'make compare'),
        note('Runs the same analyzer in the container with no network access. The dashboard adds no logic of its own.'))),

    warningsList(warnings)
      ? el('section', { class: 'card' }, el('h2', {}, 'Warnings'), warningsList(warnings))
      : null,
  );
}

function header() {
  return sectionHead(
    'Green CI Lies',
    'Same behaviour, same green build — one patch hides a business rule in three places, the other keeps it in one helper. This is what the gate sees.',
    el('button', {
      class: 'btn btn-primary',
      type: 'button',
      onclick: () => update({ compare: null, compareSig: null, compareError: null }),
    }, 'Re-run comparison'));
}

function scoreTile(label, path, report, tone) {
  const findings = report.findings?.length ?? 0;
  const clusters = report.metrics?.duplication_count ?? 0;
  return el('div', { class: `score-tile ${tone}` },
    el('div', { class: 'score-label' }, label),
    el('div', { class: 'score-value' }, String(report.risk_score), el('small', {}, '/100')),
    el('div', { class: 'row', style: 'margin-top:4px' }, riskBadge(report.risk_level)),
    el('div', { class: 'score-facts' },
      el('span', {}, shortPath(path)),
      el('span', {}, `${findings} finding${findings === 1 ? '' : 's'}`),
      el('span', {}, `${clusters} duplicated cluster${clusters === 1 ? '' : 's'}`)));
}

function sitesCell(report) {
  const sites = (report.findings || []).reduce((max, finding) => Math.max(max, finding.rule_definitions || 0), 1);
  const points = new Set((report.findings || []).flatMap((finding) => finding.entry_points || []));
  const sitesText = `${sites} site${sites === 1 ? '' : 's'}`;
  if (points.size === 0) return `${sitesText}, shared by every caller`;
  return `${sitesText} across ${points.size} ${points.size === 1 ? 'entry point' : 'entry points'}`;
}

function deltaClass(delta) {
  if (!delta || delta === '0') return 'delta-flat';
  return String(delta).startsWith('-') ? 'delta-down' : 'delta-up';
}

function shortPath(path) {
  return path ? String(path) : '—';
}

function load(sig) {
  return query(sig, () => api.compare({
    target_a: state.targetA,
    target_b: state.targetB,
    fail_on: state.failOn,
    context: state.context,
    custom_rules: state.customRules,
  }), ({ data, error }) => {
    if (error) {
      update({ compareError: error, compareSig: null });
      return;
    }
    update({
      compare: data,
      compareSig: sig,
      compareError: null,
      status: `compared ${data.comparison.a.risk_score}/100 vs ${data.comparison.b.risk_score}/100`,
    });
  });
}
