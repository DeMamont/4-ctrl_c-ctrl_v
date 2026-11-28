import { toCsv } from "./csv.js";
import { hasPremium } from "./entitlements.js";

export function exportCsv(account, rows) {
  if (hasPremium(account)) {
    return toCsv(rows);
  }
  return null;
}
