import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useAnalyze, useRulesDocument } from '../lib/pipeline.js';
import {
  changedFields,
  documentFromFields,
  parseRulesDocument,
  rulesDraftProblems,
  seedValues,
  useRuleApplication,
} from '../lib/rules.js';
import { count } from '../lib/format.js';
import { RuleInput, rulesSections } from '../components/RulesForm.jsx';
import { Button, ErrorBlock, Hint, Note, Pill, RiskBadge } from '../components/ui.jsx';

const JSON_HINT = `{
  "thresholds": { "high": 40 }
}`;

/**
 * RulesSandbox edits the document every request of this session carries.
 *
 * Two ways to edit the same thing: a guided form built from the schema the
 * server publishes, and the raw JSON as an escape hatch. Both write through the
 * same `apply`, so a rule change re-runs the whole pipeline — the score, the
 * gate decision and the rules hash in the hero all move with it.
 */
export function RulesSandbox() {
  const rules = useRulesDocument();
  const { apply, reset, customRules, customRulesLabel } = useRuleApplication();
  const analyze = useAnalyze();

  const document = rules.data;
  const schema = document?.schema || [];
  // The file the "edited" markers compare against, named so a marker can never
  // be read as "this is unapplied" when it only differs from the repository.
  const repoName = document?.path || 'rules.json';

  // The repository document is what a run uses until something is applied, so it
  // is the baseline the "edited" markers compare against. When rules are
  // applied, the editor continues from them instead.
  const baseline = useMemo(
    () => seedValues(schema, document?.effective),
    [schema, document?.effective],
  );
  const applied = useMemo(
    () => (customRules ? seedValues(schema, customRules) : baseline),
    [schema, customRules, baseline],
  );

  const [mode, setMode] = useState('guided');
  const [values, setValues] = useState(applied);
  const [jsonText, setJsonText] = useState(() => (document?.raw || '').trim());
  const [message, setMessage] = useState('');
  const [problem, setProblem] = useState('');
  const fileRef = useRef(null);

  // The editor follows the applied document: applying, resetting, or the server
  // answering with a new one must not leave stale inputs behind.
  useEffect(() => {
    setValues(applied);
  }, [applied]);
  useEffect(() => {
    if (document?.raw) setJsonText(document.raw.trim());
  }, [document?.raw]);

  const onChange = useCallback((key, value) => {
    setValues((current) => ({ ...current, [key]: value }));
    setMessage('');
  }, []);

  const problems = useMemo(() => rulesDraftProblems(schema, values), [schema, values]);
  const problemFor = useCallback(
    (key) => problems.find((entry) => entry.key === key)?.message || '',
    [problems],
  );
  const draft = useMemo(() => documentFromFields(schema, values), [schema, values]);
  // Two different questions, so two different comparisons: `edited` is how far
  // the form sits from the repository file (which the "edited" markers show),
  // `pending` is how far it sits from what a run currently uses.
  const edited = useMemo(() => changedFields(schema, values, baseline), [schema, values, baseline]);
  const pending = useMemo(() => changedFields(schema, values, applied), [schema, values, applied]);

  const onApply = () => {
    const text = mode === 'json' ? jsonText : JSON.stringify(draft, null, 2);
    const result = apply(text, 'sandbox');
    setProblem(result.ok ? '' : result.message || '');
    setMessage(result.ok
      ? (mode === 'json'
        ? 'Applied. Every request now carries this document.'
        : `Applied ${edited.length ? count(edited.length, 'edit', 'edits') : 'the analyzer defaults'}. Every request now carries them.`)
      : '');
  };

  const onReset = () => {
    reset();
    setValues(baseline);
    setJsonText((document?.raw || '').trim());
    setMode('guided');
    setMessage('Back to the repository rules.');
    setProblem('');
  };

  const onRevert = () => {
    setValues(applied);
    if (mode === 'json') setJsonText(JSON.stringify(documentFromFields(schema, applied), null, 2));
    setMessage('');
    setProblem('');
  };

  const switchMode = (next) => {
    if (next === mode) return;
    if (next === 'json') {
      // Show what the form would send, not the stale file, so the two views
      // never describe different documents.
      setJsonText(JSON.stringify(draft, null, 2));
      setProblem('');
    } else {
      const parsed = parseRulesDocument(jsonText);
      if (!parsed.ok) {
        setProblem(`${parsed.message} Fix the JSON before switching to the form.`);
        return;
      }
      setValues(seedValues(schema, parsed.rules));
      setProblem('');
    }
    setMessage('');
    setMode(next);
  };

  if (rules.error) {
    return (
      <section className="card">
        <h2>Rules sandbox</h2>
        <ErrorBlock title="Could not read rules.json" detail={rules.error.message} hint={rules.error.detail} />
      </section>
    );
  }

  if (!schema.length) {
    return (
      <section className="card">
        <h2>Rules sandbox</h2>
        <Hint>reading the rules schema…</Hint>
      </section>
    );
  }

  return (
    <section className="card">
      <div className="spread rules-head">
        <div>
          <h2 style={{ margin: 0 }}>Rules sandbox</h2>
          <p className="section-lede" style={{ margin: '4px 0 0' }}>
            These inputs are the schema the analyzer reads. Applying a change writes a private temp
            file, re-runs the pipeline under it, and the hero, the gate and the rules hash follow.
          </p>
        </div>
        <div className="row">
          {document?.exists
            ? <Pill tone="ok" dot>{document.path || 'rules.json'}</Pill>
            : <Pill tone="warn" dot>engine defaults</Pill>}
          {document?.sha256 ? <Hint>{`sha256 ${document.sha256.slice(0, 12)}…`}</Hint> : null}
        </div>
      </div>

      <RulesStatus applied={Boolean(customRules)} label={customRulesLabel} analyze={analyze} pending={pending.length} />

      {document?.warnings?.length ? <Note>{document.warnings.join(' ')}</Note> : null}

      <div className="row rules-toolbar">
        <div className="segmented" role="radiogroup" aria-label="How to edit the rules">
          {[
            { id: 'guided', label: 'Form', title: 'Edit one knob at a time' },
            { id: 'json', label: 'JSON', title: 'Edit the document directly' },
          ].map((option) => (
            <button
              type="button"
              role="radio"
              className="seg"
              aria-checked={mode === option.id}
              title={option.title}
              key={option.id}
              onClick={() => switchMode(option.id)}
            >
              {option.label}
            </button>
          ))}
        </div>
        <Hint>
          {mode === 'guided'
            ? `${count(schema.length, 'knob', 'knobs')} · ${edited.length
              ? `${count(edited.length, 'edit', 'edits')} against ${repoName}`
              : `matches ${repoName}`}`
            : 'only keys the analyzer reads'}
        </Hint>
      </div>

      {mode === 'guided' ? (
        <div className="rules-sections">
          {rulesSections(schema).map((section) => {
            const render = (field) => (
              <RuleInput
                key={field.key}
                field={field}
                value={values[field.key]}
                baseline={baseline[field.key]}
                problem={problemFor(field.key)}
                onChange={onChange}
              />
            );
            const primary = section.fields.filter((field) => !field.advanced);
            const advanced = section.fields.filter((field) => field.advanced);

            return (
              <fieldset className="rules-section" key={section.id}>
                <legend>
                  {section.title}
                  <span className="rules-section-lede">{section.lede}</span>
                </legend>
                <div className="rules-grid">{primary.map(render)}</div>
                {advanced.length ? (
                  <details className="rules-advanced">
                    <summary>{`advanced · ${count(advanced.length, 'knob', 'knobs')}`}</summary>
                    <div className="rules-grid">{advanced.map(render)}</div>
                  </details>
                ) : null}
              </fieldset>
            );
          })}
        </div>
      ) : (
        <>
          <textarea
            spellCheck="false"
            rows={16}
            aria-label="Rules JSON"
            placeholder={JSON_HINT}
            value={jsonText}
            onChange={(event) => {
              setJsonText(event.target.value);
              setMessage('');
            }}
          />
          <Hint>Anything the analyzer does not read is ignored by it, exactly as the CLI ignores it.</Hint>
        </>
      )}

      <div className="row rules-actions">
        <Button variant="primary" onClick={onApply} disabled={mode === 'guided' && problems.length > 0}>
          Apply to this session
        </Button>
        <Button onClick={onReset} disabled={!customRules}>Reset to repository rules</Button>
        <Button onClick={onRevert}>Revert editor</Button>
        <Button onClick={() => fileRef.current?.click()}>Load from file…</Button>
        {mode === 'guided' && problems.length > 0 ? (
          <span className="rules-problem-count">{count(problems.length, 'input needs attention', 'inputs need attention')}</span>
        ) : null}
      </div>

      <input
        ref={fileRef}
        type="file"
        accept="application/json,.json"
        className="sr-only"
        aria-label="Load a rules file into the sandbox"
        onChange={(event) => {
          const file = event.target.files?.[0] || null;
          // Clearing the value lets the same file fire a change a second time.
          event.target.value = '';
          if (!file) return;
          setProblem('');
          setMessage('');
          void file.text()
            .then((text) => {
              const parsed = parseRulesDocument(text);
              if (!parsed.ok) {
                setProblem(`${file.name}: ${parsed.message}`);
                return;
              }
              setJsonText(text);
              setValues(seedValues(schema, parsed.rules));
              setMessage(`Loaded ${file.name}. Apply it to use it for this session.`);
            })
            .catch((readError) => {
              setProblem(`Could not read ${file.name}: ${readError.message}`);
            });
        }}
      />

      {problem ? <div className="sim-summary alert" style={{ marginTop: 12 }} role="alert">{problem}</div> : null}
      {message ? <div className="sim-summary" style={{ marginTop: 12 }}>{message}</div> : null}

      <div className="grid grid-2" style={{ marginTop: 16 }}>
        <div>
          <Hint>what Apply does</Hint>
          <ul className="note" style={{ margin: 0, paddingLeft: 18 }}>
            <li>The document goes to the analyzer as <code>--rules</code>, in a temp file deleted after the run.</li>
            <li><code>rules.json</code> in the repository is never modified.</li>
            <li>Only inputs that differ from the analyzer defaults are written, so the rules hash stays honest.</li>
          </ul>
        </div>
        <div>
          <Hint>what changes with them</Hint>
          <ul className="note" style={{ margin: 0, paddingLeft: 18 }}>
            <li>Risk score and level, duplicate clusters, complexity and literal counts.</li>
            <li>The gate: <code>--fail-on</code> is compared against the score these rules produce.</li>
            <li>Exports: the review comment, SARIF and the JSON hash all carry the same rules.</li>
          </ul>
        </div>
      </div>

      {document?.exists === false ? (
        <Note>
          No rules.json in this checkout. The analyzer runs on its built-in defaults; whichever
          document you apply here is written to the temp file and used for this session only.
        </Note>
      ) : null}
    </section>
  );
}

