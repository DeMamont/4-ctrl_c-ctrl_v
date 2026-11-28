import { el, loading, errorBlock, stateBlock, riskBadge, kv, note } from '../dom.js';
import { api } from '../api.js';
import { state, update } from '../state.js';
import { query, signature } from '../query.js';
import { sectionHead, provenanceBar, metricsGrid, snippet, commandBlock, warningsList, targetPicker } from '../components.js';

/** currentTarget is the patch this tab inspects: patch B unless B is patch A. */
function currentTarget() {
  return state.focus || state.targetB || state.targetA;
}

/** render paints the deep-dive: gate decision, findings, evidence, simulator. */
export function render() {
  const sig = signature('analyze', currentTarget(), state.failOn, state.context, state.customRules);

  if (state.analyzeError) {
    return el('div', { class: 'stack' },
      header(),
      errorBlock('Analysis failed', state.analyzeError.message, state.analyzeError.detail));
  }

  if (!state.analyze || state.analyzeSig !== sig) {
    if (state.analyzeSig !== sig) void load(sig);
    return el('div', { class: 'stack' }, header(), loading(`Analyzing ${currentTarget()}…`));
  }

  const { report, gate, sha256, source, reproduce_command: reproduce, warnings } = state.analyze;
  const findings = report.findings || [];

  return el('div', { class: 'stack' },
    header(),
    el('section', { class: 'card' },
      el('div', { class: 'spread' },
        el('div', { class: 'row' },
          el('span', { class: 'badge badge-neutral' }, report.target_path),
          riskBadge(gate.effective_risk_level || report.risk_level),
          el('span', { class: `pill ${gate.gate_passed ? 'pill-ok' : 'pill-danger'}` },
            el('span', { class: 'dot' }),
            gate.gate_passed ? `passes --fail-on ${gate.fail_on}` : `fails --fail-on ${gate.fail_on}`)),
        el('span', { class: 'pill' }, `exit code ${gate.exit_code}`)),
      el('p', { class: 'section-lede', style: 'margin-top:10px' }, gate.reason),
      el('div', { class: 'hero-meta' }, provenanceBar({ engine: report.engine, sha256, source })),
      warningsList(warnings)),

    el('div', { class: 'grid grid-2' },
      el('section', { class: 'card' },
        el('h2', {}, 'Metrics'),
        metricsGrid(report.metrics)),
      el('section', { class: 'card' },
        el('h2', {}, 'Replay'),
        commandBlock(reproduce || 'make check'),
        note('Identical flags, identical report. The SHA-256 above is the one this command reprints.'))),

    findings.length === 0
      ? el('section', { class: 'card' }, stateBlock(
        'No architectural risk detected',
        `${report.target_path} has nothing duplicated, too deeply nested, or hard-coded. Nothing to explain.`))
      : el('div', { class: 'stack' }, findings.map((finding, index) => findingCard(finding, index))),

    findings.length === 0 ? null : simulatorSection(),
  );
}

function header() {
  return sectionHead(
    'Evidence',
    'Where the risk comes from, in the engine\'s own words — the offending lines, the shared AST, and the entry points that must change together.',
    targetPicker(currentTarget(), (value) => update({ focus: value, simulate: null, simulateEntry: '' })));
}

function findingCard(finding, index) {
  return el('article', { class: 'finding' },
    el('div', { class: 'finding-head' },
      el('span', { class: 'badge badge-neutral' }, `#${index + 1}`),
      el('h3', {}, finding.rule_id),
      riskBadge(finding.severity),
      el('span', { class: 'pill' }, `+${finding.weight}`),
      finding.rule_definitions > 1
        ? el('span', { class: 'pill pill-danger' }, `${finding.rule_definitions} sites`)
        : null,
      el('span', { class: 'pill' }, finding.message)),
    el('div', { class: 'finding-body' },
      el('p', { class: 'finding-why' }, finding.impact || finding.message),
      kv([
        ['rule hash', finding.rule_hash],
        ['entry points', (finding.entry_points || []).join(', ')],
        ['sites to update', finding.rule_definitions > 1 ? String(finding.rule_definitions) : ''],
      ]),
      finding.business_rule
        ? el('div', {},
          el('div', { class: 'hint', style: 'margin-bottom:6px' }, 'shared business rule (normalised AST)'),
          el('div', { class: 'ast-box' }, finding.business_rule))
        : null,
      snippet(finding.evidence, { label: 'primary definition' }),
      ...(finding.related_evidence || []).map((block, i) =>
        snippet(block, { label: `definition ${i + 2}` })),
    ));
}

