export function dispatch(order) {
  return { status: "dispatched", order };
}

export function queue(order) {
  return { status: "queued", order };
}
