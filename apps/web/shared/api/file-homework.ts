import { request } from "./client";

export type HomeworkKind = "numeric" | "text" | "long_text";
export type HomeworkQuestion = { id: string; type: HomeworkKind; prompt: string; key?: string };
export type HomeworkDocument = { title: string; note: string; first: number; questions: HomeworkQuestion[] };
export type HomeworkFile = { id: string; name: string; content_type: "application/pdf" | "image/png" | "image/jpeg" };
export type HomeworkIssueDraft = { due_at?: string; student_ids?: string[] };
export type HomeworkTemplate = {
  id: string; revision: number; document: HomeworkDocument; settings: HomeworkIssueDraft; file?: HomeworkFile; in_library: boolean; updated_at: string;
};
export type HomeworkDraft = {
  answers?: Record<string, string>; written?: Record<string, string>; comment?: string; discuss?: string[]; files?: HomeworkFile[];
};
export type TestItem = { id: string; number: number; answer: string; key: string; status: "correct" | "incorrect" | "blank" };
export type HomeworkMark = { status: "" | "correct" | "partial" | "wrong" | "redo" | "discuss"; comment: string; score?: number };
export type HomeworkReport = { text: string; marks: Record<string, HomeworkMark> };
export type HomeworkAttempt = {
  number: number; submission: HomeworkDraft; test?: { correct: number; total: number; items: TestItem[] };
  report?: HomeworkReport; report_draft?: HomeworkReport; report_revision?: number; submitted_at: string; published_at?: string;
};
export type FileHomework = {
  id: string; status: "assigned" | "overdue" | "submitted" | "revision" | "done";
  due_at: string; document: HomeworkDocument; condition?: HomeworkFile;
  draft?: HomeworkDraft; revision: number; attempt: number; history: HomeworkAttempt[];
};

const templates = "/api/v1/homework-templates";
const templatePath = (id: string) => templates + "/" + encodeURIComponent(id);
const assignmentPath = (id: string) => "/api/v1/assignments/" + encodeURIComponent(id) + "/file-homework";

function post<T>(path: string, payload: object, files: readonly File[] = []) {
  if (!files.length) return request<T>(path, { method: "POST", body: JSON.stringify(payload) });
  const body = new FormData();
  body.set("payload", JSON.stringify(payload));
  for (const file of files) body.append("files", file);
  return request<T>(path, { method: "POST", body });
}

export const fileHomeworkApi = {
  templates: (q = "", offset = 0, signal?: AbortSignal) => request<{ templates: HomeworkTemplate[]; has_more: boolean }>(
    templates + "?" + new URLSearchParams({ q, offset: String(offset) }), { signal }),
  template: (id: string, revision = 0, signal?: AbortSignal) => request<HomeworkTemplate>(templatePath(id) + "?revision=" + revision, { signal }),
  saveTemplate: (id: string, payload: { document: HomeworkDocument; settings: HomeworkIssueDraft; revision: number; library: boolean; remove_file: boolean }, file?: File) =>
    post<HomeworkTemplate>(templatePath(id), payload, file ? [file] : []),
  copy: (id: string) => post<HomeworkTemplate>(templatePath(id) + "/copy", {}),
  issue: (id: string, payload: { revision: number; request_id: string; student_ids: string[]; due_at: string; lesson_id?: string }) =>
    post<{ assignment_ids: string[] }>(templatePath(id) + "/issue", payload),
  templateFile: (id: string, file: string) => templatePath(id) + "/files/" + encodeURIComponent(file),
  assignment: (id: string, signal?: AbortSignal) => request<FileHomework>(assignmentPath(id), { signal }),
  file: (id: string, file: string) => assignmentPath(id) + "/files/" + encodeURIComponent(file),
  save: (id: string, revision: number, attempt: number, draft: HomeworkDraft, files: readonly File[] = []) =>
    post<{ revision: number; draft: HomeworkDraft }>(assignmentPath(id) + "/draft", {
      revision, attempt, answers: draft.answers, written: draft.written, comment: draft.comment,
      discuss: draft.discuss, file_ids: draft.files?.map(file => file.id) ?? [],
    }, files),
  submit: (id: string, revision: number, attempt: number, request_id: string) =>
    post<FileHomework>(assignmentPath(id) + "/submit", { revision, attempt, request_id }),
  report: (id: string, attempt: number, revision: number, report: HomeworkReport, publish: boolean) =>
    post<FileHomework>(assignmentPath(id) + "/report", { attempt, revision, report, publish }),
};
