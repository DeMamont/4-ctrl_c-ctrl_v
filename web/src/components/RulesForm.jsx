// The guided rules editor's inputs.
//
// One input per knob, driven entirely by the schema `GET /api/rules` serves: the
// label, the bounds, the unit and the explanation all come from the server, so a
// new threshold appears here without a frontend change and no input can describe
// a key the analyzer does not read.

import { useState } from 'react';
import { Hint, Pill } from './ui.jsx';

/**
 * rulesSections groups the schema the way a reader thinks about it: what is
 * detected, what a finding costs, and where the risk level changes.
 */
export function rulesSections(schema) {
  const sections = [
    { id: 'detect', title: 'Detection', lede: 'What counts as a finding at all.', fields: [] },
    { id: 'weights', title: 'Score weights', lede: 'What one finding adds to the 100-point score.', fields: [] },
    { id: 'levels', title: 'Risk levels & clusters', lede: 'Where a score turns MEDIUM or HIGH, and how many copies make a duplicate.', fields: [] },
  ];
  const byId = Object.fromEntries(sections.map((section) => [section.id, section]));

  for (const field of schema || []) {
    const id = field.key.startsWith('weights.') ? 'weights' : field.key.startsWith('thresholds.') ? 'levels' : 'detect';
    byId[id].fields.push(field);
  }
  return sections.filter((section) => section.fields.length > 0);
}

/**
 * NumberRuleInput is one numeric knob.
 *
 * The value is held as text by the parent: a half-typed "1" of "15" must not be
 * rounded to the bound and written back under the caret.
 */
export function NumberRuleInput({ field, value, baseline, problem, onChange }) {
  const id = `rule-${field.key.replace(/\./g, '-')}`;
  const changed = String(value ?? '').trim() !== String(baseline ?? '').trim();

  return (
    <div className={`rule-field ${changed ? 'rule-field-changed' : ''}`.trim()}>
      <div className="rule-field-head">
        <label htmlFor={id}>{field.label}</label>
        <span className="rule-field-meta">
          {field.unit ? <span className="rule-unit">{field.unit}</span> : null}
          {changed ? <Pill tone="warn">edited</Pill> : null}
        </span>
      </div>
      <div className="rule-field-row">
        <input
          id={id}
          type="number"
          inputMode="numeric"
          value={value ?? ''}
          min={field.min}
          max={field.max}
          step={1}
          aria-invalid={problem ? 'true' : undefined}
          aria-describedby={`${id}-effect`}
          onChange={(event) => onChange(field.key, event.target.value)}
        />
        <span className="rule-field-default">
          {`default ${Array.isArray(field.default) ? '—' : field.default}`}
        </span>
      </div>
      <p className="rule-effect" id={`${id}-effect`}>{field.effect}</p>
      {problem ? <p className="rule-problem" role="alert">{problem}</p> : null}
    </div>
  );
}

/**
 * LiteralRuleInput is the allow-list editor: literals are never reported as
 * MAGIC_LITERAL. Entries are compared lower-cased, so they are shown that way.
 */
export function LiteralRuleInput({ field, value, baseline, problem, onChange }) {
  const [draft, setDraft] = useState('');
  const literals = Array.isArray(value) ? value : [];
  const baselineList = Array.isArray(baseline) ? baseline : [];
  const changed = literals.length !== baselineList.length
    || literals.some((entry) => !baselineList.includes(entry));

  const add = () => {
    const next = draft.trim().toLowerCase();
    if (!next || literals.includes(next)) {
      setDraft('');
      return;
    }
    onChange(field.key, [...literals, next]);
    setDraft('');
  };

  return (
    <div className={`rule-field rule-field-wide ${changed ? 'rule-field-changed' : ''}`.trim()}>
      <div className="rule-field-head">
        <label htmlFor={`rule-${field.key}`}>{field.label}</label>
        <span className="rule-field-meta">
          {changed ? <Pill tone="warn">edited</Pill> : null}
        </span>
      </div>
      <div className="rule-literals">
        {literals.map((literal) => (
          <span className="literal" key={literal}>
            <code>{literal === '' ? '(empty string)' : literal}</code>
            <button
              type="button"
              className="literal-remove"
              aria-label={`No longer treat ${literal} as safe`}
              title={`No longer treat ${literal} as safe`}
              onClick={() => onChange(field.key, literals.filter((entry) => entry !== literal))}
            >
              ×
            </button>
          </span>
        ))}
        {literals.length === 0 ? <Hint>none — every literal in a condition is reported</Hint> : null}
      </div>
      <div className="rule-field-row">
        <input
          id={`rule-${field.key}`}
          type="text"
          placeholder="add a literal…"
          value={draft}
          aria-label={`Add a literal that never counts as magic`}
          onChange={(event) => setDraft(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === 'Enter') {
              event.preventDefault();
              add();
            }
          }}
        />
        <button type="button" className="btn" onClick={add} disabled={!draft.trim()}>Add</button>
      </div>
      <p className="rule-effect">{field.effect}</p>
      {problem ? <p className="rule-problem" role="alert">{problem}</p> : null}
    </div>
  );
}

/** RuleInput dispatches on the schema's own kind. */
export function RuleInput(props) {
  return props.field.kind === 'strings'
    ? <LiteralRuleInput {...props} />
    : <NumberRuleInput {...props} />;
}
