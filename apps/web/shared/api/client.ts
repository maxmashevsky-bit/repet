import type { CatalogPage } from "./catalog";
import type { Assignment, ChatUpdates, ConversationMessages, Dashboard, Lesson, Message, MessageAttachmentInput, NotificationItem, NotificationSummary, Relation, User, WorkspaceSection, WorkspaceUpdates } from "./types";
import { answerDraftAccount, setAnswerDraftAccount } from "../lib/answer-drafts.ts";

const API_BASE = "";

type JsonBody = Record<string, unknown>;

export type AccountSession = {id: string; created_at: string; expires_at: string; current: boolean};

export class ApiError extends Error {
  readonly status: number;
  readonly code?: string;
  readonly retryAt?: number;

  constructor(message: string, status: number, code?: string, retryAt?: number) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
    this.retryAt = retryAt;
  }
}

const requestErrors: Record<number, string> = {
  400: "Проверьте заполненные поля и повторите попытку.",
  401: "Сеанс завершён. Войдите снова.",
  403: "У вас нет доступа к этому действию.",
  404: "Данные больше недоступны.",
  409: "Данные изменились. Обновите страницу, прежде чем повторить действие.",
  413: "Файл или данные слишком большие.",
  415: "Этот формат файла не поддерживается.",
  422: "Действие недоступно в текущем состоянии.",
  429: "Слишком много запросов. Подождите и попробуйте снова.",
};

const requestCodeMessages = new Map([
  ["email_unverified", "Подтвердите электронную почту, чтобы открыть кабинет."],
  ["attachment_quota_exceeded", "Достигнут предел хранения вложений для аккаунта или организации."],
  ["attachment_validation_unavailable", "Проверка PDF временно недоступна. Повторите загрузку позже."]
]);

export async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  if (!(init.body instanceof FormData) && !headers.has("Content-Type")) headers.set("Content-Type", "application/json");
  let response: Response;
  try {
    response = await fetch(`${API_BASE}${path}`, {
      ...init,
      credentials: "include",
      headers,
      cache: "no-store"
    });
  } catch (cause) {
    if (init.signal?.aborted) throw cause;
    throw new ApiError("Проверьте подключение к интернету и повторите попытку.", 0);
  }
  const payload: unknown = await response.json().catch(error => {
    if (init.signal?.aborted) throw error;
    if (response.ok && response.status !== 204) throw new ApiError("Сервис временно недоступен. Повторите попытку позже.", 502);
    return undefined;
  });
  if (!response.ok) {
    let code: string | undefined;
    if (typeof payload === "object" && payload && "error" in payload) {
      const err = payload.error;
      if (typeof err === "object" && err && "code" in err && typeof err.code === "string") code = err.code;
    }
    const message = (code ? requestCodeMessages.get(code) : undefined) ??
      requestErrors[response.status] ?? (response.status >= 500 ? "Сервис временно недоступен. Повторите попытку позже." : "Не удалось выполнить запрос.");
    const retryAfter = response.headers.get("Retry-After");
    const retryAt = retryAfter === null ? NaN : /^\d+$/.test(retryAfter) ? Date.now() + Number(retryAfter) * 1000 : Date.parse(retryAfter);
    throw new ApiError(message, response.status, code, Number.isFinite(retryAt) ? retryAt : undefined);
  }
  return payload as T;
}

function post<T>(path: string, body: JsonBody, init: RequestInit = {}) {
  return request<T>(path, {
    ...init,
    method: "POST",
    body: JSON.stringify(body)
  });
}

function postAssignment(path: string, payload: JsonBody, files: readonly File[] = []) {
  if (!files.length) return post<Assignment>(path, payload);
  const body = new FormData();
  body.set("payload", JSON.stringify(payload));
  for (const file of files) body.append("files", file);
  return request<Assignment>(path, { method: "POST", body });
}

