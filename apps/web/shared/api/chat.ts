import { request } from "./client";
import type { Assignment, ChatAttachment, ChatFile, Lesson } from "./types";

const base=(conversation:string)=>`/api/v1/messages/conversations/${encodeURIComponent(conversation)}`;
export type ChatAssignmentPreview={id:string;title:string;body:string;kind:"text"|"material"|"file"|"file";status:string;due_at:string};
export type ChatContext = {
  lesson?: Pick<Lesson, "id" | "title" | "starts_at" | "ends_at">;
  assignment?: Pick<Assignment, "id" | "kind" | "title" | "status" | "due_at">;
  files: ChatFile[];
  has_more: boolean;
  before_sequence?: number;
};

export const chatApi={
 context: (conversation: string, before?: number, signal?: AbortSignal) =>
   request<ChatContext>(base(conversation) + "/context" + (before ? "?before_sequence=" + before : ""), { signal }),
 upload:(conversation:string,filename:string,data:string,request_id:string)=>request<ChatFile>(base(conversation)+"/files",{method:"POST",body:JSON.stringify({filename,data,request_id})}),
 remove:(conversation:string,id:string)=>request<{status:string}>(`${base(conversation)}/files/${encodeURIComponent(id)}`,{method:"DELETE"}),
 download:(conversation:string,id:string)=>`${base(conversation)}/files/${encodeURIComponent(id)}`,
 references:(conversation:string,kind:"assignment"|"lesson",q:string,offset:number,signal?:AbortSignal)=>request<{items:ChatAttachment[]}>(`${base(conversation)}/references?${new URLSearchParams({kind,q,offset:String(offset)})}`,{signal}),
 assignment:(conversation:string,id:string,signal?:AbortSignal)=>request<ChatAssignmentPreview>(`${base(conversation)}/assignments/${encodeURIComponent(id)}`,{signal})
};
