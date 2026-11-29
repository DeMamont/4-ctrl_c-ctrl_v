import { useCallback, useEffect, useRef, useState } from 'react';
import { useRulesDocument } from '../lib/pipeline.js';
import { useRuleApplication } from '../lib/rules.js';
import { Button, ErrorBlock, Hint, Note, Pill } from '../components/ui.jsx';

/**
 * RulesSandbox edits the rules document for this session.
 *
 * The textarea is deliberately uncontrolled: typing must not re-render the rest
 * of the dashboard, and the Apply button has to read the live text — a captured
 * value would be one keystroke behind.
 */
export function RulesSandbox() {
  const rules = useRulesDocument();
  const { apply, reset, customRules, sandbox } = useRuleApplication();
  const editorRef = useRef(null);
  const fileRef = useRef(null);
  const [message, setMessage] = useState('');
  const [fileError, setFileError] = useState('');

  const repositoryRules = rules.data;
  const rawRules = repositoryRules?.raw || '';

  // The editor starts from (and follows) the repository document; user edits
  // live only in the DOM until they are applied.
  useEffect(() => {
    if (editorRef.current && rawRules && !editorRef.current.value) {
      editorRef.current.value = rawRules;
    }
  }, [rawRules]);

  const currentText = useCallback(() => editorRef.current?.value ?? '', []);

  const onApply = () => {
    const result = apply(currentText(), 'sandbox');
    setMessage(result.ok ? 'Applied. Every later request carries these rules as custom_rules.' : '');
  };

  const onReset = () => {
    reset();
    if (editorRef.current) editorRef.current.value = rawRules;
    setMessage('');
  };

  const onRevert = () => {
    if (editorRef.current) editorRef.current.value = rawRules;
    setMessage('');
  };

  if (rules.error) {
    return (
      <section className="card">
        <h2>Rules sandbox</h2>
        <ErrorBlock title="Could not read rules.json" detail={rules.error.message} hint={rules.error.detail} />
      </section>
    );
  }

  return (
    <section className="card">
      <div className="spread" style={{ marginBottom: 12 }}>
        <h2 style={{ margin: 0 }}>Rules sandbox</h2>
        <div className="row">
          {repositoryRules?.exists
            ? <Pill tone="ok" dot>rules.json</Pill>
            : <Pill tone="warn" dot>engine defaults</Pill>}
          {customRules ? <Pill tone="warn" dot>custom rules active</Pill> : null}
          {repositoryRules?.sha256 ? (
            <Hint>{`sha256 ${repositoryRules.sha256.slice(0, 12)}…`}</Hint>
          ) : null}
        </div>
      </div>

      <p className="section-lede" style={{ marginBottom: 12 }}>
        Edit the rules and apply them to the next run. Your edits are written to a private temp file
        — the repository rules.json is never modified.
      </p>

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
          setFileError('');
          setMessage('');
          void file.text()
            .then((text) => {
              if (editorRef.current) editorRef.current.value = text;
              setMessage(`Loaded ${file.name} into the editor. Apply it to use it for this session.`);
            })
            .catch((readError) => {
              setFileError(`Could not read ${file.name}: ${readError.message}`);
            });
        }}
      />

      <textarea
        ref={editorRef}
        spellCheck="false"
        rows={16}
        aria-label="Rules JSON"
        defaultValue={rawRules || '{\n  \n}'}
      />

      <div className="row" style={{ marginTop: 12 }}>
        <Button variant="primary" onClick={onApply}>Apply to this session</Button>
        <Button onClick={onReset} disabled={!customRules}>Reset to repository rules</Button>
        <Button onClick={onRevert}>Revert editor</Button>
        <Button onClick={() => fileRef.current?.click()}>Load from file…</Button>
      </div>

      {message ? <div className="sim-summary" style={{ marginTop: 12 }}>{message}</div> : null}
      {sandbox && !message ? <div className="sim-summary alert" style={{ marginTop: 12 }}>{sandbox}</div> : null}
      {fileError ? <div className="sim-summary alert" style={{ marginTop: 12 }}>{fileError}</div> : null}

      <div className="grid grid-2" style={{ marginTop: 16 }}>
        <div>
          <Hint>how the sandbox works</Hint>
          <ul className="note" style={{ margin: 0, paddingLeft: 18 }}>
            <li>The JSON is validated by the same code the CLI uses.</li>
            <li>Applied rules travel with every later request as custom_rules.</li>
            <li>Nothing is written next to rules.json; the temp file is removed after the run.</li>
          </ul>
        </div>
        {repositoryRules?.exists === false ? (
          <div>
            <Hint>note</Hint>
            <Note>
              No rules.json in this checkout. The analyzer falls back to its built-in defaults; paste
              a JSON object here to override them for the session.
            </Note>
          </div>
        ) : null}
      </div>
    </section>
  );
}
