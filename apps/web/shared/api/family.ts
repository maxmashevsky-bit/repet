import { ApiError, request } from "./client";
import type { CatalogPage } from "./catalog";
import type { AnalyticsStudent,AnalyticsMetric,AnalyticsTopic,AnalyticsDay,AnalyticsExam } from "./analytics";
export type GuardianLink={id:string;student_id:string;student_name:string;guardian_email:string;guardian_id:string|null;status:"awaiting_student"|"pending"|"active"|"revoked";created_at:string;expires_at:string;accepted_at:string|null;revoked_at:string|null};
export type GuardianNote={id:string;tutor_name:string;body:string;created_at:string};
export type FamilyLesson={id:string;title:string;tutor_name:string;starts_at:string;ends_at:string;status:"scheduled"|"cancelled"|"completed"};
export type FamilyAssignment={id:string;title:string;tutor_name:string;subject:string;topic:string;status:string;due_at:string;score:number|null;max_score:number};
export type FamilyEvent={id:string;kind:"lesson"|"assignment"|"submitted"|"graded"|"completed"|"reviewed"|"note";created_at:string;unread:boolean};
export type FamilyResult={id:string;lesson_title:string;prompt:string;status:"correct"|"incorrect"|"needs_review";attempts:number;created_at:string};
export type FamilyReport={student:AnalyticsStudent;from:string;to:string;generated_at:string;summary:AnalyticsMetric;topics:CatalogPage<AnalyticsTopic>;timeline:AnalyticsDay[];exams:CatalogPage<AnalyticsExam>;lessons:CatalogPage<FamilyLesson>;assignments:CatalogPage<FamilyAssignment>;notes:CatalogPage<GuardianNote>;events:CatalogPage<FamilyEvent>;results:CatalogPage<FamilyResult>;unread:number};
type FamilyHeader=Pick<FamilyReport,"student"|"from"|"to"|"generated_at"|"unread">;
export type FamilySection="next_lesson"|"header"|"overview"|"exams"|"lessons"|"assignments"|"notes"|"events"|"results";
export type FamilySectionReport=FamilyHeader & Partial<Omit<FamilyReport,keyof FamilyHeader>>;
export type FamilyQuery={from:string;to:string;topic_offset:number;exam_offset:number;lesson_offset:number;assignment_offset:number;note_offset:number;event_offset:number;result_offset:number};
export type Reconciliation = {expected_balance?: number; expected_unpaid?: number; status: FamilyPaymentDecision; received_kopecks: number; credited_lessons: number; decision_reason: string; settle_count: number};
export type BillingSettings = {self_payment: boolean; payment_instructions: string; billing_revision: number};
export type FamilyBillingAccount = BillingSettings & {
  remaining_kopecks: number; pending_kopecks: number; unpaid: number; debt_kopecks: number;
  history: {lesson_id:string; kind:"paid"|"free"|"awaiting"; at:string; amount_kopecks:number}[];

  relation_id: string; tutor_name: string; price_kopecks: number | null;
  credited_lessons: number; used_lessons: number; balance: number; started_at: string | null;
};
export type FamilyPaymentDecision = "confirmed" | "rejected";
export type FamilyPayment = {
  refund_requested?: boolean;
  declared_kopecks:number|null; received_kopecks:number|null; credited_lessons:number|null; decision_reason:string; settle_count:number;

  id: string; lessons: number; price_kopecks: number; status: "pending" | FamilyPaymentDecision;
  created_at: string; decided_at: string | null;
};
export type RefundRequest = {
  payment_id: string; student_name: string; payer_name: string; created_at: string;
  received_kopecks: number; resolution?: "returned" | "declined"; returned_kopecks?: number; resolved_at?: string;
};
export type PendingFamilyPayment = FamilyPayment & {relation_id: string; student_name: string; payer_name:string; unpaid:number; balance:number};
type FamilyPaymentInput = {
  declared_kopecks?: number;
  request_id: string; lessons: number; expected_price_kopecks: number; filename: string; receipt: string;
};
const post=(path:string,body:object={})=>request<unknown>(path,{method:"POST",body:JSON.stringify(body)});
const paymentsPath = "/api/v1/family/payments";
const relationPaymentsPath = (id: string) => `/api/v1/family/relations/${encodeURIComponent(id)}/payments`;

