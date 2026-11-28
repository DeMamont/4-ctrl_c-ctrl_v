import { dispatch } from "./dispatch";

export function submitApi(o) {
  if (o.ready && !o.hold) {
    return dispatch(o);
  }
  return queue(o);
}
