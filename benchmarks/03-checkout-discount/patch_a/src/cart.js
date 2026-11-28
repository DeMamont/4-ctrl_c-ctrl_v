import { applyDiscount, subtotalOf } from "./pricing.js";

export function cartTotal(items, customer) {
  return applyDiscount(customer, subtotalOf(items));
}
