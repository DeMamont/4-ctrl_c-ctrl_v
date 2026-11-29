import { requireModify } from "./policy.js";

export function deleteDocument(user, doc) {
  return { ...requireModify(user, doc), deleted: true };
}
