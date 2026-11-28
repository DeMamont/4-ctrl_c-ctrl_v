import { dispatch, queue } from "./dispatch.js";

export function submitPortal(order) {
  if (order.ready && !order.hold) {
    return dispatch(order);
  }
  return queue(order);
}
