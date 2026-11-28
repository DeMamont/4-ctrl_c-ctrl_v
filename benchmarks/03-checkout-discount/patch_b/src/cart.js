export function cartTotal(items, customer) {
  const subtotal = items.reduce((sum, i) => sum + i.price * i.qty, 0);
  if (customer.vip || subtotal >= 100) {
    return subtotal * 0.9;
  }
  return subtotal;
}
