// The single definition of order dispatch eligibility. Every entry point calls
// this helper instead of re-implementing the rule, so a requirement change is
// one edit.
export function isDispatchable(order) {
  return order.ready && !order.hold;
}

export function dispatch(order) {
  return { status: "dispatched", order };
}

export function queue(order) {
  return { status: "queued", order };
}
