export function shippingCost(weight) {
  if (weight > 20) {
    return weight * 1.5;
  }
  if (weight > 5) {
    return weight * 2.25;
  }
  return 7;
}
