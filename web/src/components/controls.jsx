// Global controls: the knobs the CLI exposes, plus the rules source.
//
// The rules control is the one place a file is attached: rules.json is used by
// default, and picking a file swaps the session over to that document. The file
// itself never leaves the browser yet — the request carries the parsed JSON,
// exactly as the sandbox editor does, so the server contract is unchanged.

import { useRef } from 'react';
import { useRulesDocument } from '../lib/pipeline.js';
import { useRulesFile, useRuleApplication } from '../lib/rules.js';
import { FIXTURE_ATTACH_MESSAGE, SOURCE_EXTENSIONS, useAttach } from '../lib/uploads.js';
import {
  CONTEXT_CHOICES,
  FAIL_ON_CHOICES,
  VERIFY_RUN_CHOICES,
  useSession,
} from '../state/session.jsx';
import { Pill } from './ui.jsx';

export function TargetSelect({ id, value, targets, onChange }) {
  return (
    <div className="field">
      <label htmlFor={id}>patch</label>
      <select
        id={id}
        aria-label="Patch to analyze"
        value={value}
        onChange={(event) => onChange(event.target.value)}
      >
        {targets.map((target) => (
          <option value={target.path} key={target.path}>
            {`${target.label} — ${target.path}`}
          </option>
        ))}
      </select>
    </div>
  );
}

/**
 * UploadModeSelect chooses how many files an attach carries: one patch, or two
 * files analyzed as one patch (and scoreable against each other).
 *
 * It is a segmented control rather than a dropdown: the two modes are the whole
 * question the control answers, and seeing both at once is cheaper to read.
 */
export function UploadModeSelect() {
  const { state, dispatch } = useSession();
  const modes = [
    { id: 'single', label: '1 file', title: 'Analyze one file on its own' },
    { id: 'pair', label: '2 files', title: 'Analyze two files together and compare them' },
  ];

  return (
    <div className="field">
      <span className="field-label" id="upload-mode-label">files</span>
      <div className="segmented" role="radiogroup" aria-labelledby="upload-mode-label">
        {modes.map((mode) => (
          <button
            type="button"
            role="radio"
            className="seg"
            aria-checked={state.uploadMode === mode.id}
            title={mode.title}
            key={mode.id}
            onClick={() => dispatch({ type: 'upload-mode', value: mode.id })}
          >
            {mode.label}
          </button>
        ))}
      </div>
    </div>
  );
}

/**
 * AttachFile replaces the analyzed patch with real source files.
 *
 * The pill mirrors the rules picker: click it, choose files, and the target
 * switches over to the uploaded one. Because the server answers with a new
 * target path, selecting it invalidates every cached response — the whole
 * pipeline re-runs on the files the user just dropped.
 */
export function AttachFile() {
  const inputRef = useRef(null);
  const { state } = useSession();
  const { attach, error, busy, clearError, explainUnavailable, limit } = useAttach();

  const pair = limit === 2;
  const fixtureOnly = Boolean(state.engine) && state.engine.mode !== 'engine';
  const hint = fixtureOnly
    ? FIXTURE_ATTACH_MESSAGE
    : pair
      ? 'Attach two source files: they are analyzed together, then compared side by side.'
      : 'Attach a real source file as the analyzed patch. The whole pipeline re-runs on it.';

  return (
    <span className="attach">
      <input
        ref={inputRef}
        type="file"
        multiple={pair}
        accept={SOURCE_EXTENSIONS.join(',')}
        className="sr-only"
        aria-label={pair ? 'Attach two source files to analyze and compare' : 'Attach a source file to analyze'}
        onChange={(event) => {
          // A FileList is live: clearing the input below empties it, so the
          // files have to be copied out first.
          const files = Array.from(event.target.files || []);
          // Clearing the value lets the same file fire a change a second time.
          event.target.value = '';
          void attach(files);
        }}
      />
      <button
        type="button"
        className="attach-btn"
        onClick={() => {
          // The error describes the previous pick; asking again retires it.
          clearError();
          if (explainUnavailable()) return;
          inputRef.current?.click();
        }}
        title={hint}
        aria-label={hint}
      >
        <Pill tone={busy ? 'warn' : undefined} dot={busy}>
          {busy ? 'uploading…' : pair ? '+ 2 files' : '+ file'}
        </Pill>
      </button>
      {error ? <span className="rules-source-error" role="alert">{error}</span> : null}
    </span>
  );
}