function simulatorSection() {
  const sim = state.simulate;
  const sig = signature('simulate', currentTarget(), state.simulateEntry, state.customRules);

  if (!sim || sim.signature !== sig) {
    if (sim?.signature !== sig) void loadSimulation(sig);
    return el('section', { class: 'card' },
      el('h2', {}, "Tomorrow's Requirement"),
      loading('Preparing the change simulator…'));
  }

  const payload = sim.data;
  if (!payload.available) {
    return el('section', { class: 'card' },
      el('h2', {}, "Tomorrow's Requirement"),
      stateBlock('Nothing to simulate', payload.summary || 'This patch has no shared business rule.'));
  }

  return el('section', { class: 'card' },
    el('div', { class: 'spread', style: 'margin-bottom:12px' },
      el('h2', { style: 'margin:0' }, "Tomorrow's Requirement"),
      el('span', { class: 'pill' }, `${payload.rule_id} · ${payload.rule_hash}`)),
    el('p', { class: 'section-lede', style: 'margin-bottom:14px' },
      'A product owner changes this one rule tomorrow. Pick the entry point a developer would edit — then look at what happens to the others.'),
    el('div', { class: 'sim-layout' },
      el('div', {},
        el('div', { class: 'hint', style: 'margin-bottom:8px' }, 'change the rule in…'),
        el('div', { class: 'chip-list' }, (payload.sites || []).map((site) => el('button', {
          type: 'button',
          class: 'chip',
          'aria-pressed': String(site.selected),
          onclick: () => update({ simulate: null, simulateEntry: site.entry_point }),
        },
        el('span', {}, site.entry_point),
        el('span', { class: 'hint' }, `${site.file}:${site.start_line}`))))),
      el('div', { class: 'stack' },
        el('div', { class: `sim-summary ${payload.drift_count > 0 ? 'alert' : ''}` }, payload.summary),
        el('div', { class: 'sim-sites' }, (payload.sites || []).map((site) => el('div', {
          class: `sim-site sim-${String(site.verdict).toLowerCase()}`,
        },
        el('h4', {},
          el('span', {}, site.entry_point),
          el('span', { class: `badge badge-${badgeTone(site.verdict)}` }, site.verdict)),
        el('p', { class: 'hint' }, `${site.file}:${site.start_line}`),
        el('p', {}, site.headline),
        el('p', {}, site.explanation),
        site.snippet ? el('div', { class: 'ast-box', style: 'font-size:11.5px' }, site.snippet) : null))))),
  );
}

function badgeTone(verdict) {
  switch (String(verdict)) {
    case 'PASS': return 'low';
    case 'STALE': return 'high';
    default: return 'neutral';
  }
}

function load(sig) {
  return query(sig, () => api.analyze({
    target: currentTarget(),
    fail_on: state.failOn,
    context: state.context,
    custom_rules: state.customRules,
  }), ({ data, error }) => {
    if (error) {
      update({ analyzeError: error, analyzeSig: null });
      return;
    }
    update({
      analyze: data,
      analyzeSig: sig,
      analyzeError: null,
      status: `analyzed ${data.report.target_path}: ${data.report.risk_score}/100 ${data.report.risk_level}`,
    });
  });
}

function loadSimulation(sig) {
  return query(sig, () => api.simulate({
    target: currentTarget(),
    entry_point: state.simulateEntry,
    custom_rules: state.customRules,
  }), ({ data, error }) => {
    if (error) {
      update({ simulate: { signature: sig, data: { available: false, summary: error.message, sites: [] } } });
      return;
    }
    update({ simulate: { signature: sig, data } });
  });
}
