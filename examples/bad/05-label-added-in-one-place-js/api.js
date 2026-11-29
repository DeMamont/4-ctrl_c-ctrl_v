// ...the API still accepts orders without a shipping label.
export function apiAccepts(o) {
  return o.ready && !o.hold;
}
