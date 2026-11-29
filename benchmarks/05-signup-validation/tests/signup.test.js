// Green CI: the same suite runs against both patches and passes for both.
import { describe, test } from "node:test";
import assert from "node:assert/strict";

const CASES = [
  ["missing form", null, ["form required"]],
  ["missing email", {}, ["email required"]],
  ["email without @", { email: "alice" }, ["email invalid"]],
  ["missing password", { email: "alice@example.com" }, ["password required"]],
  ["short password", { email: "alice@example.com", password: "hunter2" }, ["password too short"]],
  ["valid form", { email: "alice@example.com", password: "correct-horse-battery" }, []],
];

for (const variant of ["patch_a", "patch_b"]) {
  const { validateSignup } = await import(`../${variant}/src/signup.js`);

  describe(`05-signup-validation [${variant}]`, () => {
    for (const [name, form, expected] of CASES) {
      test(name, () => {
        assert.deepEqual(validateSignup(form), expected);
      });
    }
  });
}
