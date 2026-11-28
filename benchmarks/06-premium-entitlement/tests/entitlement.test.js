// Green CI: the same suite runs against both patches and passes for both.
import { describe, test } from "node:test";
import assert from "node:assert/strict";

const LIMITS = { free: 100, premium: 10000 };
const ROWS = [["id", "name"], ["1", "Ada"]];
const PAYING = { subscription: { active: true }, suspended: false };
const SUSPENDED = { subscription: { active: true }, suspended: true };
const LAPSED = { subscription: { active: false }, suspended: false };

for (const variant of ["patch_a", "patch_b"]) {
  const { exportCsv } = await import(`../${variant}/src/export.js`);
  const { apiLimit } = await import(`../${variant}/src/api.js`);

  describe(`06-premium-entitlement [${variant}]`, () => {
    test("paying accounts can export CSV", () => {
      assert.equal(exportCsv(PAYING, ROWS), "id,name\n1,Ada");
    });

    test("suspended and lapsed accounts cannot export", () => {
      assert.equal(exportCsv(SUSPENDED, ROWS), null);
      assert.equal(exportCsv(LAPSED, ROWS), null);
    });

    test("API limit follows the same entitlement", () => {
      assert.equal(apiLimit(PAYING, LIMITS), LIMITS.premium);
      assert.equal(apiLimit(SUSPENDED, LIMITS), LIMITS.free);
    });
  });
}
