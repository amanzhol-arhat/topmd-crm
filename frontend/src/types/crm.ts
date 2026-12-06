export type UserRole =
  | "clinic_operator"
  | "clinic_admin"
  | "topmd_team"
  | "topmd_support";

export interface UserProfile {
  id: string;
  organization_id: string;
  organization_name: string;
  email: string;
  full_name: string;
  role: UserRole;
  pii_masked: boolean;
}

export interface DependencyStatus {
  status: string;
  error?: string;
}

export interface HealthReport {
  status: string;
  source: string;
  timestamp: string;
  dependencies: Record<string, DependencyStatus>;
}

export type LeadStageId = "new" | "work" | "cb" | "done" | "nocall" | "ref";
export type LeadChannelId = "voice" | "wa" | "ig";
export type ChannelFilter = "all" | LeadChannelId;

export interface StageConfig {
  id: LeadStageId;
  label: string;
  shortLabel: string;
  color: string;
  softBg: string;
}

export const STAGES: readonly StageConfig[] = [
  {
    id: "new",
    label: "Новая",
    shortLabel: "Новая",
    color: "#2F80ED",
    softBg: "#EBF3FE",
  },
  {
    id: "work",
    label: "В работе",
    shortLabel: "В работе",
    color: "#C98A00",
    softBg: "#FDF5E1",
  },
  {
    id: "cb",
    label: "Перезвонить",
    shortLabel: "Перезвонить",
    color: "#8E5BD9",
    softBg: "#F3ECFC",
  },
  {
    id: "done",
    label: "Записан",
    shortLabel: "Записан",
    color: "#23955B",
    softBg: "#E6F5ED",
  },
  {
    id: "nocall",
    label: "Не дозвонились",
    shortLabel: "Не дозвон.",
    color: "#6B7884",
    softBg: "#EEF1F4",
  },
  {
    id: "ref",
    label: "Отказ",
    shortLabel: "Отказ",
    color: "#C9483B",
    softBg: "#FBECEB",
  },
] as const;

export const STAGE_BY_ID: Record<LeadStageId, StageConfig> = {
  new: STAGES[0],
  work: STAGES[1],
  cb: STAGES[2],
  done: STAGES[3],
  nocall: STAGES[4],
  ref: STAGES[5],
};

export interface ChannelConfig {
  id: LeadChannelId;
  label: string;
  bg: string;
  fg: string;
}

export const CHANNELS: Record<LeadChannelId, ChannelConfig> = {
  voice: {
    id: "voice",
    label: "Голос",
    bg: "#E3EEFB",
    fg: "#16539A",
  },
  wa: {
    id: "wa",
    label: "WhatsApp",
    bg: "#E2F4EA",
    fg: "#156B3B",
  },
  ig: {
    id: "ig",
    label: "Instagram",
    bg: "#FBE8F2",
    fg: "#9C2264",
  },
};

export const CHANNEL_FILTERS: readonly { id: ChannelFilter; label: string }[] = [
  { id: "all", label: "Все" },
  { id: "voice", label: "Голос" },
  { id: "wa", label: "WhatsApp" },
  { id: "ig", label: "Instagram" },
] as const;

export interface ContactDTO {
  id: string;
  organization_id: string;
  display_name: string;
  phone: string | null;
  ig_username: string | null;
  language: string;
  last_filial: string | null;
  pii_masked: boolean;
  created_at: string;
}

export interface LeadDTO {
  id: string;
  code: string;
  organization_id: string;
  project_id?: string;
  contact_id: string;
  channel: LeadChannelId;
  lead_type: string;
  status: LeadStageId;
  need: string;
  ai_summary: string;
  amount_kzt: number;
  assignee_id?: string;
  assignee_label: string;
  external_ref?: string | null;
  contact: ContactDTO;
  created_at: string;
  updated_at: string;
}

export interface LeadEventDTO {
  id: string;
  lead_id: string;
  actor_type: "bot" | "operator" | "system";
  actor_id?: string;
  kind: string;
  body: string;
  metadata?: Record<string, unknown>;
  created_at: string;
}

