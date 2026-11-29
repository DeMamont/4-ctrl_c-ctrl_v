function reserve(item) {
  if (item.qty <= item.stock) {
    return { ...item, reserved: true };
  }
  return { ...item, backorder: true };
}

function isReservable(item) {
  return item.qty && item.stock;
}

export function processOrder(order) {
  if (!order || !order.items) {
    return order;
  }
  return { ...order, items: order.items.filter(isReservable).map(reserve) };
}
