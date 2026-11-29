import { requireModify } from "./policy.js";

export function publishDocument(user, doc) {
  return { ...requireModify(user, doc), published: true };
}
