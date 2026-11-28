export function schedulePickup(parcel, day) {
  if (parcel.weightKg <= 30 && !parcel.address.poBox) {
    return { scheduled: true, day };
  }
  return { scheduled: false, day: null };
}
