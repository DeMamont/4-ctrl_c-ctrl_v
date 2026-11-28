// "Tomorrow" requirement applied to the portal only...
export function portalAccepts(o) {
  return o.ready && !o.hold && o.hasLabel;
}