export const authApi = {
  async register(input: { displayName: string; email: string; password: string; acceptTerms: boolean }) {
    const result = await post<{ user: User; verification_email_queued: boolean }>("/api/v1/auth/register", {
      display_name: input.displayName,
      email: input.email,
      password: input.password,
      accept_terms: input.acceptTerms
    });
    setAnswerDraftAccount(result.user.id);
    return result;
  },
  acceptTutorInvitation(token: string) {
    return post<{ user: User }>("/api/v1/auth/tutor-invitations/accept", { token });
  },
  async login(input: { email: string; password: string; mfa_code?: string }) {
    const result = await post<{ user: User }>("/api/v1/auth/login", input);
    setAnswerDraftAccount(result.user.id);
    return result;
  },
  enrollMFA: (password: string) => post<{ setup_key: string }>("/api/v1/auth/mfa/enroll", { password }),
  confirmMFA: (code: string) => post<{ recovery_codes: string[] }>("/api/v1/auth/mfa/confirm", { code }),
  async logout() {
    const account = answerDraftAccount();
    const result = await post<{ status: string }>("/api/v1/auth/logout", {}).catch(error => {
      if (error instanceof ApiError && error.status === 401) return { status: "ok" };
      throw error;
    });
    if (answerDraftAccount() === account) setAnswerDraftAccount(null);
    return result;
  },
  forgotPassword(email: string) {
    return post<{ status: string }>("/api/v1/auth/forgot-password", { email });
  },
  resetPassword(token: string, password: string) {
    return post<{ status: string }>("/api/v1/auth/reset-password", { token, password });
  },
  resendVerification: () => post<{status:string}>("/api/v1/auth/verification-email", {}),
  verifyEmail: (token:string) => post<{user:User}>("/api/v1/auth/verify-email", {token}),
  sessions: (offset: number, signal?: AbortSignal) =>
    request<CatalogPage<AccountSession>>(`/api/v1/auth/sessions?offset=${offset}`, {signal}),
  revokeSession: (id: string) => request<{status: string}>(`/api/v1/auth/sessions/${encodeURIComponent(id)}`, {method: "DELETE"}),
  revokeOtherSessions: () => request<{status: string}>("/api/v1/auth/sessions/others", {method: "DELETE"}),
  profileExportPath: "/api/v1/account/export-profile",
  deletionRequest: (signal?: AbortSignal) => request<{requested_at: string | null}>("/api/v1/account/deletion-request", {signal}),
  requestDeletion: () => post<{requested_at: string}>("/api/v1/account/deletion-request", {confirm: true})
};

