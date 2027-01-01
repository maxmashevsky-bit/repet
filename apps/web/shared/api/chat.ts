import { request } from "./client";
import type { Assignment, ChatAttachment, ChatFile, Conversation, ConversationMessages, Lesson, MessageQuote } from "./types";

const base=(conversation:string)=>`/api/v1/messages/conversations/${encodeURIComponent(conversation)}`;
export type ChatAssignmentPreview={id:string;title:string;body:string;kind:"text"|"material"|"file"|"file";status:string;due_at:string};
export type GuardianChatContact = {
  id: string;
  guardian_name: string;
  student_name: string;
  tutor_name: string;
  tutor_id: string;
};

export type ChatContext = {
  lesson?: Pick<Lesson, "id" | "title" | "starts_at" | "ends_at">;
  assignment?: Pick<Assignment, "id" | "kind" | "title" | "status" | "due_at">;
  files: ChatFile[];
  has_more: boolean;
  before_sequence?: number;
};

export type MessagesPageData = {
  conversations: Conversation[];
  next_cursor?: string;
  selected?: Conversation;
  thread?: ConversationMessages;
  context?: ChatContext;
  context_unavailable?: boolean;
};

export const chatApi={
 page: (query: URLSearchParams, signal?: AbortSignal) =>
   request<MessagesPageData>(`/api/v1/pages/messages?${query}`, { signal }),
 guardianContacts: (signal?: AbortSignal) =>
   request<{ contacts: GuardianChatContact[] }>("/api/v1/messages/guardian-contacts", { signal }),
 searchGuardianContacts: (q: string, cursor: string | undefined, signal?: AbortSignal) =>
   request<{ contacts: GuardianChatContact[]; next_cursor?: string }>(
     `/api/v1/messages/guardian-contacts?${new URLSearchParams(cursor ? { q, cursor } : { q })}`, { signal }),
 startGuardianChat: (grant: string, signal?: AbortSignal) =>
   request<{ id: string }>("/api/v1/messages/guardian-contacts/" + encodeURIComponent(grant), { method: "POST", signal }),
 search: (conversation: string, text: string, before?: number, signal?: AbortSignal) =>
   request<{ messages: MessageQuote[]; before_sequence?: number }>(base(conversation) + "/search", {
     method: "POST", body: JSON.stringify({ text, before_sequence: before }), signal,
   }),
 mute: (conversation: string, muted: boolean) => request<{ muted: boolean }>(base(conversation) + "/preferences", {
   method: "PATCH", body: JSON.stringify({ muted }),
 }),
 context: (conversation: string, before?: number, signal?: AbortSignal) =>
   request<ChatContext>(base(conversation) + "/context" + (before ? "?before_sequence=" + before : ""), { signal }),
 upload:(conversation:string,filename:string,data:string,request_id:string,signal?:AbortSignal)=>request<ChatFile>(base(conversation)+"/files",{method:"POST",signal,body:JSON.stringify({filename,data,request_id})}),
 remove:(conversation:string,id:string)=>request<{status:string}>(`${base(conversation)}/files/${encodeURIComponent(id)}`,{method:"DELETE"}),
 download:(conversation:string,id:string)=>`${base(conversation)}/files/${encodeURIComponent(id)}`,
 references:(conversation:string,kind:"assignment"|"lesson",q:string,offset:number,signal?:AbortSignal)=>request<{items:ChatAttachment[]}>(`${base(conversation)}/references?${new URLSearchParams({kind,q,offset:String(offset)})}`,{signal}),
 assignment:(conversation:string,id:string,signal?:AbortSignal)=>request<ChatAssignmentPreview>(`${base(conversation)}/assignments/${encodeURIComponent(id)}`,{signal})
};
