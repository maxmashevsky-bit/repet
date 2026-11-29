import { dateInTimeZone } from "../../shared/lib/date.ts";

export function dateKey(date: Date): string {
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`;
}

function dayStart(date: Date, timeZone: string): string {
  const key = dateKey(date);
  const nominal = Date.UTC(date.getFullYear(), date.getMonth(), date.getDate());
  let low = nominal - 36 * 3600000, high = nominal + 36 * 3600000;
  // Find the first instant of the civil date using the shared timezone helper.
  // This also handles DST days whose local midnight does not exist.
  while (high - low > 1) {
    const middle = Math.floor((low + high) / 2);
    if (dateInTimeZone(new Date(middle).toISOString(), timeZone) < key) low = middle;
    else high = middle;
  }
  return new Date(high).toISOString();
}

export function calendarRange(firstDay: Date, lastDay: Date, timeZone: string): { from: string; to: string } {
  const nextDay = new Date(lastDay);
  nextDay.setDate(nextDay.getDate() + 1);
  return { from: dayStart(firstDay, timeZone), to: dayStart(nextDay, timeZone) };
}
