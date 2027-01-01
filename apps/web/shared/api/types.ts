export type Role = "tutor" | "student" | "admin";

export type User = {
  id: string;
  organization_id: string;
  email: string;
  display_name: string;
  role: Role;
  timezone: string;
  locale: string;
  created_at: string;
  email_verified?: boolean;
  email_verification_required?: boolean;
  mfa_available?: boolean;
  mfa_enabled?: boolean;
  mfa_setup_required?: boolean;
};

export type Relation = {
  id: string;
  tutor_id: string;
  student_id: string;
  status: string;
  created_at: string;
};

export type Lesson = {
  id: string;
  relation_id: string;
  tutor_id: string;
  student_id: string;
  title: string;
  starts_at: string;
  ends_at: string;
  status: string;
  created_at: string;
};

export type Conversation = {
  guardian_grant_id?: string;
  guardian_id?: string;
  guardian_name?: string;
  relation_id?: string;
  id: string;
  tutor_id: string;
  tutor_name: string;
  student_id: string;
  student_name: string;
  last_message: string;
  last_message_at?: string;
  muted?: boolean;
  unread_count?: number;
  created_at: string;
};

export type MessageQuote = { id: string; sequence: number; author_id: string; body: string };

export type Message = {
  reply?: MessageQuote;
  attachment?: ChatAttachment;
  id: string;
  conversation_id: string;
  sequence?: number;
  author_id: string;
  body: string;
  created_at: string;
};

export type MessageReferenceUpdate = { id: string; attachment: ChatAttachment };
export type ConversationMessages = { messages: Message[]; peer_read_sequence?: number; references?: MessageReferenceUpdate[] };
export type ChatUpdates = {
  list_version: string;
  conversations?: Conversation[];
  thread?: ConversationMessages;
  notification_summary: NotificationSummary;
};

export type ChatFile = { id:string;filename:string;content_type:string;size_bytes:number };
export type ChatAttachment = { kind:"file"|"assignment"|"lesson";id?:string;title?:string;available:boolean;homework_attempt?:number;file?:ChatFile };
export type MessageAttachmentInput = { file_id?:string;assignment_id?:string;lesson_id?:string;reply_to_id?:string };

export type AssignmentFile = {
  id: string;
  filename: string;
  content_type: "application/pdf" | "image/jpeg" | "image/png";
  size: number;
  sha256: string;
  source_sha256?: string;
  purpose: "condition" | "submission";
};

export type Assignment = {
  files?: AssignmentFile[];
  html?: {lesson_id:string;version_id:string};
  kind: "text" | "material" | "file";
  material?: {
    lesson_id:string; version_id:string; exercise_ids:string[];
    calendar_lesson_id:string|null; repeat_of:string|null; mode:"practice"|"exam";
    attempt:import("./learning").LearningAttempt|null;
  };
  id: string;
  tutor_id: string;
  student_id: string;
  student_name: string;
  title: string;
  subject: string;
  topic: string;
  body: string;
  status: "draft" | "assigned" | "submitted" | "revision" | "done" | "overdue" | "archived";
  due_at: string;
  max_score: number;
  score?: number;
  feedback: string;
  answer: string;
  submission_revision: number;
  read_only?: boolean;
  created_at: string;
};

export type NotificationItem = {
  id: string;
  title: string;
  body: string;
  href: string;
  read_at?: string;
  created_at: string;
};

export type NotificationSummary = { unread: number; version: string };

export type WorkspaceUpdates = {
  user: User;
  notification_summary: NotificationSummary;
  roster_version?: string;
  relations?: Relation[];
  conversations?: Conversation[];
};

export type AssignmentCard = Pick<Assignment, "id" | "kind" | "title" | "student_name" | "topic" | "status" | "due_at" | "submission_revision"> & {
  has_html?: boolean;
};

type DashboardAssignment = Pick<Assignment, "id" | "title" | "status" | "due_at"> &
  Partial<Pick<Assignment, "student_name" | "topic" | "max_score" | "score">> & { started?: boolean };

export type DashboardAssignments = {
  open?: DashboardAssignment;
  checked?: DashboardAssignment;
  review: DashboardAssignment[];
  review_total: number;
};

export type Dashboard = {
  user: User;
  relations: Relation[];
  lessons: Lesson[];
  assignments: Assignment[];
  assignment_summary: DashboardAssignments;
  conversations: Conversation[];
  notifications: NotificationSummary;
};

export type WorkspaceSection = Exclude<keyof Dashboard, "user">;