export interface LeadDetailDTO extends LeadDTO {
  timeline: LeadEventDTO[];
}

export interface CreateLeadResult extends LeadDetailDTO {
  deduplicated: boolean;
}

export interface LeadStatusAggregate {
  count: number;
  amount_kzt: number;
}

export interface LeadAggregates {
  total_count: number;
  in_work_count: number;
  in_work_amount_kzt: number;
  by_status: Record<LeadStageId, LeadStatusAggregate>;
}

export interface LeadListResponse {
  items: LeadDTO[];
  aggregates: LeadAggregates;
}

export interface CreateLeadPayload {
  display_name: string;
  phone?: string;
  ig_username?: string;
  channel: LeadChannelId;
  need: string;
  amount_kzt?: number;
  last_filial?: string;
  lead_type?: string;
  status?: LeadStageId;
  ai_summary?: string;
}

export interface UpdateLeadPayload {
  status?: LeadStageId;
  amount_kzt?: number;
  need?: string;
  ai_summary?: string;
  external_ref?: string;
}

export interface AuditLogDTO {
  id: string;
  organization_id: string;
  user_id: string;
  action: string;
  entity_type: string;
  entity_id: string;
  created_at: string;
}

export interface RevealContactResult {
  contact: ContactDTO;
  audit_log: AuditLogDTO;
  reason: string;
}

export type TaskScope = "clinic" | "internal";

export interface TaskDTO {
  id: string;
  organization_id: string;
  project_id?: string;
  project_name?: string;
  lead_id?: string;
  lead_code?: string;
  scope: "clinic" | "internal";
  title: string;
  assignee_id?: string;
  assignee_label: string;
  due_at?: string | null;
  is_done: boolean;
  created_at: string;
}

export interface BranchDTO {
  id: string;
  name: string;
  address?: string;
}

export interface DoctorDTO {
  id: string;
  name: string;
  specialty: string;
  branch_id: string;
  branch_name: string;
  price_kzt: number;
  duration_min: number;
}

export interface CatalogResponse {
  branches: BranchDTO[];
  doctors: DoctorDTO[];
  timezone: string;
  source: string;
}

export interface SlotDTO {
  start: string;
  end: string;
  datetime: string;
  available: boolean;
}

export interface SlotsResponse {
  doctor_id: string;
  doctor_name: string;
  branch_id?: string;
  branch_name?: string;
  date: string;
  timezone: string;
  slots: SlotDTO[];
}

export interface BookLeadPayload {
  doctor_id: string;
  branch_id?: string;
  date: string;
  time: string;
  comment?: string;
  amount_kzt?: number;
}

export interface BookResponseDTO {
  ok: boolean;
  appointmentId?: string;
  externalRef?: string;
  idempotencyKey?: string;
}

export interface BookLeadResult {
  lead: LeadDetailDTO;
  booking: BookResponseDTO;
  audit_log: AuditLogDTO;
}

export interface CancelBookingPayload {
  reason?: string;
  target_status?: Exclude<LeadStageId, "done">;
}

export interface CancelResponseDTO {
  ok: boolean;
  appointmentId?: string;
  status?: string;
  message?: string;
  errorCode?: string;
}

export interface CancelBookingResult {
  lead: LeadDetailDTO;
  cancellation: CancelResponseDTO;
  cancelled_external_ref: string;
  audit_log: AuditLogDTO;
}

export interface RescheduleBookingPayload extends BookLeadPayload {
  reason?: string;
}

export interface RescheduleBookingResult {
  lead: LeadDetailDTO;
  cancellation: CancelResponseDTO;
  booking: BookResponseDTO;
  previous_external_ref: string;
  audit_log: AuditLogDTO;
}

export type DialogState =
  | "bot"
  | "need_operator"
  | "night_callback"
  | "closed_by_bot"
  | "closed";

export type DialogStateFilter = "all" | DialogState;

export interface DialogStateConfig {
  id: DialogState;
  label: string;
  hot: boolean;
  bg: string;
  fg: string;
  border: string;
}

