// Shared presentational pieces.
//
// Everything here formats a value the server already computed: no component in
// this file derives a score, a verdict, an ordering or a risk level.

import { Fragment, useEffect, useRef, useState } from 'react';
import { copyText, count, deltaTone, metricValue, riskTone, shortHash, shortPath } from '../lib/format.js';

/** Pill is the small monospace status chip used across the dashboard. */
export function Pill({ tone, dot = false, title, children }) {
  return (
    <span className={`pill ${tone ? `pill-${tone}` : ''}`.trim()} title={title}>
      {dot ? <span className="dot" /> : null}
      {children}
    </span>
  );
}

export function Badge({ tone = 'neutral', children }) {
  return <span className={`badge badge-${tone}`}>{children}</span>;
}

/** RiskBadge maps a server-provided level onto its colour. */
export function RiskBadge({ level }) {
  return <Badge tone={riskTone(level)}>{String(level || '—')}</Badge>;
}

export function Button({ variant, className = '', children, ...rest }) {
  return (
    <button type="button" className={`btn ${variant ? `btn-${variant}` : ''} ${className}`.trim()} {...rest}>
      {children}
    </button>
  );
}

/** CopyButton confirms in place instead of opening a dialog. */
export function CopyButton({ text, label = 'Copy' }) {
  const [state, setState] = useState('idle');
  const timer = useRef(null);

  useEffect(() => () => clearTimeout(timer.current), []);

  const onClick = async () => {
    const value = typeof text === 'function' ? text() : text;
    const copied = await copyText(value);
    setState(copied ? 'copied' : 'manual');
    clearTimeout(timer.current);
    timer.current = setTimeout(() => setState('idle'), 1600);
  };

  return (
    <Button onClick={onClick}>
      {state === 'copied' ? 'Copied' : state === 'manual' ? 'Press Ctrl+C' : label}
    </Button>
  );
}

export function DownloadButton({ filename, body, contentType, label = 'Download' }) {
  return <Button onClick={() => downloadFile(filename, body, contentType)}>{label}</Button>;
}

function downloadFile(filename, body, contentType) {
  const blob = new Blob([body], { type: contentType });
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = filename;
  document.body.append(link);
  link.click();
  link.remove();
  URL.revokeObjectURL(url);
}

export function Loading({ message }) {
  return (
    <div className="loading" role="status">
      <span className="spinner" />
      <span>{message}</span>
    </div>
  );
}

export function StateBlock({ title, description }) {
  return (
    <div className="state">
      <strong>{title}</strong>
      {description ? <span>{description}</span> : null}
    </div>
  );
}

/** ErrorBlock surfaces the server's own message plus its technical detail. */
export function ErrorBlock({ title, detail, hint }) {
  return (
    <div className="state state-error" role="alert">
      <strong>{title}</strong>
      {detail ? <pre>{detail}</pre> : null}
      {hint ? <p className="note">{hint}</p> : null}
    </div>
  );
}

export function Note({ children }) {
  return <p className="note">{children}</p>;
}

export function Hint({ children }) {
  return <div className="hint">{children}</div>;
}

export function SectionHead({ title, lede, actions }) {
  return (
    <div className="spread">
      <div>
        <h1 className="section-title">{title}</h1>
        {lede ? <p className="section-lede">{lede}</p> : null}
      </div>
      {actions ? <div className="row">{actions}</div> : null}
    </div>
  );
}

/** Kv is the definition list used for the engine's own metadata. */
export function Kv({ pairs }) {
  const present = pairs.filter(([, value]) => value !== undefined && value !== null && value !== '');
  if (present.length === 0) return null;
  return (
    <dl className="kv">
      {present.map(([key, value]) => (
        <Fragment key={key}>
          <dt>{key}</dt>
          <dd>{value}</dd>
        </Fragment>
      ))}
    </dl>
  );
}

