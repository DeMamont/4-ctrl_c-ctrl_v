// A request de-duplicator keyed by a signature.
//
// Views are pure functions of state, so they are re-rendered often. A view asks
// for its data with a signature describing the inputs; while that exact request
// is in flight further renders are no-ops, and a response that arrives after the
// inputs changed is stored under its own signature and simply ignored.

const inflight = new Map();

/**
 * query runs `run()` once per signature and hands the outcome to `apply`.
 * apply receives { signature, data } or { signature, error }.
 */
export async function query(signature, run, apply) {
  if (inflight.has(signature)) return;
  inflight.set(signature, true);
  try {
    apply({ signature, data: await run() });
  } catch (error) {
    if (error.name === 'AbortError') return;
    apply({ signature, error: { message: error.message, detail: error.detail } });
  } finally {
    inflight.delete(signature);
  }
}

/** signature builds a stable key from the inputs a request depends on. */
export function signature(...parts) {
  return JSON.stringify(parts);
}
