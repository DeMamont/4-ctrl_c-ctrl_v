import { useVerify } from '../lib/pipeline.js';
import { count } from '../lib/format.js';
import { VERIFY_RUN_CHOICES, useSession } from '../state/session.jsx';
import {
  Badge,
  Button,
  CommandBlock,
  CopyButton,
  ErrorBlock,
  Loading,
  Note,
  Pill,
  SectionHead,
  WarningsList,
} from '../components/ui.jsx';

/**
 * DeterminismView proves the report is a pure function of the code: the same
 * bytes come out of every run, so the gate can be trusted.
 */
export function DeterminismView() {
  const { state, dispatch } = useSession();
  const verify = useVerify();
  const payload = verify.data;

  const header = (
    <SectionHead
      title="Determinism"
      lede="A gate you cannot reproduce is a gate you cannot trust. This tab re-runs the whole chain and compares the canonical bytes."
      actions={(
        <>
          <Button variant="primary" onClick={verify.reload} disabled={verify.loading}>
            Run again
          </Button>
          <div className="field">
            <label htmlFor="verify-runs" className="sr-only">Number of verification runs</label>
            <select
              id="verify-runs"
              aria-label="Number of verification runs"
              value={state.runs}
              onChange={(event) => dispatch({ type: 'runs', value: Number(event.target.value) })}
            >
              {VERIFY_RUN_CHOICES.map((value) => (
                <option value={value} key={value}>{`${value} runs`}</option>
              ))}
            </select>
          </div>
        </>
      )}
    />
  );

  if (verify.error) {
    return (
      <div className="stack">
        {header}
        <ErrorBlock title="Verification failed" detail={verify.error.message} hint={verify.error.detail} />
      </div>
    );
  }

  if (!payload) {
    return (
      <div className="stack">
        {header}
        <Loading
          message={`Running the full pipeline ${state.runs}× with a fresh analyzer and a fresh reader each time…`}
        />
      </div>
    );
  }

  const runs = payload.runs || [];
  const slowest = Math.max(1, ...runs.map((run) => run.duration_ms));
  const hashes = payload.distinct_hashes || [];

  return (
    <div className="stack">
      {header}

      <section className={`hero ${payload.identical ? 'hero-ok' : 'hero-warn'}`}>
        <div className="row">
          <Pill tone={payload.identical ? 'ok' : 'danger'} dot>
            {payload.identical ? 'byte-identical' : 'drift detected'}
          </Pill>
          <Pill>{`${payload.runs_count} runs`}</Pill>
          <Pill>{`exit code ${payload.exit_code}`}</Pill>
          <Pill>{payload.source === 'engine' ? 'live analyzer' : 'captured fixture'}</Pill>
        </div>
        <p className="hero-verdict">
          {payload.identical
            ? `All ${payload.runs_count} runs produced the same SHA-256. The report is a pure function of the code — no timestamps, no map ordering, no absolute paths.`
            : `The runs disagree: ${count(hashes.length, 'distinct fingerprint', 'distinct fingerprints')}. That is a determinism bug, and greenci exits 3 for exactly this.`}
        </p>
      </section>

      <div className="grid grid-2">
        <section className="card">
          <h2>Canonical report fingerprint</h2>
          <div className={`hash ${payload.identical ? 'hash-ok' : 'hash-bad'}`}>
            {hashes[0] || '—'}
          </div>
          <div className="row" style={{ marginTop: 10 }}>
            <CopyButton text={() => hashes.join('\n')} label="Copy SHA-256" />
          </div>
          <Note>
            SHA-256 over the exact bytes `--format json --out` writes. Same bytes here, in CI, and in
            the review comment.
          </Note>
        </section>

        <section className="card">
          <h2>Replay the proof</h2>
          <CommandBlock command={payload.reproduce_command || 'make verify'} />
          <Note>
            Each run is a separate analyzer process and a separate snippet reader. Nothing is cached
            between iterations.
          </Note>
        </section>
      </div>

      <section className="card">
        <h2>Run timings</h2>
        <div className="run-bars">
          {runs.map((run) => (
            <div className="run-bar" key={run.run}>
              <span>{`run ${run.run}`}</span>
              <span className="track">
                <span
                  className="fill"
                  style={{
                    width: `${Math.max(3, Math.round((run.duration_ms / slowest) * 100))}%`,
                    background: payload.identical ? 'var(--ok)' : 'var(--danger)',
                  }}
                />
              </span>
              <span className="ms">{`${run.duration_ms} ms`}</span>
            </div>
          ))}
        </div>
        <Note>Timings differ between runs by design; the fingerprint does not. That is the whole point.</Note>
      </section>

      <section className="card flush">
        <table className="data">
          <thead>
            <tr>
              <th className="num">Run</th>
              <th>SHA-256</th>
              <th className="num">Duration</th>
              <th>Matches run 1</th>
            </tr>
          </thead>
          <tbody>
            {runs.map((run) => (
              <tr key={run.run}>
                <td className="num">{run.run}</td>
                <td className="mono">{run.sha256}</td>
                <td className="num">{`${run.duration_ms} ms`}</td>
                <td>
                  {run.sha256 === runs[0]?.sha256
                    ? <Badge tone="low">identical</Badge>
                    : <Badge tone="high">differs</Badge>}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>

      {payload.warnings?.length ? (
        <section className="card">
          <h2>Warnings</h2>
          <WarningsList warnings={payload.warnings} />
        </section>
      ) : null}
    </div>
  );
}
