import { request } from "./client";
import type { Lesson } from "./types";

export type CalendarRange = { from: string; to: string };
export type CalendarLessonsPage = { lessons: Lesson[]; has_more: boolean; next_offset: number };
export type LessonWorkflow = {
  status: Lesson["status"]; started_at: string | null; finished_at: string | null; topic: string;
  homework_sent_at: string | null; homework_due_at: string | null; revision: number;
};
export type LessonWorkflowAction = "start" | "finish" | "topic" | "homework_sent" | "homework_later";
const workflowPath = (lessonID: string) => `/api/v1/lessons/${encodeURIComponent(lessonID)}/workflow`;

export const calendarApi = {
  lessons(range: CalendarRange, offset = 0, signal?: AbortSignal) {
    const query = new URLSearchParams({ ...range, offset: String(offset) });
    return request<CalendarLessonsPage>(`/api/v1/calendar/lessons?${query}`, { signal });
  },
  workflow: (lessonID: string, signal?: AbortSignal) => request<LessonWorkflow>(workflowPath(lessonID), {signal}),
  updateWorkflow: (lessonID: string, action: LessonWorkflowAction, revision: number, topic?: string) =>
    request<LessonWorkflow>(workflowPath(lessonID), {method: "PATCH", body: JSON.stringify({action, revision, topic})})
};
