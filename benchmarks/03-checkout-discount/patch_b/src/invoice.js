export function buildInvoice(lines, customer) {
  const net = lines.reduce((acc, l) => acc + l.price * l.qty, 0);
  if (customer.vip || net >= 100) {
    return { total: net * 0.9, currency: "EUR" };
  }
  return { total: net, currency: "EUR" };
}
