import { canDispatch } from "./rules.js";

export function portalAccepts(order) {
  return canDispatch(order);
}

export function batchAccepts(orders) {
  return orders.filter(canDispatch);
}
