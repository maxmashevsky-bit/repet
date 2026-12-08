import { request } from "./client";

export type CatalogTrack = "school" | "olympiad" | "oge" | "ege";
export type CatalogStatus = "draft" | "published" | "archived";
export type CatalogPage<T> = { items: T[]; total: number; limit: number; offset: number };
export type CourseInput = { title: string; description: string; track: CatalogTrack; grade_min: number; grade_max: number; difficulty: number; visibility: "linked_students" | "organization" };
export type Course = CourseInput & { id: string; author_id: string; author_name: string; status: CatalogStatus };
export type TopicInput = { title: string; description: string; parent_id: string | null; position: number };
export type Topic = TopicInput & { id: string; course_id: string; status: CatalogStatus };
export type CatalogCourseOption = Omit<Course, "description" | "author_name">;
export type CatalogTopicOption = Omit<Topic, "description">;
export type LibraryStructure = { courses: CatalogCourseOption[]; topics: CatalogTopicOption[] };
export type LearningExample = { title:string; explanation:string; min:number; max:number; steps:{text:string;value:number}[] };
export type LessonInput = { topic_id: string; title: string; summary: string; content: string; track: CatalogTrack; grade_min: number; grade_max: number; difficulty: number; example?:LearningExample|null };
export type ExerciseMedia = { asset_id: string; alt: string };
export type Exercise = { id: string; kind: "text" | "numeric" | "single_choice" | "multiple_choice" | "long_text" | "number_line" | "grid_select" | "matching" | "ordering" | "geometry"; prompt: string; options: string[]; difficulty: number; position: number; config?: Record<string, unknown>; hint_count?: number; media?: ExerciseMedia[] };
export type AnswerKey = { exercise_id: string; answer: string; explanation: string; hints?: string[] };
export type ExerciseInput = Omit<Exercise, "id" | "hint_count"> & { answer_key: { answer: string; explanation: string; hints?: string[] } };
export type ExerciseWriteResult = Exercise & { draft_revision: number };
export type LessonVersion = LessonInput & { id: string; number: number; exercises: Exercise[]; created_at: string; published_at: string | null };
export type LearningLesson = { id: string; course_id: string; author_id: string; author_name: string; status: CatalogStatus; draft_revision: number; has_unpublished_changes: boolean; version: LessonVersion };
export type LearningLessonReader = { lesson: LearningLesson; course_title: string; topic_title?: string; progress?: unknown };
export type LearningLessonEditor = { lesson: LearningLesson; keys: AnswerKey[]; structure: LibraryStructure; has_pdf_source: boolean };
export type LearningLessonCard = Pick<LearningLesson, "id" | "course_id" | "status"> &
  Pick<LessonInput, "topic_id" | "title" | "summary" | "track" | "grade_min" | "grade_max" | "difficulty"> &
  { course_title: string; topic_title: string; exercise_count: number };
export type CatalogQuery = { q?: string; track?: string; grade?: string; difficulty?: string; course_id?: string; topic_id?: string; author_id?: string; status?: string; limit?: number; offset?: number };

const base = "/api/v1/catalog";
function query(values: CatalogQuery & { view?: "cards" } = {}) {
  const params = new URLSearchParams();
  Object.entries(values).forEach(([key, value]) => { if (value !== undefined && value !== "") params.set(key, String(value)); });
  return params.size ? `?${params}` : "";
}
function write<T>(path: string, body: object, method = "POST") {
  return request<T>(base + path, { method, body: JSON.stringify(body) });
}

