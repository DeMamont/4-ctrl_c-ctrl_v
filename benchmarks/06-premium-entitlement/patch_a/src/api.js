import { hasPremium } from "./entitlements.js";

export function apiLimit(account, limits) {
  return hasPremium(account) ? limits.premium : limits.free;
}
