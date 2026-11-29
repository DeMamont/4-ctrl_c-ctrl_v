// Green CI: the same suite runs against both patches and passes for both.
import { describe, test } from "node:test";
import assert from "node:assert/strict";

const SMALL = [{ price: 40, qty: 2 }];
const LARGE = [{ price: 60, qty: 2 }];
const REGULAR = { vip: false };
const VIP = { vip: true };

function near(actual, expected) {
  assert.ok(Math.abs(actual - expected) < 1e-9, `${actual} != ${expected}`);
}

for (const variant of ["patch_a", "patch_b"]) {
  const { cartTotal } = await import(`../${variant}/src/cart.js`);
  const { buildInvoice } = await import(`../${variant}/src/invoice.js`);

  describe(`03-checkout-discount [${variant}]`, () => {
    test("no discount below the threshold", () => {
      near(cartTotal(SMALL, REGULAR), 80);
    });

    test("VIP customers always get 10% off", () => {
      near(cartTotal(SMALL, VIP), 72);
    });

    test("large orders get 10% off", () => {
      near(cartTotal(LARGE, REGULAR), 108);
    });

    test("invoice total matches the cart", () => {
      const invoice = buildInvoice(LARGE, REGULAR);
      near(invoice.total, cartTotal(LARGE, REGULAR));
      assert.equal(invoice.currency, "EUR");
    });
  });
}
