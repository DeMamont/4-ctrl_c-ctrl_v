import { dispatch, queue } from "./dispatch.js";

export function submitApi(o) {
  if (o.ready && !o.hold) {
    return dispatch(o);
  }
  return queue(o);
}
