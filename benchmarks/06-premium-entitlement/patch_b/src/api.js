export function apiLimit(account, limits) {
  if (account.subscription.active && !account.suspended) {
    return limits.premium;
  }
  return limits.free;
}
