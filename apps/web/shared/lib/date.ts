function zonedFormatter(locale: string, options: Intl.DateTimeFormatOptions) {
  const formatters = new Map<string, Intl.DateTimeFormat>();
  return (timeZone: string) => {
    let formatter = formatters.get(timeZone);
    if (!formatter) {
      formatter = new Intl.DateTimeFormat(locale, { ...options, timeZone });
      if (formatters.size >= 32) formatters.delete(formatters.keys().next().value!);
      formatters.set(timeZone, formatter);
    }
    return formatter;
  };
}

const dateTimeFormatter = zonedFormatter("ru-RU", { dateStyle: "medium", timeStyle: "short" });
const timeFormatter = zonedFormatter("ru-RU", { hour: "2-digit", minute: "2-digit" });
const datePartsFormatter = zonedFormatter("en-US", { year: "numeric", month: "2-digit", day: "2-digit" });
const timePartsFormatter = zonedFormatter("en-US", { hour: "2-digit", minute: "2-digit", hourCycle: "h23" });

export function formatDateTime(value: string, timeZone = "Europe/Moscow"): string {
  return dateTimeFormatter(timeZone).format(new Date(value));
}

export function formatTime(value: string, timeZone = "Europe/Moscow"): string {
  return timeFormatter(timeZone).format(new Date(value));
}

export function dateInTimeZone(value: string, timeZone: string): string {
  const parts = datePartsFormatter(timeZone).formatToParts(new Date(value));
  const part = (type: string) => parts.find((item) => item.type === type)?.value ?? "";
  return `${part("year")}-${part("month")}-${part("day")}`;
}

export function timeInTimeZone(value: string, timeZone: string): { hour: number; minute: number } {
  const parts = timePartsFormatter(timeZone).formatToParts(new Date(value));
  const part = (type: string) => Number(parts.find((item) => item.type === type)?.value ?? 0);
  return { hour: part("hour"), minute: part("minute") };
}

export function todayISO(timeZone = "Europe/Moscow"): string {
  return dateInTimeZone(new Date().toISOString(), timeZone);
}
