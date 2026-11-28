import { isDispatchable } from "./dispatch";

export function runBatch(items) {
  return items.filter(isDispatchable);
}
