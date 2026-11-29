import { useAnalyze } from '../lib/pipeline.js';
import { count } from '../lib/format.js';
import { useRuleApplication } from '../lib/rules.js';
import { useComparisonSides, useSession } from '../state/session.jsx';
import { ComparePanel } from './ComparePanel.jsx';
import {
  Badge,
  Button,
  CommandBlock,
  ErrorBlock,
  Loading,
  MetricsGrid,
  Note,
  Pill,
  ProvenanceBar,
  RiskBadge,
  SectionHead,
  WarningsList,
} from '../components/ui.jsx';

/**
 * OverviewView is the hero.
 *
 * One file is one patch and one report. Two files are one patch too — but they
 * can also be scored against each other, so the hero offers both readings and
 * the user picks which question to ask.
 */
export function OverviewView() {
  const sides = useComparisonSides();
  return sides ? <PairOverview sides={sides} /> : <SingleOverview />;
}

/** PairOverview puts the combined report and the A-vs-B comparison behind one toggle. */
function PairOverview({ sides }) {
  const { state, dispatch } = useSession();
  const split = state.compareMode === 'split';
  const toggle = (
    <ModeToggle
      split={split}
      onChange={(value) => dispatch({ type: 'compare-mode', value: value ? 'split' : 'combined' })}
    />
  );

  return (
    <div className="stack">
      <div className="view-transition" key={split ? 'split' : 'combined'}>
        {split
          ? <SplitOverview toggle={toggle} />
          : <SingleOverview pair={sides.labels} toggle={toggle} />}
      </div>
    </div>
  );
}

/** SplitOverview is the A-vs-B hero: the same header, the comparison beneath it. */
function SplitOverview({ toggle }) {
  return (
    <div className="stack">
      <SectionHead
        title="Green CI Lies"
        lede="The same two files, scored against each other: which one keeps a business rule in one place, and which one scatters it."
        actions={toggle}
      />
      <ComparePanel />
    </div>
  );
}

/** ModeToggle switches between one report over both files and A vs B. */
function ModeToggle({ split, onChange }) {
  const modes = [
    { id: false, label: 'Combined report', title: 'One report over both files' },
    { id: true, label: 'A vs B', title: 'Score the two files against each other' },
  ];
  return (
    <div className="segmented" role="radiogroup" aria-label="How to read the pair">
      {modes.map((mode) => (
        <button
          type="button"
          role="radio"
          className="seg"
          aria-checked={split === mode.id}
          title={mode.title}
          key={String(mode.id)}
          onClick={() => onChange(mode.id)}
        >
          {mode.label}
        </button>
      ))}
    </div>
  );
}

/**
 * SingleOverview is one patch, one report — the score, the gate decision and the
 * metrics that say how expensive this code is to change.
 *
 * `pair` names the two files when the patch is an uploaded pair; `toggle` is the
 * Combined/A-vs-B switch, which only a pair has.
 */
function SingleOverview({ pair, toggle }) {
  const analyze = useAnalyze();

  const header = (
    <SectionHead
      title="Green CI Lies"
      lede={pair
        ? `${pair[0]} and ${pair[1]} analyzed together: this is what the gate sees.`
        : 'A green build says the tests pass. It does not say how many places must change to alter one business rule. This is what the gate sees.'}
      actions={(
        <div className="row">
          {toggle}
          <Button variant="primary" onClick={analyze.reload} disabled={analyze.loading}>
            Re-run analysis
          </Button>
        </div>
      )}
    />
  );

  if (analyze.error) {
    return (
      <div className="stack">
        {header}
        <ErrorBlock title="Analysis failed" detail={analyze.error.message} hint={analyze.error.detail} />
      </div>
    );
  }

  if (!analyze.data) {
    return (
      <div className="stack">
        {header}
        <Loading message={`Analyzing ${analyze.target}…`} />
      </div>
    );
  }

  const { report, gate, sha256, source, reproduce_command: reproduce, warnings } = analyze.data;
  const findings = report.findings || [];
  const rules = analyze.data.rules || null;
  const clusters = report.metrics?.duplication_count ?? 0;
  const sites = sitesCell(report);

  return (
    <div className="stack">
      {header}

      <section className={`hero ${gate.gate_passed ? 'hero-ok' : 'hero-warn'}`}>
        <div className="row">
          <Badge>{report.target_path}</Badge>
          <RiskBadge level={gate.effective_risk_level || report.risk_level} />
          <Pill tone={gate.gate_passed ? 'ok' : 'danger'} dot>
            {gate.gate_passed ? `passes --fail-on ${gate.fail_on}` : `fails --fail-on ${gate.fail_on}`}
          </Pill>
          <Pill>{`exit code ${gate.exit_code}`}</Pill>
          {warnings?.length ? (
            <Pill tone="warn">{count(warnings.length, 'warning', 'warnings')}</Pill>
          ) : null}
        </div>

        <div className="hero-single">
          <div className="score-value">
            {report.risk_score}
            <small>/100</small>
          </div>
          <div className="score-facts">
            <span>{`${count(findings.length, 'finding', 'findings')} · ${count(clusters, 'duplicated cluster', 'duplicated clusters')}`}</span>
            <span>{sites}</span>
          </div>
        </div>

        <p className="hero-verdict">{gate.reason || report.summary}</p>

        <div className="hero-meta">
          <ProvenanceBar engine={report.engine} sha256={sha256} source={source} />
        </div>

        <RulesLine rules={rules} gate={gate} />
      </section>

      <div className="grid grid-2">
        <section className="card">
          <h2>Metrics</h2>
          <MetricsGrid metrics={report.metrics} />
        </section>
        <section className="card">
          <h2>Replay this result offline</h2>
          <CommandBlock command={reproduce || 'make check'} />
          <Note>
            Runs the same analyzer in the container with no network access. The dashboard adds no
            logic of its own.
          </Note>
        </section>
      </div>

      {warnings?.length ? (
        <section className="card">
          <h2>Warnings</h2>
          <WarningsList warnings={warnings} />
        </section>
      ) : null}
    </div>
  );
}

/**
 * RulesLine names the rules behind the score, and offers the way back when the
 * score comes from a sandbox document rather than the repository file.
 *
 * Everything here is server-provided: the hash is the one the analyzer printed,
 * the label names the document that was sent as custom_rules.
 */
function RulesLine({ rules, gate }) {
  const { reset } = useRuleApplication();
  if (!rules) return null;

  const custom = Boolean(rules.custom);
  return (
    <div className="hero-rules">
      <span className="hero-rules-label">rules</span>
      {custom ? (
        <>
          <Pill tone="warn" dot>{`sandbox: ${rules.label || 'custom'}`}</Pill>
          <button type="button" className="link-btn" onClick={reset}>
            back to the repository rules
          </button>
        </>
      ) : (
        <Pill dot>{rules.path || 'rules.json'}</Pill>
      )}
      <span className="hero-rules-note">
        {`${gate.fail_on === 'none' ? '--fail-on none' : `--fail-on ${gate.fail_on}`} is judged on the score these rules produce`}
      </span>
    </div>
  );
}

/** sitesCell says how many places must be edited in lockstep to change one rule. */
function sitesCell(report) {
  const sites = (report.findings || []).reduce((max, finding) => Math.max(max, finding.rule_definitions || 0), 1);
  const points = new Set((report.findings || []).flatMap((finding) => finding.entry_points || []));
  const sitesText = count(sites, 'site', 'sites');
  if (points.size === 0) return `${sitesText} to change one rule`;
  return `${sitesText} across ${count(points.size, 'entry point', 'entry points')}`;
}
