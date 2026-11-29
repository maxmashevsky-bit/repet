import test from "node:test";
import assert from "node:assert/strict";
import { calendarRange } from "../features/calendar/range.ts";
import { loadCalendarLessons, CALENDAR_MAX_PAGES } from "../features/calendar/load.ts";

const day = value => new Date(`${value}T12:00:00`);
const range = { from: "2032-03-01T00:00:00.000Z", to: "2032-03-08T00:00:00.000Z" };
const lessons = count => Array.from({ length: count }, (_, index) => ({ id: String(index), starts_at: range.from }));

test("calendar boundaries use the user's timezone, not the device timezone", () => {
  assert.deepEqual(calendarRange(day("2032-03-01"), day("2032-03-07"), "Europe/Moscow"), {
    from: "2032-02-29T21:00:00.000Z", to: "2032-03-07T21:00:00.000Z"
  });
  assert.deepEqual(calendarRange(day("2032-01-31"), day("2032-02-01"), "Pacific/Kiritimati"), {
    from: "2032-01-30T10:00:00.000Z", to: "2032-02-01T10:00:00.000Z"
  });
});

test("calendar boundaries handle short/long DST days and absent local midnight", () => {
  for (const [date, from, to] of [
    ["2026-03-08", "2026-03-08T05:00:00.000Z", "2026-03-09T04:00:00.000Z"],
    ["2026-11-01", "2026-11-01T04:00:00.000Z", "2026-11-02T05:00:00.000Z"]
  ]) assert.deepEqual(calendarRange(day(date), day(date), "America/New_York"), { from, to });
  assert.deepEqual(calendarRange(day("2018-11-04"), day("2018-11-04"), "America/Sao_Paulo"), {
    from: "2018-11-04T03:00:00.000Z", to: "2018-11-05T02:00:00.000Z"
  });
});

test("month query includes all 42 visible dates, including adjacent month cells", () => {
  const result = calendarRange(day("2032-02-23"), day("2032-04-04"), "Europe/Moscow");
  assert.equal(Date.parse(result.to) - Date.parse(result.from), 42 * 86400000);
  assert.deepEqual(result, { from: "2032-02-22T21:00:00.000Z", to: "2032-04-04T21:00:00.000Z" });
});

test("selected range loads past the first 100 lessons until complete", async () => {
  const source = lessons(237), calls = [], signal = new AbortController().signal;
  const result = await loadCalendarLessons(range, async (query, offset, receivedSignal) => {
    calls.push(offset);
    assert.deepEqual(query, range);
    assert.equal(receivedSignal, signal);
    const page = source.slice(offset, offset + 100);
    return { lessons: page, has_more: offset + page.length < source.length, next_offset: offset + page.length };
  }, signal);
  assert.deepEqual(calls, [0, 100, 200]);
  assert.deepEqual(result, { lessons: source, hasMore: false });
});

test("calendar stops at its hard cap and reports that more lessons exist", async () => {
  let calls = 0;
  const result = await loadCalendarLessons(range, async (_, offset) => {
    calls++;
    return { lessons: lessons(100).map(item => ({ ...item, id: String(offset + Number(item.id)) })), has_more: true, next_offset: offset + 100 };
  }, new AbortController().signal);
  assert.equal(calls, CALENDAR_MAX_PAGES);
  assert.equal(result.lessons.length, 1000);
  assert.equal(result.hasMore, true);
});

test("calendar handles empty, failed, malformed and aborted pages without false completeness", async () => {
  const signal = new AbortController().signal;
  assert.deepEqual(await loadCalendarLessons(range, async () => ({ lessons: [], has_more: false, next_offset: 0 }), signal), { lessons: [], hasMore: false });
  await assert.rejects(loadCalendarLessons(range, async () => { throw new Error("offline"); }, signal), /offline/);
  for (const page of [
    { lessons: lessons(101), has_more: false, next_offset: 101 },
    { lessons: [], has_more: true, next_offset: 0 },
    { lessons: lessons(100), has_more: true, next_offset: 0 }
  ]) await assert.rejects(loadCalendarLessons(range, async () => page, signal), /полный список/);
  const controller = new AbortController();
  let calls = 0;
  await assert.rejects(loadCalendarLessons(range, async () => {
    calls++;
    controller.abort();
    return { lessons: lessons(100), has_more: true, next_offset: 100 };
  }, controller.signal), { name: "AbortError" });
  assert.equal(calls, 1);
  await assert.rejects(loadCalendarLessons(range, async () => { calls++; }, controller.signal), { name: "AbortError" });
  assert.equal(calls, 1);
});
