// The rules sandbox: one place that decides what a rules document must look
// like before it may be sent as custom_rules.

import { useCallback, useState } from 'react';
import { useSession } from '../state/session.jsx';

// Captured fixtures were produced with the repository rules. Replaying them
// under a different document would show a score those rules never produced, so
// the server refuses; say why instead of letting a 422 look like a bug. Both
// entry points (the top-bar file picker and the sandbox) send custom_rules, so
// the wording is shared.
export const FIXTURE_RULES_MESSAGE =
  'Custom rules need a live analyzer. This server is showing captured fixtures, '
  + 'which were scanned with rules.json — re-run without them to compare a different rules document.';

/**
 * parseRulesDocument validates the text exactly as strictly as the server does:
 * trimmed to something non-empty, valid JSON, and a plain object.
 *
 * @returns {{ok: true, rules: object} | {ok: false, message: string}}
 */
export function parseRulesDocument(text) {
  const trimmed = String(text ?? '').trim();
  if (!trimmed) return { ok: false, message: 'Nothing to apply: the document is empty.' };

  let parsed;
  try {
    parsed = JSON.parse(trimmed);
  } catch (error) {
    return { ok: false, message: `Not valid JSON: ${error.message}` };
  }
  if (parsed === null || typeof parsed !== 'object' || Array.isArray(parsed)) {
    return { ok: false, message: 'The rules document must be a JSON object.' };
  }
  return { ok: true, rules: parsed };
}

/** useRuleApplication is the only writer of the session's custom_rules. */
export function useRuleApplication() {
  const { state, dispatch } = useSession();

  /**
   * apply validates a document and, when accepted, makes it the session rules.
   * A rejection is reported in the status bar and in the sandbox, exactly where
   * the old implementation put it.
   * @returns {{ok: boolean, message?: string}}
   */
  const apply = useCallback((text, label) => {
    const parsed = parseRulesDocument(text);
    if (!parsed.ok) {
      dispatch({ type: 'sandbox', message: parsed.message, status: 'sandbox: invalid rules' });
      return parsed;
    }

    if (state.engine && state.engine.mode !== 'engine') {
      dispatch({
        type: 'sandbox',
        message: FIXTURE_RULES_MESSAGE,
        status: 'sandbox: needs a live analyzer',
      });
      return { ok: false, message: FIXTURE_RULES_MESSAGE };
    }

    dispatch({
      type: 'rules',
      rules: parsed.rules,
      label,
      status: 'sandbox rules applied to this session',
    });
    return { ok: true };
  }, [dispatch, state.engine]);

  const reset = useCallback(() => {
    dispatch({ type: 'rules', rules: null, status: 'rules reset to the repository file' });
  }, [dispatch]);

  return {
    apply,
    reset,
    customRules: state.customRules,
    customRulesLabel: state.customRulesLabel,
    sandbox: state.sandbox,
  };
}

/** useRulesFile reads a picked file and reports the outcome to the caller. */
export function useRulesFile(apply) {
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  const load = useCallback(async (file) => {
    if (!file) return;
    setBusy(true);
    setError('');
    try {
      const text = await file.text();
      const result = apply(text, file.name);
      if (!result.ok) setError(result.message);
    } catch (readError) {
      setError(`Could not read ${file.name}: ${readError.message}`);
    } finally {
      setBusy(false);
    }
  }, [apply]);

  return { load, error, busy, clearError: () => setError('') };
}

/* ---------- the guided editor's data layer ---------- */

// GET /api/rules answers with a `schema`: one entry per knob the analyzer reads
// (`key`, `label`, `kind`, `default`, `min`, `max`, `unit`, `effect`, `advanced`,
// `order`). `order` lists every spelling load_rules_config accepts, weakest
// first, so the last one present in a document is the one a run uses.
//
// The guided editor keeps a flat map of `key -> value` and rebuilds the document
// from it, which is what lets one input drive exactly one field.

/** readPath returns the value at a dot path, or undefined. */
export function readPath(doc, path) {
  let current = doc;
  for (const part of String(path).split('.')) {
    if (!current || typeof current !== 'object') return undefined;
    current = current[part];
  }
  return current;
}

/** writePath sets a dot path on a plain object, creating the intermediate ones. */
export function writePath(doc, path, value) {
  const parts = String(path).split('.');
  let current = doc;
  parts.slice(0, -1).forEach((part) => {
    if (!current[part] || typeof current[part] !== 'object' || Array.isArray(current[part])) {
      current[part] = {};
    }
    current = current[part];
  });
  current[parts[parts.length - 1]] = value;
  return doc;
}

