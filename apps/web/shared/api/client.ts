import { internalReturnTo } from "../lib/auth-navigation";
import type { CatalogPage } from "./catalog";
import type { Assignment, Conversation, Dashboard, Lesson, Message, MessageAttachmentInput, NotificationItem, User } from "./types";

const API_BASE = "";

type JsonBody = Record<string, unknown>;

export type AccountSession = {id: string; created_at: string; expires_at: string; current: boolean};

export class ApiError extends Error {
  constructor(message: string, public readonly status: number, public readonly code?: string, public readonly retryAt?: number) {
    super(message);
    this.name = "ApiError";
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

export async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  let response: Response;
  try {
    response = await fetch(`${API_BASE}${path}`, {
      ...init,
      credentials: "include",
      headers: {
        "Content-Type": "application/json",
        ...(init.headers ?? {})
      },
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
    const message = code === "email_unverified" ? "Подтвердите электронную почту, чтобы открыть кабинет." :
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

export const authApi = {
  register(input: { displayName: string; email: string; password: string; acceptTerms: boolean }) {
    return post<{ user: User; verification_email_sent: boolean }>("/api/v1/auth/register", {
      display_name: input.displayName,
      email: input.email,
      password: input.password,
      accept_terms: input.acceptTerms
    });
  },
  acceptTutorInvitation(token: string) {
    return post<{ user: User }>("/api/v1/auth/tutor-invitations/accept", { token });
  },
  login(input: { email: string; password: string }) {
    return post<{ user: User }>("/api/v1/auth/login", input);
  },
  logout() {
    return post<{ status: string }>("/api/v1/auth/logout", {});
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
  requestDeletion: () => post<{requested_at: string}>("/api/v1/account/deletion-request", {confirm: true}),
  safeReturnTo: internalReturnTo
};

export const productApi = {
  me: () => request<User>("/api/v1/me"),
  dashboard: async (): Promise<Dashboard> => {
    const dashboard = await request<Dashboard>("/api/v1/dashboard");
    return {
      ...dashboard,
      relations: dashboard.relations ?? [],
      lessons: dashboard.lessons ?? [],
      assignments: dashboard.assignments ?? [],
      conversations: dashboard.conversations ?? [],
      notifications: dashboard.notifications ?? []
    };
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
  createLesson: (input: { relationID: string; title: string; startsAt: string; endsAt: string }) =>
    post<Lesson>("/api/v1/lessons", {
      relation_id: input.relationID,
      title: input.title,
      starts_at: input.startsAt,
      ends_at: input.endsAt
    }),
  conversations: async (signal?:AbortSignal) => (await request<{ conversations: Conversation[] }>("/api/v1/messages/conversations",{signal})).conversations ?? [],
  messages: async (conversationID: string, offset = 0,signal?:AbortSignal) =>
    (await request<{ messages: Message[] }>(`/api/v1/messages/conversations/${conversationID}?offset=${offset}`,{signal})).messages ?? [],
  markMessagesRead:(conversationID:string,through_message_id:string)=>post<{unread_count:number}>(`/api/v1/messages/conversations/${conversationID}/read`,{through_message_id}),
  sendMessage: (conversationID: string, body: string,requestID=crypto.randomUUID(),attachment:MessageAttachmentInput={}) =>
    post<Message>(
      `/api/v1/messages/conversations/${conversationID}`,
      { body,...attachment },
      { headers: { "Idempotency-Key": requestID } }
    ),
  assignments: async () => (await request<{ assignments: Assignment[] }>("/api/v1/assignments")).assignments ?? [],
  assignment: (assignmentID: string) => request<Assignment>(`/api/v1/assignments/${encodeURIComponent(assignmentID)}`),
  createAssignment: (input: {
    studentID: string;
    title: string;
    subject: string;
    topic: string;
    body: string;
    dueAt: string;
    maxScore: number;
  }) =>
    post<Assignment>("/api/v1/assignments", {
      student_id: input.studentID,
      title: input.title,
      subject: input.subject,
      topic: input.topic,
      body: input.body,
      due_at: input.dueAt,
      max_score: input.maxScore
    }),
  submitAssignment: (assignmentID: string, answer: string, expectedSubmissionRevision: number) =>
    post<Assignment>(`/api/v1/assignments/${assignmentID}/submit`, { answer, expected_submission_revision: expectedSubmissionRevision }),
  gradeAssignment: (assignmentID: string, score: number, feedback: string, revision: boolean, expectedSubmissionRevision: number) =>
    post<Assignment>(`/api/v1/assignments/${assignmentID}/grade`, { score, feedback, revision, expected_submission_revision: expectedSubmissionRevision }),
  notifications: async (signal?:AbortSignal) => (await request<{ notifications: NotificationItem[] }>("/api/v1/notifications",{signal})).notifications ?? [],
  markNotificationRead: (notificationID: string) => post<{ status: string }>(`/api/v1/notifications/${notificationID}/read`, {}),
  markAllNotificationsRead: () => post<{ status: string }>("/api/v1/notifications/mark-all-read", {})
};
