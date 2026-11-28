import { canShip } from "./policy.js";

export function schedulePickup(parcel, day) {
  if (canShip(parcel)) {
    return { scheduled: true, day };
  }
  return { scheduled: false, day: null };
}