/** snippets hold the exact lines the report carried, highlighted as sent. */
export function Snippet({ block, label }) {
  if (!block?.file) return null;
  const range = block.end_line && block.end_line !== block.start_line
    ? `${block.start_line}-${block.end_line}`
    : `${block.start_line}`;
  return (
    <div className="snippet">
      <div className="snippet-head">
        <span>{`${block.file}:${range}`}</span>
        {label ? <span>{label}</span> : null}
      </div>
      <pre className="code">
        {(block.lines || []).map((line) => (
          <div className={`code-line${line.highlighted ? ' hit' : ''}`} key={line.number}>
            <span className="ln">{line.number}</span>
            <span className="txt">{line.content || ' '}</span>
          </div>
        ))}
      </pre>
    </div>
  );
}

export function CommandBlock({ command }) {
  return (
    <div className="cmd">
      <code>{command}</code>
      <CopyButton text={command} />
    </div>
  );
}

export function WarningsList({ warnings }) {
  if (!warnings || warnings.length === 0) return null;
  return (
    <ul className="warn-list">
      {warnings.map((warning, index) => (
        <li key={index}>{warning}</li>
      ))}
    </ul>
  );
}

/** ProvenanceBar names the engine that produced a report, or the fixture. */export function ProvenanceBar({ engine, sha256, source, extras }) {
  return (
    <div className="row">
      {source ? (
        <Pill tone={source === 'engine' ? 'ok' : 'warn'} dot>
          {source === 'engine' ? 'live analyzer' : 'captured fixture'}
        </Pill>
      ) : null}
      {engine?.tool_version ? <Pill>{`engine v${engine.tool_version}`}</Pill> : null}
      {engine?.rules_version ? <Pill>{`rules v${engine.rules_version}`}</Pill> : null}
      {engine?.rules_hash ? <Pill>{`rules ${engine.rules_hash}`}</Pill> : null}
      {engine?.analyzed_files_count ? <Pill>{`${engine.analyzed_files_count} files`}</Pill> : null}
      {(engine?.languages_detected || []).map((language) => (
        <Pill key={language}>{language}</Pill>
      ))}
      {extras}
      {sha256 ? <Pill title="SHA-256 of the canonical JSON report">{`sha256 ${shortHash(sha256)}`}</Pill> : null}
    </div>
  );
}

/** ScoreTile is one side of a comparison: the score, its level and its facts. */
export function ScoreTile({ label, path, report, tone }) {
  return (
    <div className={`score-tile ${tone || ''}`.trim()}>
      <div className="score-label">{label}</div>
      <div className="score-value">
        {report?.risk_score}
        <small>/100</small>
      </div>
      <RiskBadge level={report?.risk_level} />
      <div className="score-facts">
        <span>{shortPath(path || report?.target_path)}</span>
        <span>{count((report?.findings || []).length, 'finding', 'findings')}</span>
        <span>{count(report?.metrics?.duplication_count ?? 0, 'duplicated cluster', 'duplicated clusters')}</span>
      </div>
    </div>
  );
}

/** DeltaCell renders a comparison delta with a sign-aware colour. */
export function DeltaCell({ delta }) {
  return <span className={`delta ${deltaTone(delta)}`}>{delta}</span>;
}

const METRIC_CARDS = [
  ['duplication_count', 'Duplicated clusters', 'Independent definitions of one rule found by the engine.'],
  ['max_nesting_depth', 'Max nesting depth', 'Deepest branch chain in a single function.'],
  ['magic_numbers', 'Magic numbers', 'Literals outside the rules file allow-list.'],
  ['diff_bloat_ratio', 'Diff bloat ratio', 'Share of churn that adds no logic.'],
  ['empty_test_asserts', 'Empty test asserts', 'Tests that assert nothing.'],
];

export function MetricsGrid({ metrics }) {
  return (
    <div className="grid grid-3">
      {METRIC_CARDS.map(([key, label, hint]) => (
        <div className="metric-card" title={hint} key={key}>
          <div className="metric-label">{label}</div>
          <div className="metric-value">{metricValue(metrics?.[key])}</div>
          <div className="metric-note">{key.replaceAll('_', ' ')}</div>
        </div>
      ))}
    </div>
  );
}


