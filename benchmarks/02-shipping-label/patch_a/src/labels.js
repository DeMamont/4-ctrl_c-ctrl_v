import { CARRIER, canShip } from "./policy.js";

function buildLabel(parcel) {
  return { printed: true, carrier: CARRIER, trackingId: `TRK-${parcel.id}` };
}

function rejectLabel() {
  return { printed: false, reason: "not eligible" };
}

export function printLabel(parcel) {
  if (canShip(parcel)) {
    return buildLabel(parcel);
  }
  return rejectLabel();
}
