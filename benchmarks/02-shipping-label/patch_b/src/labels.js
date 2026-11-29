export function printLabel(parcel) {
  if (parcel.weightKg <= 30 && !parcel.address.poBox) {
    return { printed: true, carrier: "EXPRESS", trackingId: `TRK-${parcel.id}` };
  }
  return { printed: false, reason: "not eligible" };
}
