// ...and so does the batch job.
export function batchAccepts(orders) {
  return orders.filter((o) => o.ready && !o.hold);
}
