export function runBatch(items) {
  return items.filter((x) => x.ready && !x.hold);
}
