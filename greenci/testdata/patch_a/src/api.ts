import { dispatch, isDispatchable, queue } from "./dispatch";

export function submitApi(o) {
  return isDispatchable(o) ? dispatch(o) : queue(o);
}
