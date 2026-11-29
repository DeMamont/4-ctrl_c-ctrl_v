import { canShip, priceFor } from "./policy.js";

export function quoteRate(parcel) {
  if (canShip(parcel)) {
    return { eligible: true, priceEur: priceFor(parcel) };
  }
  return { eligible: false, priceEur: null };
}
