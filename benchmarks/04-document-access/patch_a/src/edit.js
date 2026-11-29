import { requireModify } from "./policy.js";

export function editDocument(user, doc, text) {
  return { ...requireModify(user, doc), text };
}
