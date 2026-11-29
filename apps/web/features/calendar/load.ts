import type { CalendarLessonsPage, CalendarRange } from "../../shared/api/calendar.ts";
import type { Lesson } from "../../shared/api/types.ts";

export const CALENDAR_MAX_PAGES = 10;
export const CALENDAR_PAGE_SIZE = 100;
type LoadPage = (range: CalendarRange, offset: number, signal?: AbortSignal) => Promise<CalendarLessonsPage>;

export async function loadCalendarLessons(range: CalendarRange, loadPage: LoadPage, signal: AbortSignal) {
  const lessons = new Map<string, Lesson>();
  let offset = 0;
  for (let pageNumber = 0; pageNumber < CALENDAR_MAX_PAGES; pageNumber++) {
    signal.throwIfAborted();
    const page = await loadPage(range, offset, signal);
    signal.throwIfAborted();
    if (!Array.isArray(page.lessons) || page.lessons.length > CALENDAR_PAGE_SIZE ||
        typeof page.has_more !== "boolean" || page.next_offset !== offset + page.lessons.length ||
        (page.has_more && page.lessons.length !== CALENDAR_PAGE_SIZE)) {
      throw new Error("Не удалось загрузить полный список занятий");
    }
    for (const lesson of page.lessons) lessons.set(lesson.id, lesson);
    if (!page.has_more) return { lessons: [...lessons.values()], hasMore: false };
    offset = page.next_offset;
  }
  return { lessons: [...lessons.values()], hasMore: true };
}
