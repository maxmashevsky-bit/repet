import { request } from "./client";
import type { Lesson } from "./types";

export type CalendarRange = { from: string; to: string };
export type CalendarLessonsPage = { lessons: Lesson[]; has_more: boolean; next_offset: number };
export type LessonWorkflow = {
  balance:number;unpaid?:number;next_kopecks:number;tariff_kopecks:number;charge:string;amount_kopecks:number;homework_skipped:boolean;
  status: Lesson["status"]; started_at: string | null; finished_at: string | null; topic: string;
  homework_sent_at: string | null; homework_due_at: string | null; revision: number;
  scheduled_start_at?: string; scheduled_end_at?: string;
};
export type LessonWorkflowUpdate =
  | { action: "start" | "homework_none" | "homework_sent" | "homework_later" | "cancel" }
  | {action:"finish"; free:boolean; expected_kind:string; expected_kopecks:number; expected_balance:number}
  | { action: "topic"; topic: string }
  | { action: "reschedule"; starts_at: string; ends_at: string };
const workflowPath = (lessonID: string) => `/api/v1/lessons/${encodeURIComponent(lessonID)}/workflow`;

export const calendarApi = {
  lessons(range: CalendarRange, offset = 0, signal?: AbortSignal) {
    const query = new URLSearchParams({ ...range, offset: String(offset) });
    return request<CalendarLessonsPage>(`/api/v1/calendar/lessons?${query}`, { signal });
  },
  workflow: (lessonID: string, signal?: AbortSignal) => request<LessonWorkflow>(workflowPath(lessonID), {signal}),
  updateWorkflow: (lessonID: string, revision: number, update: LessonWorkflowUpdate) =>
    request<LessonWorkflow>(workflowPath(lessonID), {method: "PATCH", body: JSON.stringify({revision, ...update})})
};
