// A signature-keyed request cache.
//
// Views are pure functions of their inputs, so they re-render often. A view
// describes its request by a key (which resource) and a signature (the inputs
// it depends on). This store guarantees:
//
//   * one in-flight request per key+signature, however many renders happen;
//   * a response is stored next to the signature that produced it, so a
//     response arriving after the inputs changed can never be shown;
//   * changing an input aborts the request it invalidated instead of racing it.
//
// Nothing here computes a number; it only decides which response is current.

import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from 'react';
import { errorInfo } from '../api/client.js';

/** @typedef {{ signature: string, status: 'loading'|'ready'|'error', data?: any, error?: any }} ResourceEntry */
/** @typedef {{ signature: string, controller: AbortController }} InflightEntry */

/** @type {Map<string, ResourceEntry>} */
const entries = new Map();
/** @type {Map<string, InflightEntry>} */
const inflight = new Map();
const listeners = new Set();

let version = 0;
let snapshot = { version };

function emit() {
  version += 1;
  snapshot = { version };
  for (const listener of listeners) listener();
}

function subscribe(listener) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

/**
 * ensureResource starts the request behind a key unless that exact
 * key+signature is already current or already in flight.
 *
 * @param {string} key
 * @param {string} requestSignature
 * @param {(signal: AbortSignal) => Promise<any>} run
 */
export function ensureResource(key, requestSignature, run) {
  const current = entries.get(key);
  if (current && current.signature === requestSignature && current.status !== 'error') return;

  const pending = inflight.get(key);
  if (pending) {
    if (pending.signature === requestSignature) return;
    // The inputs moved on: this answer is to a question nobody asks any more.
    pending.controller.abort();
  }

  const controller = new AbortController();
  inflight.set(key, { signature: requestSignature, controller });
  entries.set(key, { signature: requestSignature, status: 'loading', data: current?.data, error: null });
  emit();

  run(controller.signal)
    .then((data) => {
      if (controller.signal.aborted) return;
      entries.set(key, { signature: requestSignature, status: 'ready', data, error: null });
    })
    .catch((error) => {
      if (controller.signal.aborted || error?.name === 'AbortError') return;
      entries.set(key, { signature: requestSignature, status: 'error', error: errorInfo(error) });
    })
    .finally(() => {
      if (inflight.get(key)?.controller === controller) inflight.delete(key);
      emit();
    });
}

/** dropResource forgets a key, so the next render fetches it again. */
export function dropResource(key) {
  inflight.get(key)?.controller.abort();
  inflight.delete(key);
  if (!entries.delete(key)) return;
  emit();
}

/**
 * useResource subscribes a component to one cached request.
 *
 * @param {string} key stable resource identity, e.g. `analyze:<target>`
 * @param {string} requestSignature the inputs the request depends on
 * @param {(signal: AbortSignal) => Promise<any>} run
 * @param {{ enabled?: boolean }} [options]
 */
export function useResource(key, requestSignature, run, { enabled = true } = {}) {
  useSyncExternalStore(subscribe, () => snapshot);

  // The fetcher is usually an inline closure; keeping it in a ref means a new
  // closure per render does not re-trigger the effect.
  const runRef = useRef(run);
  runRef.current = run;

  // reload bumps this, which is what makes the effect run again after a drop:
  // the key and signature are unchanged by definition.
  const [generation, setGeneration] = useState(0);

  useEffect(() => {
    if (!enabled) return;
    ensureResource(key, requestSignature, (signal) => runRef.current(signal));
  }, [enabled, key, requestSignature, generation]);

  const reload = useCallback(() => {
    dropResource(key);
    setGeneration((value) => value + 1);
  }, [key]);

  const entry = entries.get(key);
  const isCurrent = entry?.signature === requestSignature;
  const ready = isCurrent && entry.status === 'ready';
  const error = isCurrent && entry.status === 'error' ? entry.error : null;

  return {
    // Only the payload computed under the current inputs is ever handed out:
    // showing a report produced with different rules would be a lie.
    data: ready ? entry.data : null,
    error,
    loading: enabled && !ready && !error,
    reload,
  };
}

/** signature builds the stable request key from the inputs it depends on. */
export function signature(...parts) {
  return JSON.stringify(parts);
}
