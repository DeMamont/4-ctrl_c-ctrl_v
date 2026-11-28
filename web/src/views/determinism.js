import { el, loading, errorBlock, copyButton, note } from '../dom.js';
import { api } from '../api.js';
import { state, update } from '../state.js';
import { query, signature } from '../query.js';
import { sectionHead, commandBlock, warningsList, targetPicker } from '../components.js';

/** currentTarget is the patch this tab re-runs: patch B by default. */
function currentTarget() {
  return state.focus || state.targetB || state.targetA;
}

/** render proves the report is a pure function of the input. */
export function render() {
  const sig = signature('verify', currentTarget(), state.context, state.runs, state.customRules);

  if (state.verifyError) {
    return el('div', { class: 'stack' },
      header(),
      errorBlock('Verification failed', state.verifyError.message, state.verifyError.detail));
  }

  if (!state.verify || state.verifySig !== sig) {
    if (state.verifySig !== sig) void load(sig);
    return el('div', { class: 'stack' },
      header(),
      loading(`Running the full pipeline ${state.runs}× with a fresh analyzer and a fresh reader each time…`));
  }

  const payload = state.verify;
  const runs = payload.runs || [];
  const slowest = Math.max(1, ...runs.map((run) => run.duration_ms));

  return el('div', { class: 'stack' },
    header(),

    el('section', { class: `hero ${payload.identical ? 'hero-ok' : 'hero-warn'}` },
      el('div', { class: 'row' },
        el('span', { class: `pill ${payload.identical ? 'pill-ok' : 'pill-danger'}` },
          el('span', { class: 'dot' }),
          payload.identical ? 'byte-identical' : 'drift detected'),
        el('span', { class: 'pill' }, `${payload.runs_count} runs`),
        el('span', { class: 'pill' }, `exit code ${payload.exit_code}`),
        el('span', { class: 'pill' }, payload.source === 'engine' ? 'live analyzer' : 'captured fixture')),
      el('p', { class: 'hero-verdict' },
        payload.identical
          ? `All ${payload.runs_count} runs produced the same SHA-256. The report is a pure function of the code — no timestamps, no map ordering, no absolute paths.`
          : `The runs disagree: ${payload.distinct_hashes.length} distinct fingerprints. That is a determinism bug, and greenci exits 3 for exactly this.`)),

    el('div', { class: 'grid grid-2' },
      el('section', { class: 'card' },
        el('h2', {}, 'Canonical report fingerprint'),
        el('div', { class: `hash ${payload.identical ? 'hash-ok' : 'hash-bad'}` }, payload.distinct_hashes[0] || '—'),
        el('div', { class: 'row', style: 'margin-top:10px' },
          copyButton(() => state.verify.distinct_hashes.join('\n'), 'Copy SHA-256')),
        note('SHA-256 over the exact bytes `--format json --out` writes. Same bytes here, in CI, and in the review comment.')),

      el('section', { class: 'card' },
        el('h2', {}, 'Replay the proof'),
        commandBlock(payload.reproduce_command || 'make verify'),
        note('Each run is a separate analyzer process and a separate snippet reader. Nothing is cached between iterations.'))),

    el('section', { class: 'card' },
      el('h2', {}, 'Run timings'),
      el('div', { class: 'run-bars' }, runs.map((run) => el('div', { class: 'run-bar' },
        el('span', {}, `run ${run.run}`),
        el('span', { class: 'track' },
          el('span', {
            class: 'fill',
            style: `width: ${Math.max(3, Math.round((run.duration_ms / slowest) * 100))}%; background: ${payload.identical ? 'var(--ok)' : 'var(--danger)'}`,
          })),
        el('span', { class: 'ms' }, `${run.duration_ms} ms`)))),
      note('Timings differ between runs by design; the fingerprint does not. That is the whole point.')),

    el('section', { class: 'card flush' },
      el('table', { class: 'data' },
        el('thead', {}, el('tr', {},
          el('th', { class: 'num' }, 'Run'),
          el('th', {}, 'SHA-256'),
          el('th', { class: 'num' }, 'Duration'),
          el('th', {}, 'Matches run 1'))),
        el('tbody', {}, runs.map((run) => el('tr', {},
          el('td', { class: 'num' }, String(run.run)),
          el('td', { class: 'mono' }, run.sha256),
          el('td', { class: 'num' }, `${run.duration_ms} ms`),
          el('td', {}, run.sha256 === runs[0]?.sha256
            ? el('span', { class: 'badge badge-low' }, 'identical')
            : el('span', { class: 'badge badge-high' }, 'differs')))))) ),

    warningsList(payload.warnings)
      ? el('section', { class: 'card' }, el('h2', {}, 'Warnings'), warningsList(payload.warnings))
      : null,
  );
}

function header() {
  return sectionHead(
    'Determinism',
    'A gate you cannot reproduce is a gate you cannot trust. This tab re-runs the whole chain and compares the canonical bytes.',
    el('button', {
      class: 'btn btn-primary',
      type: 'button',
      onclick: () => update({ verify: null, verifySig: null, verifyError: null }),
    }, 'Run again'),
    targetPicker(currentTarget(), (value) => update({ focus: value })),
    el('select', {
      'aria-label': 'Number of verification runs',
      onchange: (event) => update({ runs: Number(event.target.value) }),
    }, [2, 3, 5, 7, 10].map((value) =>
      el('option', { value, selected: value === state.runs }, `${value} runs`))));
}

function load(sig) {
  return query(sig, () => api.verify({
    target: currentTarget(),
    context: state.context,
    runs: state.runs,
    custom_rules: state.customRules,
  }), ({ data, error }) => {
    if (error) {
      update({ verifyError: error, verifySig: null });
      return;
    }
    update({
      verify: data,
      verifySig: sig,
      verifyError: null,
      status: data.identical
        ? `verified ${data.runs_count}/${data.runs_count} identical`
        : `determinism drift in ${data.runs_count} runs`,
    });
  });
}