export const DIALOG_STATES: readonly DialogStateConfig[] = [
  {
    id: "need_operator",
    label: "Нужен оператор",
    hot: true,
    bg: "#FEECEC",
    fg: "#B42323",
    border: "#F5C2C2",
  },
  {
    id: "night_callback",
    label: "Ночной перезвон",
    hot: true,
    bg: "#FEF2F2",
    fg: "#B42323",
    border: "#FECACA",
  },
  {
    id: "bot",
    label: "Бот отвечает",
    hot: false,
    bg: "#EBF3FE",
    fg: "#16539A",
    border: "#BFDBFE",
  },
  {
    id: "closed_by_bot",
    label: "Закрыт ботом",
    hot: false,
    bg: "#E6F5ED",
    fg: "#156B3B",
    border: "#BBF7D0",
  },
  {
    id: "closed",
    label: "Закрыт",
    hot: false,
    bg: "#EEF1F4",
    fg: "#5A6876",
    border: "#DCE3EA",
  },
] as const;

export const DIALOG_STATE_BY_ID: Record<DialogState, DialogStateConfig> = {
  need_operator: DIALOG_STATES[0],
  night_callback: DIALOG_STATES[1],
  bot: DIALOG_STATES[2],
  closed_by_bot: DIALOG_STATES[3],
  closed: DIALOG_STATES[4],
};

export interface DialogDTO {
  id: string;
  organization_id: string;
  contact_id: string;
  lead_id?: string;
  lead_code?: string;
  lead_status?: LeadStageId | string;
  lead_need?: string;
  channel: LeadChannelId;
  external_chat_id: string;
  state: DialogState;
  last_message: string;
  last_message_at: string;
  contact: ContactDTO;
}

export interface DialogMessageDTO {
  id: string;
  dialog_id: string;
  sender_type: "patient" | "bot" | "operator";
  sender_id?: string;
  body: string;
  created_at: string;
}

export interface DialogCounts {
  total: number;
  bot: number;
  need_operator: number;
  night_callback: number;
  closed_by_bot: number;
  closed: number;
}

export interface DialogListResponse {
  items: DialogDTO[];
  counts: DialogCounts;
  need_operator_count: number;
}

export interface DialogMessagesResponse {
  dialog: DialogDTO;
  messages: DialogMessageDTO[];
}

export interface TakeoverDialogResult {
  dialog: DialogDTO;
  previous_state: DialogState;
  bot_paused: boolean;
  paused_at: string;
}

export interface SendDialogMessageResult {
  dialog: DialogDTO;
  message: DialogMessageDTO;
  external_message_id?: string;
}

export interface ReleaseDialogResult {
  dialog: DialogDTO;
  previous_state: DialogState;
  action: "bot" | "close";
  bot_paused: boolean;
}

export type NavSectionId =
  | "leads"
  | "dialogs"
  | "contacts"
  | "projects"
  | "tasks"
  | "analytics"
  | "automation"
  | "documents"
  | "kb";

export interface NavBadges {
  newLeads: number;
  needOperatorDialogs: number;
  overdueTasks: number;
}

export interface SystemNotification {
  id: string;
  level: "error" | "warning" | "info";
  title: string;
  detail?: string;
}

export type RealtimeEventType =
  | "lead.created"
  | "lead.updated"
  | "dialog.message"
  | "dialog.state_changed";

export interface LeadRealtimePayload {
  lead_id: string;
  code: string;
  channel: LeadChannelId;
  lead_type: string;
  status: LeadStageId;
  need: string;
  amount_kzt: number;
  assignee_label: string;
  deduplicated?: boolean;
  contact_name?: string;
  contact_phone?: string | null;
  contact_ig?: string | null;
  pii_masked?: boolean;
}

export interface DialogMessageRealtimePayload {
  dialog_id: string;
  lead_id?: string;
  lead_code?: string;
  channel: LeadChannelId;
  external_chat_id: string;
  state: string;
  message_id: string;
  sender_type: "patient" | "bot" | "operator";
  body: string;
  contact_name?: string;
  contact_phone?: string | null;
  contact_ig?: string | null;
  pii_masked?: boolean;
}

