import { CURRENCY, applyDiscount, subtotalOf } from "./pricing.js";

export function buildInvoice(lines, customer) {
  return { total: applyDiscount(customer, subtotalOf(lines)), currency: CURRENCY };
}
