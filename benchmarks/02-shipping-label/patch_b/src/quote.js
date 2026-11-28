export function quoteRate(p) {
  if (p.weightKg <= 30 && !p.address.poBox) {
    return { eligible: true, priceEur: 4.99 + p.weightKg * 0.5 };
  }
  return { eligible: false, priceEur: null };
}
