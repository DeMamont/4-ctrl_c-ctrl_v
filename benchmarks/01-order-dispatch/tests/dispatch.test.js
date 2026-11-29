// Green CI: the same suite runs against both patches and passes for both.
import { describe, test } from "node:test";
import assert from "node:assert/strict";

const READY = { id: 1, ready: true, hold: false };
const ON_HOLD = { id: 2, ready: true, hold: true };
const NOT_READY = { id: 3, ready: false, hold: false };

for (const variant of ["patch_a", "patch_b"]) {
  const { submitPortal } = await import(`../${variant}/src/portal.js`);
  const { submitApi } = await import(`../${variant}/src/api.js`);
  const { runBatch } = await import(`../${variant}/src/batch.js`);

  describe(`01-order-dispatch [${variant}]`, () => {
    test("portal dispatches a ready order", () => {
      assert.equal(submitPortal(READY).status, "dispatched");
    });

    test("portal queues an order on hold", () => {
      assert.equal(submitPortal(ON_HOLD).status, "queued");
    });

    test("api applies the same rule as the portal", () => {
      assert.equal(submitApi(READY).status, "dispatched");
      assert.equal(submitApi(NOT_READY).status, "queued");
    });

    test("batch keeps only dispatchable orders", () => {
      assert.deepEqual(runBatch([READY, ON_HOLD, NOT_READY]), [READY]);
    });
  });
}
