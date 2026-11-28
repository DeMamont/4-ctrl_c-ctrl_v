import { isDispatchable } from "./dispatch.js";

export function runBatch(items) {
  return items.filter(isDispatchable);
}