// The one spelling that is a shortcut rather than a value: the analyzer turns
// min_lines into a token floor of max(3, 2 x lines). Mirrors ruleAliasPath in
// greenci/internal/webapi/rulesschema.go.
const MIN_LINES_SUFFIX = '.duplication.min_lines';

function toNumber(raw, fallback) {
  if (typeof raw === 'number' && Number.isFinite(raw)) return raw;
  if (typeof raw === 'string' && raw.trim() !== '') {
    const parsed = Number(raw);
    if (Number.isFinite(parsed)) return parsed;
  }
  return fallback;
}

/**
 * resolveFieldValue reads one field out of a document the way the analyzer
 * would: every accepted spelling in `order`, the last one winning.
 */
function resolveFieldValue(field, doc) {
  let value;
  for (const path of field.order || [field.key]) {
    const raw = readPath(doc, path);
    if (raw === undefined) continue;
    value = String(path).endsWith(MIN_LINES_SUFFIX) ? Math.max(3, toNumber(raw, 0) * 2) : raw;
  }
  if (value === undefined) return field.default;

  if (field.kind === 'strings') {
    if (!Array.isArray(value)) return [...field.default];
    return value.map((entry) => String(entry).toLowerCase().trim());
  }
  const number = toNumber(value, field.default);
  if (typeof field.min === 'number' && number < field.min) return field.min;
  if (typeof field.max === 'number' && number > field.max) return field.max;
  return number;
}

/** seedValues turns a rules document into the guided editor's flat map. */
export function seedValues(schema, doc) {
  const values = {};
  for (const field of schema || []) {
    const resolved = doc ? resolveFieldValue(field, doc) : field.default;
    // Numbers are held as text so a half-typed "1" never collapses to a default.
    values[field.key] = field.kind === 'strings'
      ? [...resolved]
      : String(resolved);
  }
  return values;
}

function sameList(a, b) {
  const left = [...(a || [])].map((entry) => String(entry).toLowerCase().trim()).sort();
  const right = [...(b || [])].map((entry) => String(entry).toLowerCase().trim()).sort();
  return left.length === right.length && left.every((entry, index) => entry === right[index]);
}

function sameValue(field, a, b) {
  return field.kind === 'strings' ? sameList(a, b) : toNumber(a, NaN) === toNumber(b, NaN);
}

/**
 * rulesDraftProblems reports what stops a draft from becoming a document:
 * a blank input, a non-number, or a value the analyzer would clamp away.
 */
export function rulesDraftProblems(schema, values) {
  const problems = [];
  for (const field of schema || []) {
    const raw = values[field.key];
    if (field.kind === 'strings') {
      if (!Array.isArray(raw) || raw.length === 0) {
        problems.push({ key: field.key, message: `${field.label}: at least one literal (or leave it unset).` });
      }
      continue;
    }
    const text = String(raw ?? '').trim();
    if (text === '') {
      problems.push({ key: field.key, message: `${field.label}: needs a number.` });
      continue;
    }
    const number = Number(text);
    if (!Number.isFinite(number) || !Number.isInteger(number)) {
      problems.push({ key: field.key, message: `${field.label}: must be a whole number.` });
      continue;
    }
    if (typeof field.min === 'number' && number < field.min) {
      problems.push({ key: field.key, message: `${field.label}: the analyzer clamps this to ${field.min}.` });
    }
    if (typeof field.max === 'number' && number > field.max) {
      problems.push({ key: field.key, message: `${field.label}: the highest sensible value is ${field.max}.` });
    }
  }
  return problems;
}

/**
 * documentFromFields rebuilds a rules document from the guided inputs.
 *
 * Only fields that differ from the analyzer's own default are written: a
 * document full of restated defaults would change rules_hash without changing a
 * single score, and the hash is what the dashboard shows as proof that an edit
 * took effect.
 */
export function documentFromFields(schema, values, version = '1.0.0') {
  const doc = { version };
  for (const field of schema || []) {
    const value = values[field.key];
    if (field.kind === 'strings') {
      if (sameValue(field, value, field.default)) continue;
      writePath(doc, field.key, [...value]);
      continue;
    }
    const number = toNumber(value, NaN);
    if (Number.isNaN(number) || sameValue(field, number, field.default)) continue;
    writePath(doc, field.key, number);
  }
  return doc;
}

/** changedFields names the inputs that differ from what a run currently uses. */
export function changedFields(schema, values, baselineValues) {
  return (schema || []).filter((field) => !sameValue(field, values[field.key], baselineValues?.[field.key]));
}