/**
 * RulesStatus is the proof that a rule change reached the analyzer: the rules
 * hash of the report on screen, the score it produced, and the gate verdict for
 * the current --fail-on threshold. All three come from the server.
 */
function RulesStatus({ applied, label, analyze, pending }) {
  const payload = analyze.data;
  const engine = payload?.report?.engine;
  const gate = payload?.gate;

  return (
    <div className="rules-status">
      <span className="rules-status-item">
        <span className="rules-status-key">rules</span>
        {applied
          ? <Pill tone="warn" dot>{`custom: ${label || 'sandbox'}`}</Pill>
          : <Pill dot>repository</Pill>}
      </span>
      {engine?.rules_hash ? (
        <span className="rules-status-item">
          <span className="rules-status-key">hash</span>
          <Pill title="SHA-256 prefix of the merged rules the analyzer ran with">{engine.rules_hash}</Pill>
        </span>
      ) : null}
      {payload?.report ? (
        <span className="rules-status-item">
          <span className="rules-status-key">score</span>
          <span className="rules-status-score">{`${payload.report.risk_score}/100`}</span>
          {/* The report's own level. The gate row below is what can disagree:
              a single high-severity finding outranks a MEDIUM score. */}
          <RiskBadge level={payload.report.risk_level} />
        </span>
      ) : null}
      {gate ? (
        <span className="rules-status-item">
          <span className="rules-status-key">gate</span>
          <Pill tone={gate.gate_passed ? 'ok' : 'danger'} dot>
            {gate.gate_passed ? `passes --fail-on ${gate.fail_on}` : `fails --fail-on ${gate.fail_on}`}
          </Pill>
          {!gate.gate_passed && gate.escalating_severity ? (
            <span
              className="rules-status-note"
              title={`The report is ${payload.report.risk_level}, but one finding is ${gate.escalating_severity}.`}
            >
              {`escalated to ${gate.escalating_severity} by a finding`}
            </span>
          ) : null}
        </span>
      ) : null}
      {pending ? (
        <span className="rules-status-item rules-status-note">
          {`${count(pending, 'edit', 'edits')} not applied yet`}
        </span>
      ) : null}
    </div>
  );
}