export function FailOnSelect() {
  const { state, dispatch } = useSession();
  return (
    <div className="field">
      <label htmlFor="fail-on" className="sr-only">Fail-on threshold</label>
      <select
        id="fail-on"
        aria-label="Fail-on threshold"
        value={state.failOn}
        onChange={(event) => dispatch({ type: 'fail-on', value: event.target.value })}
      >
        {FAIL_ON_CHOICES.map((value) => (
          <option value={value} key={value}>{`fail-on: ${value}`}</option>
        ))}
      </select>
    </div>
  );
}

export function ContextSelect() {
  const { state, dispatch } = useSession();
  return (
    <div className="field">
      <label htmlFor="context" className="sr-only">Context lines</label>
      <select
        id="context"
        aria-label="Context lines"
        value={state.context}
        onChange={(event) => dispatch({ type: 'context', value: Number(event.target.value) })}
      >
        {CONTEXT_CHOICES.map((value) => (
          <option value={value} key={value}>{`context: ${value}`}</option>
        ))}
      </select>
    </div>
  );
}

export function RunsSelect() {
  const { state, dispatch } = useSession();
  return (
    <div className="field">
      <label htmlFor="runs" className="sr-only">Verify runs</label>
      <select
        id="runs"
        aria-label="Verify runs"
        value={state.runs}
        onChange={(event) => dispatch({ type: 'runs', value: Number(event.target.value) })}
      >
        {VERIFY_RUN_CHOICES.map((value) => (
          <option value={value} key={value}>{`verify: ${value}×`}</option>
        ))}
      </select>
    </div>
  );
}

/**
 * RulesSource replaces the static "rules: rules.json" indicator with a picker.
 * Default state is the repository file; picking a file validates it and applies
 * it to the session, after which the pill names that file.
 */
export function RulesSource() {
  const inputRef = useRef(null);
  const rules = useRulesDocument();
  const { apply, reset, customRules, customRulesLabel } = useRuleApplication();
  const { load, error, busy, clearError } = useRulesFile(apply);

  const active = Boolean(customRules);
  const label = busy
    ? 'reading rules…'
    : active
      ? `custom rules: ${customRulesLabel || 'sandbox'}`
      : 'rules: rules.json';
  const hint = active
    ? 'Custom rules are active in this session. Click to choose another file; ⟲ restores rules.json.'
    : `Using ${rules.data?.path || 'rules.json'}. Click to choose your own rules file, or edit the fields in the Rules sandbox.`;

  return (
    <div className="rules-source">
      <input
        ref={inputRef}
        type="file"
        accept="application/json,.json"
        className="sr-only"
        aria-label="Choose a rules file"
        onChange={(event) => {
          const file = event.target.files?.[0] || null;
          // Clearing the value lets the same file fire a change a second time.
          event.target.value = '';
          void load(file);
        }}
      />
      <button
        type="button"
        className="rules-pill"
        onClick={() => {
          // The error describes the previous pick; asking for another file
          // retires it.
          clearError();
          inputRef.current?.click();
        }}
        title={hint}
        aria-label={hint}
      >
        <Pill tone={active ? 'warn' : undefined} dot>{label}</Pill>
      </button>
      {active ? (
        <button
          type="button"
          className="icon-btn rules-reset"
          onClick={() => {
            // Clearing the error as well: resetting to rules.json answers the
            // question the failed pick raised.
            clearError();
            reset();
          }}
          title="Reset to the repository rules.json"
          aria-label="Reset to the repository rules.json"
        >
          ⟲
        </button>
      ) : null}
      {rules.data?.exists === false && !active ? (
        <span className="hint" title="rules.json is not in this checkout">engine defaults</span>
      ) : null}
      {error ? <span className="rules-source-error" role="alert">{error}</span> : null}
    </div>
  );
}

export function GlobalControls() {
  const { state, dispatch } = useSession();
  return (
    <div className="controls">
      <TargetSelect
        id="target"
        value={state.target}
        targets={state.targets}
        onChange={(value) => dispatch({ type: 'target', value })}
      />
      <UploadModeSelect />
      <AttachFile />
      <FailOnSelect />
      <ContextSelect />
      <RunsSelect />
      <RulesSource />
    </div>
  );
}
