export function processOrder(order) {
  if (order) {
    if (order.items) {
      for (const item of order.items) {
        if (item.qty) {
          if (item.stock) {
            if (item.qty <= item.stock) {
              item.reserved = true;
            } else {
              item.backorder = true;
            }
          } else {
            item.outOfStock = true;
          }
        } else {
          item.skipped = true;
        }
      }
    }
  }
  return order;
}
