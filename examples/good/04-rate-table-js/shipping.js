// Prices live in one table instead of being scattered through if-branches.
const RATE_TABLE = [
  { above: 20, perKg: 1.5 },
  { above: 5, perKg: 2.25 },
];
const FLAT_RATE = 7;

export function shippingCost(weight) {
  const tier = RATE_TABLE.find((t) => weight > t.above);
  return tier ? weight * tier.perKg : FLAT_RATE;
}
