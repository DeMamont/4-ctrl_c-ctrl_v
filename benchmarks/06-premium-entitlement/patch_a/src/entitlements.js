// Who counts as a paying customer is decided in one place.
export function hasPremium(account) {
  return account.subscription.active && !account.suspended;
}
