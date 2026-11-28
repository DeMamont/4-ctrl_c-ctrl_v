// Shipping policy lives here and only here: label printing, rate quotes and
// pickup scheduling all ask canShip(), so raising the weight limit is one edit.
export const MAX_WEIGHT_KG = 30;
export const CARRIER = "EXPRESS";
export const BASE_PRICE_EUR = 4.99;
export const PRICE_PER_KG_EUR = 0.5;

export function canShip(parcel) {
  return parcel.weightKg <= MAX_WEIGHT_KG && !parcel.address.poBox;
}

export function priceFor(parcel) {
  return BASE_PRICE_EUR + parcel.weightKg * PRICE_PER_KG_EUR;
}
