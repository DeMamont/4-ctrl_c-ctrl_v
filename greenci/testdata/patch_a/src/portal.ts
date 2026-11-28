import { dispatch, isDispatchable, queue } from "./dispatch";

export function submitPortal(order) {
  if (!isDispatchable(order)) {
    return queue(order);
  }
  return dispatch(order);
}