export const productApi = {
  me: () => request<User>("/api/v1/me"),
  dashboard: async (sections: WorkspaceSection[], signal?: AbortSignal, withChatVersion = false): Promise<Dashboard & { conversation_list_version?: string }> => {
    const include = sections.map(section => section === "notifications" ? "notification_summary" : section);
    const query = new URLSearchParams({ include: [...include, ...(withChatVersion ? ["conversation_list_version"] : [])].join(",") });
    const dashboard = await request<Partial<Omit<Dashboard, "notifications">> & Pick<Dashboard, "user"> & {
      notification_summary?: NotificationSummary; conversation_list_version?: string;
    }>(`/api/v1/dashboard?${query}`, { signal });
    return {
      user: dashboard.user,
      relations: dashboard.relations ?? [],
      lessons: dashboard.lessons ?? [],
      assignments: dashboard.assignments ?? [],
      assignment_summary: dashboard.assignment_summary ?? { review: [], review_total: 0 },
      conversations: dashboard.conversations ?? [],
      conversation_list_version: dashboard.conversation_list_version,
      notifications: dashboard.notification_summary ?? { unread: 0, version: "" }
    };
  },
  workspaceUpdates: (rosterVersion: string | undefined, signal?: AbortSignal) => {
    const query = new URLSearchParams({ include: "notification_summary" });
    if (rosterVersion !== undefined) {
      query.set("include", "notification_summary,relations,conversations");
      query.set("roster_version", rosterVersion);
    }
    return request<WorkspaceUpdates>(`/api/v1/dashboard?${query}`, { signal });
  },
  updateProfile: (input: { displayName: string; timezone: string; locale: string }) =>
    post<User>("/api/v1/profile", {
      display_name: input.displayName,
      timezone: input.timezone,
      locale: input.locale
    }),
  createInvitation: (studentEmail: string, studentName: string) =>
    post<{ token: string; accept_url: string }>("/api/v1/invitations", {
      student_email: studentEmail,
      student_name: studentName
    }),
  acceptInvitation: (token: string) => post<{ id: string }>(`/api/v1/invitations/${encodeURIComponent(token)}/accept`, {}),
  relations: async (signal?: AbortSignal) => (await request<{ relations: Relation[] }>("/api/v1/relations", { signal })).relations ?? [],
  endRelation: (id: string) => post<void>(`/api/v1/relations/${encodeURIComponent(id)}/end`, {}),
  createLesson: (input: { relationID: string; title: string; startsAt: string; endsAt: string }) =>
    post<Lesson>("/api/v1/lessons", {
      relation_id: input.relationID,
      title: input.title,
      starts_at: input.startsAt,
      ends_at: input.endsAt
    }),
  chatUpdates: (listVersion: string, signal?: AbortSignal, thread?: { id: string; after?: number }) => {
    const query = new URLSearchParams({ list_version: listVersion });
    if (thread) {
      query.set("conversation_id", thread.id);
      if (thread.after !== undefined) query.set("after_sequence", String(thread.after));
    }
    return request<ChatUpdates>(`/api/v1/messages/conversations?${query}`, { signal });
  },
  messages: (conversationID: string, page: { offset: number } | { after_sequence: number } | { before_sequence: number } | { through_sequence: number }, signal?: AbortSignal) => {
    const params = new URLSearchParams(Object.entries(page).map(([key, value]) => [key, String(value)]));
    return request<ConversationMessages>(`/api/v1/messages/conversations/${encodeURIComponent(conversationID)}?${params}`, {signal});
  },
  markMessagesRead:(conversationID:string,through_message_id:string)=>post<{unread_count:number}>(`/api/v1/messages/conversations/${conversationID}/read`,{through_message_id}),
  sendMessage: (conversationID: string, body: string,requestID=crypto.randomUUID(),attachment:MessageAttachmentInput={}) =>
    post<Message>(
      `/api/v1/messages/conversations/${conversationID}`,
      { body,...attachment },
      { headers: { "Idempotency-Key": requestID } }
    ),
  assignment: (assignmentID: string, signal?: AbortSignal) => request<Assignment>(`/api/v1/assignments/${encodeURIComponent(assignmentID)}`, { signal }),
  createAssignment: (input: {
    sourceLessonID?: string;
    studentID: string;
    title: string;
    subject: string;
    topic: string;
    body: string;
    dueAt: string;
    maxScore: number;
    files?: File[];
  }) =>
    postAssignment("/api/v1/assignments", {
      source_lesson_id: input.sourceLessonID,
      student_id: input.studentID,
      title: input.title,
      subject: input.subject,
      topic: input.topic,
      body: input.body,
      due_at: input.dueAt,
      max_score: input.maxScore
    }, input.files),
  submitAssignment: (assignmentID: string, answer: string, expectedSubmissionRevision: number, files?: File[]) =>
    postAssignment(`/api/v1/assignments/${encodeURIComponent(assignmentID)}/submit`, { answer, expected_submission_revision: expectedSubmissionRevision }, files),
  gradeAssignment: (assignmentID: string, score: number, feedback: string, revision: boolean, expectedSubmissionRevision: number) =>
    post<Assignment>(`/api/v1/assignments/${assignmentID}/grade`, { score, feedback, revision, expected_submission_revision: expectedSubmissionRevision }),
  notifications: async (signal?:AbortSignal) => (await request<{ notifications: NotificationItem[] }>("/api/v1/notifications",{signal})).notifications ?? [],
  markNotificationRead: (notificationID: string) => post<{ status: string }>(`/api/v1/notifications/${notificationID}/read`, {}),
  markAllNotificationsRead: () => post<{ status: string }>("/api/v1/notifications/mark-all-read", {})
};
