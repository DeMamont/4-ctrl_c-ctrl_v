import { dispatch, isDispatchable, queue } from "./dispatch.js";

export function submitPortal(order) {
  if (isDispatchable(order)) {
    return dispatch(order);
  }
  return queue(order);
}
