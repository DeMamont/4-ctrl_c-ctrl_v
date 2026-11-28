// The slide's Patch B: the dispatch rule is copied into every entry point.
export const checks = {
  portal: (o) => o.ready && !o.hold,
  api: (o) => o.ready && !o.hold,
  batch: (o) => o.ready && !o.hold,
};
