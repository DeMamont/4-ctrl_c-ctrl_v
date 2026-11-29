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
