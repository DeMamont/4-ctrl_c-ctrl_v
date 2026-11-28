// "Tomorrow" requirement done right: the label check is added in ONE place
// and every entry point picks it up.
export function canDispatch(o) {
  return o.ready && !o.hold && o.hasLabel;
}
