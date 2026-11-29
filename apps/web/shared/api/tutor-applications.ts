import { request } from "./client";

export const tutorApplicationGoals = {
  school: "Школьная программа",
  oge: "Подготовка к ОГЭ",
  ege: "Подготовка к ЕГЭ",
  other: "Другая цель",
};

export type TutorApplicationStatus = "new" | "contacted" | "booked";

export type TutorApplication = {
  id: string;
  name: string;
  contact: string;
  goal: keyof typeof tutorApplicationGoals;
  grade: string;
  note: string;
  status: TutorApplicationStatus;
  created_at: string;
};

export type TutorApplicationPage = {
  applications: TutorApplication[];
  new_count: number;
  next_offset: number | null;
  enabled: boolean;
};

export const tutorApplicationsApi = {
  list: (offset: number, signal: AbortSignal) =>
    request<TutorApplicationPage>(`/api/v1/tutor-applications?offset=${offset}`, { signal }),
  updateStatus: (id: string, status: TutorApplicationStatus) =>
    request<TutorApplication>(`/api/v1/tutor-applications/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify({ status }),
    }),
};
