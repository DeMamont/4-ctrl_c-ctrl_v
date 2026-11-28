// One pricing module: the VIP threshold and factor are named, and both the
// cart and the invoice go through applyDiscount().
export const VIP_THRESHOLD_EUR = 100;
export const VIP_PRICE_FACTOR = 0.9;
export const CURRENCY = "EUR";

export function subtotalOf(lines) {
  return lines.reduce((sum, line) => sum + line.price * line.qty, 0);
}

export function qualifiesForDiscount(customer, amount) {
  return customer.vip || amount >= VIP_THRESHOLD_EUR;
}

export function applyDiscount(customer, amount) {
  return qualifiesForDiscount(customer, amount) ? amount * VIP_PRICE_FACTOR : amount;
}