export const catalogApi = {
  courses: (filter: CatalogQuery = {}, signal?: AbortSignal) => request<CatalogPage<Course>>(base + "/courses" + query(filter), { signal }),
  course: (id: string, signal?: AbortSignal) => request<Course>(`${base}/courses/${encodeURIComponent(id)}`, { signal }),
  createCourse: (input: CourseInput) => write<Course>("/courses", input),
  publishCourse: (id: string) => write<Course>(`/courses/${encodeURIComponent(id)}/publish`, {}),
  topics: (id: string, filter: CatalogQuery = {}, signal?: AbortSignal) => request<CatalogPage<Topic>>(`${base}/courses/${encodeURIComponent(id)}/topics${query(filter)}`, { signal }),
  createTopic: (id: string, input: TopicInput) => write<Topic>(`/courses/${encodeURIComponent(id)}/topics`, input),
  publishTopic: (id: string) => write<Topic>(`/topics/${encodeURIComponent(id)}/publish`, {}),
  lessons: (filter: CatalogQuery = {}, signal?: AbortSignal) => request<CatalogPage<LearningLesson>>(base + "/lessons" + query(filter), { signal }),
  lessonCards: (filter: CatalogQuery & { search?: "content" }, signal?: AbortSignal) => request<CatalogPage<LearningLessonCard>>(base + "/lessons" + query({...filter, view: "cards"}), { signal }),
  lesson: (id: string, signal?: AbortSignal) => request<LearningLesson>(`${base}/lessons/${encodeURIComponent(id)}`, { signal }),
  reader: (id: string, signal?: AbortSignal) => request<LearningLessonReader>(`${base}/lessons/${encodeURIComponent(id)}?view=reader`, { signal }),
  editor: (id: string, signal?: AbortSignal) => request<LearningLessonEditor>(`${base}/lessons/${encodeURIComponent(id)}?view=editor`, { signal }),
  createLesson: (id: string, input: LessonInput) => write<LearningLesson>(`/courses/${encodeURIComponent(id)}/lessons`, input),
  updateLesson: (id: string, input: LessonInput, expectedRevision: number) => write<LearningLesson>(`/lessons/${encodeURIComponent(id)}`, { ...input, expected_revision: expectedRevision }, "PUT"),
  publishLesson: (id: string, expectedRevision: number) => write<LearningLesson>(`/lessons/${encodeURIComponent(id)}/publish`, { expected_revision: expectedRevision }),
  versions: (id: string, signal?: AbortSignal) => request<CatalogPage<LessonVersion>>(`${base}/lessons/${encodeURIComponent(id)}/versions?limit=1`, { signal }),
  version: (id: string, number: number, signal?: AbortSignal) => request<LearningLesson>(`${base}/lessons/${encodeURIComponent(id)}/versions/${number}`, { signal }),
  keys: (id: string, signal?: AbortSignal) => request<{ items: AnswerKey[] }>(`${base}/lessons/${encodeURIComponent(id)}/answer-keys`, { signal }),
  saveExercise: (id: string, input: ExerciseInput, expectedRevision: number, exerciseID?: string, requestNonce?: string) => {
    if (!exerciseID && !requestNonce) throw new Error("Exercise creation requires a stable request nonce");
    return request<ExerciseWriteResult>(`${base}/lessons/${encodeURIComponent(id)}/exercises${exerciseID ? `/${encodeURIComponent(exerciseID)}` : ""}`, {
      method: exerciseID ? "PUT" : "POST",
      body: JSON.stringify({ ...input, expected_revision: expectedRevision }),
      ...(exerciseID ? {} : { headers: { "Idempotency-Key": requestNonce! } })
    });
  }
};

export async function allCatalogPages<T>(load: (offset: number) => Promise<CatalogPage<T>>): Promise<T[]> {
  const result: T[] = [];
  let offset = 0;
  for (;;) {
    const page = await load(offset);
    result.push(...page.items);
    offset += page.items.length;
    if (offset >= page.total) return result;
    if (!page.items.length || offset > 100000) throw new Error("Список изменился. Обновите страницу.");
  }
}

export function loadLibraryStructure(signal?: AbortSignal, authorID?: string) {
  return request<LibraryStructure>(base + "/structure" + query({ author_id: authorID }), { signal });
}