async function downloadReceipt(id: string, signal?: AbortSignal) {
  const response = await fetch(`${paymentsPath}/${encodeURIComponent(id)}/receipt`, {credentials: "include", cache: "no-store", signal});
  if (!response.ok) {
    const payload = await response.json().catch(() => null);
    const code = payload?.error?.code;
    throw new ApiError("Чек недоступен.", response.status, typeof code === "string" ? code : undefined);
  }
  return response.blob();
}

export const familyApi={
 links:(offset=0,signal?:AbortSignal)=>request<unknown>(`/api/v1/family/links?limit=20&offset=${offset}`,{signal}),
 invite:(guardian_email:string)=>post("/api/v1/family/invitations",{guardian_email,confirm_share:true}),
 requestGuardian:(studentID:string,guardian_email:string)=>post(`/api/v1/family/students/${encodeURIComponent(studentID)}/requests`,{guardian_email}),
 confirmGuardian:(id:string)=>post(`/api/v1/family/links/${encodeURIComponent(id)}/confirm`,{confirm_share:true}),
 preview:(token:string)=>post("/api/v1/family/invitations/preview",{token}),
 accept:(token:string)=>post("/api/v1/family/invitations/accept",{token}),
 revoke:(id:string)=>post(`/api/v1/family/links/${encodeURIComponent(id)}/revoke`),
 report:(studentID:string,query:FamilyQuery,signal?:AbortSignal,section?:FamilySection,focusID?:string)=>{
  const params=new URLSearchParams(Object.entries(query).map(([key,value])=>[key,String(value)]));
  if(section)params.set("section",section);
  if(focusID)params.set("focus_id",focusID);
  return request<unknown>(`/api/v1/family/children/${encodeURIComponent(studentID)}?${params}`,{signal});
 },
 read:(studentID:string)=>post(`/api/v1/family/children/${encodeURIComponent(studentID)}/read`),
 note:(input:{student_id:string;body:string;request_id:string})=>post("/api/v1/family/notes",input),
 notes:(studentID:string,offset=0,signal?:AbortSignal)=>request<unknown>(`/api/v1/family/students/${encodeURIComponent(studentID)}/notes?limit=20&offset=${offset}`,{signal}),
 withdraw:(id:string)=>post(`/api/v1/family/notes/${encodeURIComponent(id)}/withdraw`),
 confirmBillingAccess: (password: string) => post("/api/v1/family/billing/reauthenticate", {password}),
 billing: (studentID: string, signal?: AbortSignal) =>
   request<FamilyBillingAccount[]>(`/api/v1/family/students/${encodeURIComponent(studentID)}/billing`, {signal}),
 payments: (relationID: string, offset: number, signal?: AbortSignal) =>
   request<CatalogPage<FamilyPayment>>(`${relationPaymentsPath(relationID)}?offset=${offset}`, {signal}),
 pendingPayments: (offset: number, signal?: AbortSignal) =>
   request<CatalogPage<PendingFamilyPayment>>(`${paymentsPath}/pending?offset=${offset}`, {signal}),
 refundRequests: (offset: number, signal?: AbortSignal) =>
   request<CatalogPage<RefundRequest>>(`/api/v1/family/refund-requests?offset=${offset}`, {signal}),
 resolveRefund: (id: string, input: { decision: "returned" | "declined"; returned_kopecks: number; reason: string }) =>
   request<{ status: "resolved" }>(`${paymentsPath}/${encodeURIComponent(id)}/refund-resolution`, { method: "PUT", body: JSON.stringify(input) }),
 requestRefund: (id: string) => post(`${paymentsPath}/${encodeURIComponent(id)}/refund-request`),
 submitPayment: (relationID: string, input: FamilyPaymentInput) => post(relationPaymentsPath(relationID), input),
 downloadReceipt,
 setBillingSettings: (id: string, input: BillingSettings) =>
   request<{saved:boolean}>(`/api/v1/family/relations/${encodeURIComponent(id)}/billing`, {method:"PATCH",body:JSON.stringify(input)}),
 decidePayment: (id: string, input: Reconciliation) =>
   request<{status: FamilyPaymentDecision}>(`${paymentsPath}/${encodeURIComponent(id)}`, {method: "PATCH", body: JSON.stringify(input)})
};
