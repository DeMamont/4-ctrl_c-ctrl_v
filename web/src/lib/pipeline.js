// One hook per pipeline endpoint.
//
// Each hook derives its cache key and signature from the session, so views never
// spell out request bodies and a rules change invalidates every response at
// once. Hooks return { data, error, loading, reload }.

import { api } from '../api/client.js';
import { signature, useResource } from './resources.js';
import { useComparisonSides, useCurrentTarget, useSession } from '../state/session.jsx';

/** rulesFingerprint makes the sandbox rules part of every signature. */
function rulesFingerprint(customRules) {
  return customRules ? signature(customRules) : 'repo';
}

export function useRulesDocument() {
  return useResource('rules', 'repo', (signal) => api.rules(signal));
}

/**
 * useCompare scores the two files of a two-file patch against each other.
 *
 * It is enabled only when the selected target really carries two files: for a
 * single patch there is nothing to compare, and a request with one side missing
 * would only produce a 400.
 */
export function useCompare() {
  const { state } = useSession();
  const sides = useComparisonSides();
  return useResource(
    'compare',
    signature('compare', sides?.a, sides?.b, state.failOn, state.context, rulesFingerprint(state.customRules)),
    (signal) => api.compare({
      target_a: sides?.a,
      target_b: sides?.b,
      fail_on: state.failOn,
      context: state.context,
      custom_rules: state.customRules,
    }, signal),
    { enabled: Boolean(sides) },
  );
}

export function useAnalyze() {
  const { state } = useSession();
  const target = useCurrentTarget();
  return {
    target,
    ...useResource(
      'analyze',
      signature('analyze', target, state.failOn, state.context, rulesFingerprint(state.customRules)),
      (signal) => api.analyze({
        target,
        fail_on: state.failOn,
        context: state.context,
        custom_rules: state.customRules,
        // Only a name for the document, so the response can say which rules it
        // ran under. The document itself is what changes the analysis.
        rules_label: state.customRulesLabel,
      }, signal),
      { enabled: Boolean(target) },
    ),
  };
}

export function useVerify() {
  const { state } = useSession();
  const target = useCurrentTarget();
  return {
    target,
    ...useResource(
      'verify',
      signature('verify', target, state.context, state.runs, rulesFingerprint(state.customRules)),
      (signal) => api.verify({
        target,
        context: state.context,
        runs: state.runs,
        custom_rules: state.customRules,
      }, signal),
      { enabled: Boolean(target) },
    ),
  };
}

export function useSimulate() {
  const { state } = useSession();
  const target = useCurrentTarget();
  return {
    target,
    ...useResource(
      'simulate',
      signature('simulate', target, state.simulateEntry, rulesFingerprint(state.customRules)),
      (signal) => api.simulate({
        target,
        entry_point: state.simulateEntry,
        custom_rules: state.customRules,
      }, signal),
      { enabled: Boolean(target) },
    ),
  };
}

export function usePreview() {
  const { state } = useSession();
  const target = useCurrentTarget();
  return useResource(
    'preview',
    signature('preview', target, state.failOn, state.context, state.runs, rulesFingerprint(state.customRules)),
    (signal) => api.markdownPreview({
      target,
      fail_on: state.failOn,
      context: state.context,
      runs: state.runs,
      custom_rules: state.customRules,
    }, signal),
    { enabled: Boolean(target) },
  );
}

/** useArtefact fetches one of the two machine-readable deliverables. */
export function useArtefact(kind) {
  const { state } = useSession();
  const target = useCurrentTarget();
  const fetchArtefact = kind === 'sarif' ? api.sarif : api.json;
  return useResource(
    kind,
    signature(kind, target, state.failOn, state.context, rulesFingerprint(state.customRules)),
    (signal) => fetchArtefact({
      target,
      fail_on: state.failOn,
      context: state.context,
      custom_rules: state.customRules,
    }, signal),
    { enabled: Boolean(target) },
  );
}
