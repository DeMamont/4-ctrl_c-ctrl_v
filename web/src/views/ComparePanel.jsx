import { useCompare } from '../lib/pipeline.js';
import { count, shortPath } from '../lib/format.js';
import { useComparisonSides, useSession } from '../state/session.jsx';
import {
  Badge,
  Button,
  CommandBlock,
  DeltaCell,
  ErrorBlock,
  Loading,
  Note,
  Pill,
  ProvenanceBar,
  ScoreTile,
  WarningsList,
} from '../components/ui.jsx';

/**
 * ComparePanel scores the two files of a two-file patch against each other: the
 * verdict, both scores, and the metric table that says which one is cheaper to
 * change tomorrow.
 *
 * It is a section of the Overview rather than a tab because it answers the same
 * question the hero does — this is just the hero of a pair instead of a patch.
 */
export function ComparePanel() {
  const { state } = useSession();
  const sides = useComparisonSides();
  const compare = useCompare();

  if (!sides) {
    return (
      <ErrorBlock
        title="Nothing to compare"
        hint="A side-by-side comparison needs a two-file patch: switch the file mode to 2 files and attach a pair."
      />
    );
  }

  if (compare.error) {
    return (
      <ErrorBlock
        title="Comparison failed"
        detail={compare.error.message}
        hint={compare.error.detail}
      />
    );
  }

  if (!compare.data) {
    return <Loading message={`Comparing ${sides.labels[0]} against ${sides.labels[1]}…`} />;
  }

  const { comparison, source, reproduce_command: reproduce, warnings } = compare.data;
  const rows = comparison.metrics || [];
  const regressed = rows.some((row) => row.regression);

  return (
    <div className="stack">
      <section className={`hero ${regressed ? 'hero-warn' : 'hero-ok'}`}>
        <div className="row">
          <Badge>verdict</Badge>
          <Pill>{`schema ${comparison.schema_version}`}</Pill>
          <Pill>
            {comparison.preferred ? `preferred: ${shortPath(comparison.preferred)}` : 'equivalent'}
          </Pill>
          <Pill>{`fail-on ${state.failOn}`}</Pill>
          {warnings?.length ? (
            <Pill tone="warn">{count(warnings.length, 'warning', 'warnings')}</Pill>
          ) : null}
        </div>

        <p className="hero-verdict">{comparison.verdict}</p>

        <div className="hero-scores">
          <ScoreTile label="File A" path={sides.labels[0]} report={comparison.a} />
          <div className="score-arrow" aria-hidden="true">→</div>
          <ScoreTile
            label="File B"
            path={sides.labels[1]}
            report={comparison.b}
            tone={regressed ? 'regressed' : 'improved'}
          />
        </div>

        <div className="hero-meta">
          <ProvenanceBar engine={comparison.b?.engine} source={source?.b} />
        </div>
      </section>

      <section className="card flush">
        <table className="data">
          <thead>
            <tr>
              <th>Metric</th>
              <th className="num">File A</th>
              <th className="num">File B</th>
              <th className="num">Delta</th>
              <th aria-label=" " />
            </tr>
          </thead>
          <tbody>
            {rows.map((row) => (
              <tr className={row.regression ? 'regression' : undefined} key={row.metric}>
                <td className="metric-name">{row.metric}</td>
                <td className="num">{row.a}</td>
                <td className="num">{row.b}</td>
                <td className="num"><DeltaCell delta={row.delta} /></td>
                <td>{row.regression ? <Badge tone="high">regression</Badge> : null}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>

      <div className="grid grid-2">
        <section className="card">
          <h2>What the numbers mean</h2>
          <p className="section-lede">
            “Sites Needed per Change” is the column that matters tomorrow: it counts how many places
            must be edited in lockstep to change one business rule.
          </p>
          <div className="stack">
            <Note>{`File A — ${sitesCell(comparison.a)}`}</Note>
            <Note>{`File B — ${sitesCell(comparison.b)}`}</Note>
          </div>
        </section>
        <section className="card">
          <h2>Replay this comparison offline</h2>
          <CommandBlock command={reproduce || 'make compare'} />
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

function sitesCell(report) {
  const sites = (report?.findings || []).reduce((max, finding) => Math.max(max, finding.rule_definitions || 0), 1);
  const points = new Set((report?.findings || []).flatMap((finding) => finding.entry_points || []));
  const sitesText = count(sites, 'site', 'sites');
  if (points.size === 0) return `${sitesText}, shared by every caller`;
  return `${sitesText} across ${count(points.size, 'entry point', 'entry points')}`;
}