export interface DialogStateRealtimePayload {
  dialog_id: string;
  lead_id?: string;
  lead_code?: string;
  channel: LeadChannelId;
  external_chat_id: string;
  previous_state?: string;
  state: string;
  contact_name?: string;
  pii_masked?: boolean;
}

export type RealtimeEvent =
  | {
      id: string;
      type: "lead.created" | "lead.updated";
      organization_id: string;
      occurred_at: string;
      payload: LeadRealtimePayload;
    }
  | {
      id: string;
      type: "dialog.message";
      organization_id: string;
      occurred_at: string;
      payload: DialogMessageRealtimePayload;
    }
  | {
      id: string;
      type: "dialog.state_changed";
      organization_id: string;
      occurred_at: string;
      payload: DialogStateRealtimePayload;
    };

// --- CRM-9: Задачи, Проекты, Аналитика ---

export interface CreateTaskPayload {
  title: string;
  scope?: TaskScope;
  organization_id?: string;
  project_id?: string;
  lead_id?: string;
  assignee_id?: string;
  assignee_label?: string;
  due_at?: string;
}

export interface UpdateTaskPayload {
  title?: string;
  project_id?: string;
  assignee_id?: string;
  assignee_label?: string;
  due_at?: string | null;
  is_done?: boolean;
}

export type ProjectStateId = "prod" | "test" | "pilot" | "dev";
export type ProjectChannelId = LeadChannelId | "analytics" | "internal";

export interface ProjectDTO {
  id: string;
  organization_id: string;
  organization_name: string;
  name: string;
  channel: ProjectChannelId;
  state: ProjectStateId;
  tags: string[];
  current_status: string;
  next_step: string;
  leads_count: number;
  active_leads_count: number;
  open_tasks_count: number;
  created_at: string;
}

export interface CreateProjectPayload {
  organization_id: string;
  name: string;
  channel: ProjectChannelId;
  state?: ProjectStateId;
  tags?: string[];
  current_status?: string;
  next_step?: string;
}

export interface UpdateProjectPayload {
  name?: string;
  channel?: ProjectChannelId;
  state?: ProjectStateId;
  tags?: string[];
  current_status?: string;
  next_step?: string;
}

export const PROJECT_CHANNELS: readonly { id: ProjectChannelId; label: string }[] = [
  { id: "voice", label: "Голос" },
  { id: "wa", label: "WhatsApp" },
  { id: "ig", label: "Instagram" },
  { id: "analytics", label: "Аналитика" },
  { id: "internal", label: "Внутренний" },
] as const;

export const PROJECT_STATE_ORDER: readonly ProjectStateId[] = [
  "prod",
  "test",
  "pilot",
  "dev",
] as const;

export interface ProjectStateConfig {
  label: string;
  bg: string;
  fg: string;
}

/** Статус-бейджи проектов внедрения (цвета из прототипа `112.html`). */
export const PROJECT_STATES: Record<ProjectStateId, ProjectStateConfig> = {
  prod: { label: "Прод", bg: "#E2F4EA", fg: "#156B3B" },
  test: { label: "Тест", bg: "#FFF4D6", fg: "#6B4E00" },
  pilot: { label: "Пилот", bg: "#E3EEFB", fg: "#16539A" },
  dev: { label: "Разработка", bg: "#F0F3F7", fg: "#33414E" },
};

export interface AnalyticsBucket {
  key: string;
  label: string;
  count: number;
  amount_kzt: number;
}

export interface AnalyticsSummary {
  organization_ids: string[];
  total_leads: number;
  done_count: number;
  done_percent: number;
  night_callbacks: number;
  night_callbacks_waiting: number;
  in_work_count: number;
  in_work_amount_kzt: number;
  by_status: AnalyticsBucket[];
  by_channel: AnalyticsBucket[];
  generated_at: string;
}
