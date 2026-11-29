import { useAnalyze, useSimulate } from '../lib/pipeline.js';
import { useCurrentTarget, useSession } from '../state/session.jsx';
import {
  Badge,
  CommandBlock,
  ErrorBlock,
  Hint,
  Kv,
  Loading,
  MetricsGrid,
  Note,
  Pill,
  ProvenanceBar,
  RiskBadge,
  SectionHead,
  Snippet,
  StateBlock,
  WarningsList,
} from '../components/ui.jsx';

/**
 * EvidenceView is the deep dive: the gate decision, every finding with the lines
 * that produced it, and the simulator that shows what one rule change costs.
 */
export function EvidenceView() {
  const analyze = useAnalyze();
  const target = useCurrentTarget();
  const findings = analyze.data?.report?.findings || [];

  const header = (
    <SectionHead
      title="Evidence"
      lede="Where the risk comes from, in the engine's own words — the offending lines, the shared AST, and the entry points that must change together."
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
        <Loading message={`Analyzing ${target}…`} />
      </div>
    );
  }

  const { report, gate, sha256, source, reproduce_command: reproduce, warnings } = analyze.data;

  return (
    <div className="stack">
      {header}

      <section className="card">
        <div className="spread">
          <div className="row">
            <Badge>{report.target_path}</Badge>
            <RiskBadge level={gate.effective_risk_level || report.risk_level} />
            <Pill tone={gate.gate_passed ? 'ok' : 'danger'} dot>
              {gate.gate_passed ? `passes --fail-on ${gate.fail_on}` : `fails --fail-on ${gate.fail_on}`}
            </Pill>
          </div>
          <Pill>{`exit code ${gate.exit_code}`}</Pill>
        </div>
        <p className="section-lede" style={{ marginTop: 10 }}>{gate.reason}</p>
        <div className="hero-meta">
          <ProvenanceBar engine={report.engine} sha256={sha256} source={source} />
        </div>
        <WarningsList warnings={warnings} />
      </section>

      <div className="grid grid-2">
        <section className="card">
          <h2>Metrics</h2>
          <MetricsGrid metrics={report.metrics} />
        </section>
        <section className="card">
          <h2>Replay</h2>
          <CommandBlock command={reproduce || 'make check'} />
          <Note>
            Identical flags, identical report. The SHA-256 above is the one this command reprints.
          </Note>
        </section>
      </div>

      {findings.length === 0 ? (
        <section className="card">
          <StateBlock
            title="No architectural risk detected"
            description={`${report.target_path} has nothing duplicated, too deeply nested, or hard-coded. Nothing to explain.`}
          />
        </section>
      ) : (
        <div className="stack">
          {findings.map((finding, index) => (
            <FindingCard finding={finding} index={index} key={`${finding.rule_id}-${index}`} />
          ))}
        </div>
      )}

      {findings.length === 0 ? null : <SimulatorSection />}
    </div>
  );
}

function FindingCard({ finding, index }) {
  return (
    <article className="finding">
      <div className="finding-head">
        <Badge>{`#${index + 1}`}</Badge>
        <h3>{finding.rule_id}</h3>
        <RiskBadge level={finding.severity} />
        <Pill>{`+${finding.weight}`}</Pill>
        {finding.rule_definitions > 1 ? (
          <Pill tone="danger">{`${finding.rule_definitions} sites`}</Pill>
        ) : null}
        <Pill>{finding.message}</Pill>
      </div>
      <div className="finding-body">
        <p className="finding-why">{finding.impact || finding.message}</p>
        <Kv
          pairs={[
            ['rule hash', finding.rule_hash],
            ['entry points', (finding.entry_points || []).join(', ')],
            ['sites to update', finding.rule_definitions > 1 ? String(finding.rule_definitions) : ''],
          ]}
        />
        {finding.business_rule ? (
          <div>
            <Hint>shared business rule (normalised AST)</Hint>
            <div className="ast-box">{finding.business_rule}</div>
          </div>
        ) : null}
        <Snippet block={finding.evidence} label="primary definition" />
        {(finding.related_evidence || []).map((block, relatedIndex) => (
          <Snippet
            block={block}
            label={`definition ${relatedIndex + 2}`}
            key={`${block.file}-${block.start_line}-${relatedIndex}`}
          />
        ))}
      </div>
    </article>
  );
}

/** SimulatorSection answers "what does it cost to change this rule tomorrow?". */
function SimulatorSection() {
  const { dispatch } = useSession();
  const simulate = useSimulate();
  const payload = simulate.data;

  const title = "Tomorrow's Requirement";

  if (simulate.error) {
    return (
      <section className="card">
        <h2>{title}</h2>
        <ErrorBlock
          title="Could not prepare the simulator"
          detail={simulate.error.message}
          hint={simulate.error.detail}
        />
      </section>
    );
  }

  if (!payload) {
    return (
      <section className="card">
        <h2>{title}</h2>
        <Loading message="Preparing the change simulator…" />
      </section>
    );
  }

  if (!payload.available) {
    return (
      <section className="card">
        <h2>{title}</h2>
        <StateBlock
          title="Nothing to simulate"
          description={payload.summary || 'This patch has no shared business rule.'}
        />
      </section>
    );
  }

  return (
    <section className="card">
      <div className="spread" style={{ marginBottom: 12 }}>
        <h2 style={{ margin: 0 }}>{title}</h2>
        <Pill>{`${payload.rule_id} · ${payload.rule_hash}`}</Pill>
      </div>
      <p className="section-lede" style={{ marginBottom: 14 }}>
        A product owner changes this one rule tomorrow. Pick the entry point a developer would edit —
        then look at what happens to the others.
      </p>
      <div className="sim-layout">
        <div>
          <Hint>change the rule in…</Hint>
          <div className="chip-list">
            {(payload.sites || []).map((site) => (
              <button
                type="button"
                className="chip"
                aria-pressed={site.selected}
                key={site.entry_point}
                onClick={() => dispatch({ type: 'simulate-entry', value: site.entry_point })}
              >
                <span>{site.entry_point}</span>
                <span className="hint">{`${site.file}:${site.start_line}`}</span>
              </button>
            ))}
          </div>
        </div>
        <div className="stack">
          <div className={`sim-summary ${payload.drift_count > 0 ? 'alert' : ''}`.trim()}>
            {payload.summary}
          </div>
          <div className="sim-sites">
            {(payload.sites || []).map((site) => (
              <div className={`sim-site sim-${String(site.verdict).toLowerCase()}`} key={site.entry_point}>
                <h4>
                  <span>{site.entry_point}</span>
                  <Badge tone={verdictTone(site.verdict)}>{site.verdict}</Badge>
                </h4>
                <p className="hint">{`${site.file}:${site.start_line}`}</p>
                <p>{site.headline}</p>
                <p>{site.explanation}</p>
                {site.snippet ? (
                  <div className="ast-box" style={{ fontSize: 11.5 }}>{site.snippet}</div>
                ) : null}
              </div>
            ))}
          </div>
        </div>
      </div>
    </section>
  );
}

function verdictTone(verdict) {
  switch (String(verdict)) {
    case 'PASS': return 'low';
    case 'STALE': return 'high';
    default: return 'neutral';
  }
}
