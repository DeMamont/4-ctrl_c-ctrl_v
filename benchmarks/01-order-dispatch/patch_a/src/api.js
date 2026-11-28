import { dispatch, isDispatchable, queue } from "./dispatch.js";

export function submitApi(o) {
  return isDispatchable(o) ? dispatch(o) : queue(o);
}
