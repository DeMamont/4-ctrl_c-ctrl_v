import { toCsv } from "./csv.js";

export function exportCsv(account, rows) {
  if (account.subscription.active && !account.suspended) {
    return toCsv(rows);
  }
  return null;
}
