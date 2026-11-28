// Green CI: the same suite runs against both patches and passes for both.
import { describe, test } from "node:test";
import assert from "node:assert/strict";

const LIGHT = { id: 7, weightKg: 2, address: { poBox: false } };
const LIMIT = { id: 8, weightKg: 30, address: { poBox: false } };
const HEAVY = { id: 9, weightKg: 31, address: { poBox: false } };
const PO_BOX = { id: 10, weightKg: 1, address: { poBox: true } };

function near(actual, expected) {
  assert.ok(Math.abs(actual - expected) < 1e-9, `${actual} != ${expected}`);
}

for (const variant of ["patch_a", "patch_b"]) {
  const { printLabel } = await import(`../${variant}/src/labels.js`);
  const { quoteRate } = await import(`../${variant}/src/quote.js`);
  const { schedulePickup } = await import(`../${variant}/src/pickup.js`);

  describe(`02-shipping-label [${variant}]`, () => {
    test("prints an express label for a light parcel", () => {
      const label = printLabel(LIGHT);
      assert.equal(label.printed, true);
      assert.equal(label.carrier, "EXPRESS");
      assert.equal(label.trackingId, "TRK-7");
    });

    test("the weight limit is inclusive", () => {
      assert.equal(printLabel(LIMIT).printed, true);
    });

    test("refuses heavy parcels and PO boxes", () => {
      assert.equal(printLabel(HEAVY).reason, "not eligible");
      assert.equal(printLabel(PO_BOX).printed, false);
    });

    test("quotes base price plus per-kg rate", () => {
      near(quoteRate(LIGHT).priceEur, 5.99);
      assert.equal(quoteRate(HEAVY).eligible, false);
    });

    test("schedules pickup only for shippable parcels", () => {
      assert.deepEqual(schedulePickup(LIGHT, "mon"), { scheduled: true, day: "mon" });
      assert.deepEqual(schedulePickup(PO_BOX, "mon"), { scheduled: false, day: null });
    });
  });
}
