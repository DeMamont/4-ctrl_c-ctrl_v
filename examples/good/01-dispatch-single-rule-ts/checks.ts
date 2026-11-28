// The slide's Patch A: one named rule, every entry point refers to it.
const canDispatch = (o) => o.ready && !o.hold;

export const checks = {
  portal: canDispatch,
  api: canDispatch,
  batch: canDispatch,
};
