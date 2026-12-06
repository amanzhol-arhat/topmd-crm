export type UserRole =
  | "clinic_operator"
  | "clinic_admin"
  | "topmd_team"
  | "topmd_support";

export interface OrganizationSummary {
  id: string;
  name: string;
}

export interface PageMeta {
  limit: number;
  offset: number;
  total: number;
  has_more: boolean;
}

export interface UserProfile {
  id: string;
  organization_id: string;
  organization_name: string;
  email: string;
  full_name: string;
  role: UserRole;
  pii_masked: boolean;
  must_change_password?: boolean;
  accessible_organizations?: OrganizationSummary[];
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
    color: "var(--color-stage-new)",
    softBg: "var(--color-stage-new-soft)",
  },
  {
    id: "work",
    label: "В работе",
    shortLabel: "В работе",
    color: "var(--color-stage-work)",
    softBg: "var(--color-stage-work-soft)",
  },
  {
    id: "cb",
    label: "Перезвонить",
    shortLabel: "Перезвонить",
    color: "var(--color-stage-cb)",
    softBg: "var(--color-stage-cb-soft)",
  },
  {
    id: "done",
    label: "Записан",
    shortLabel: "Записан",
    color: "var(--color-stage-done)",
    softBg: "var(--color-stage-done-soft)",
  },
  {
    id: "nocall",
    label: "Не дозвонились",
    shortLabel: "Не дозвон.",
    color: "var(--color-stage-nocall)",
    softBg: "var(--color-stage-nocall-soft)",
  },
  {
    id: "ref",
    label: "Отказ",
    shortLabel: "Отказ",
    color: "var(--color-stage-ref)",
    softBg: "var(--color-stage-ref-soft)",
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
    bg: "var(--color-ch-voice-bg)",
    fg: "var(--color-ch-voice-fg)",
  },
  wa: {
    id: "wa",
    label: "WhatsApp",
    bg: "var(--color-ch-wa-bg)",
    fg: "var(--color-ch-wa-fg)",
  },
  ig: {
    id: "ig",
    label: "Instagram",
    bg: "var(--color-ch-ig-bg)",
    fg: "var(--color-ch-ig-fg)",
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

/** Row of the «Контакты» list (GET /api/contacts). */
export interface ContactListItemDTO extends ContactDTO {
  leads_count: number;
  last_lead_at: string | null;
}

export interface ContactDialogDTO {
  id: string;
  lead_id?: string;
  lead_code?: string;
  channel: LeadChannelId;
  state: DialogState;
  last_message: string;
  last_message_at: string;
}

export type ContactBookingAction =
  | "lead.book_1c"
  | "lead.cancel_1c"
  | "lead.reschedule_1c";

export interface ContactBookingDTO {
  id: string;
  lead_id: string;
  lead_code: string;
  action: ContactBookingAction | string;
  kind: string;
  body: string;
  external_ref?: string;
  previous_external_ref?: string;
  doctor_name?: string;
  branch_name?: string;
  date?: string;
  time?: string;
  reason?: string;
  created_at: string;
}

export type ContactField =
  | "display_name"
  | "phone"
  | "ig_username"
  | "language"
  | "last_filial";

export interface ContactFieldChange {
  field: ContactField | string;
  from: string | null;
  to: string | null;
  /** true for topmd_support: values of PII fields are hidden. */
  masked?: boolean;
}

export interface ContactHistoryEventDTO {
  id: string;
  kind: string;
  actor_id?: string;
  actor_name: string;
  changes: ContactFieldChange[];
  created_at: string;
}

/** Patient card (GET/PATCH /api/contacts/{id}). */
export interface ContactDetailDTO extends ContactDTO {
  leads: LeadDTO[];
  dialogs: ContactDialogDTO[];
  bookings: ContactBookingDTO[];
  history: ContactHistoryEventDTO[];
}

/** PATCH /api/contacts/{id}: omitted fields stay as is, "" clears phone / Instagram / filial. */
export interface UpdateContactPayload {
  display_name?: string;
  phone?: string;
  ig_username?: string;
  language?: string;
  last_filial?: string;
}

export const CONTACT_LANGUAGES: readonly { id: string; label: string }[] = [
  { id: "ru", label: "Русский" },
  { id: "kk", label: "Қазақша" },
  { id: "en", label: "English" },
] as const;

export const CONTACT_FIELD_LABELS: Record<ContactField, string> = {
  display_name: "Имя",
  phone: "Телефон",
  ig_username: "Instagram",
  language: "Язык",
  last_filial: "Филиал",
};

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
  /** CRM-19: callback time while the lead is in «Перезвонить». */
  callback_at?: string | null;
  /** CRM-19: why the lead was refused (only in «Отказ»). */
  refusal_reason?: RefusalReason | null;
  contact: ContactDTO;
  created_at: string;
  updated_at: string;
}

export interface LeadEventDTO {
  id: string;
  lead_id: string;
  actor_type: "bot" | "operator" | "system";
  actor_id?: string;
  /** CRM-19: staff member who made the change (empty for bot/system). */
  actor_name?: string;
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
  page?: PageMeta;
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
  /** "" removes the responsible employee. */
  assignee_id?: string;
  /** Only with status «ref»; "" clears the reason. */
  refusal_reason?: RefusalReason | "";
}

export type RefusalReason = "spam" | "duplicate" | "changed_mind" | "other";

export const REFUSAL_REASONS: readonly { id: RefusalReason; label: string }[] = [
  { id: "changed_mind", label: "Передумал" },
  { id: "spam", label: "Спам" },
  { id: "duplicate", label: "Дубль" },
  { id: "other", label: "Другое" },
] as const;

export const REFUSAL_REASON_LABELS: Record<RefusalReason, string> = {
  changed_mind: "Передумал",
  spam: "Спам",
  duplicate: "Дубль",
  other: "Другое",
};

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

export interface TaskCounts {
  total: number;
  open: number;
  done: number;
  my_open: number;
  overdue: number;
}

export interface TaskListResponse {
  items: TaskDTO[];
  counts?: TaskCounts;
  overdue_count?: number;
  page?: PageMeta;
}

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
    bg: "var(--color-dlg-need-bg)",
    fg: "var(--color-dlg-need-fg)",
    border: "var(--color-dlg-need-border)",
  },
  {
    id: "night_callback",
    label: "Ночной перезвон",
    hot: true,
    bg: "var(--color-dlg-night-bg)",
    fg: "var(--color-dlg-night-fg)",
    border: "var(--color-dlg-night-border)",
  },
  {
    id: "bot",
    label: "Бот отвечает",
    hot: false,
    bg: "var(--color-dlg-bot-bg)",
    fg: "var(--color-dlg-bot-fg)",
    border: "var(--color-dlg-bot-border)",
  },
  {
    id: "closed_by_bot",
    label: "Закрыт ботом",
    hot: false,
    bg: "var(--color-dlg-closed-bot-bg)",
    fg: "var(--color-dlg-closed-bot-fg)",
    border: "var(--color-dlg-closed-bot-border)",
  },
  {
    id: "closed",
    label: "Закрыт",
    hot: false,
    bg: "var(--color-dlg-closed-bg)",
    fg: "var(--color-dlg-closed-fg)",
    border: "var(--color-dlg-closed-border)",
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
  /** CRM-19: operator's name for operator messages. */
  sender_name?: string;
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
  page?: PageMeta;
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
  | "staff"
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

/** Статус-бейджи проектов внедрения (значения управляются токенами в `index.css`). */
export const PROJECT_STATES: Record<ProjectStateId, ProjectStateConfig> = {
  prod: {
    label: "Прод",
    bg: "var(--color-proj-prod-bg)",
    fg: "var(--color-proj-prod-fg)",
  },
  test: {
    label: "Тест",
    bg: "var(--color-proj-test-bg)",
    fg: "var(--color-proj-test-fg)",
  },
  pilot: {
    label: "Пилот",
    bg: "var(--color-proj-pilot-bg)",
    fg: "var(--color-proj-pilot-fg)",
  },
  dev: {
    label: "Разработка",
    bg: "var(--color-proj-dev-bg)",
    fg: "var(--color-proj-dev-fg)",
  },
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

// --- CRM-18: Сотрудники и пароли ---

export type ClinicStaffRole = "clinic_operator" | "clinic_admin";
export type StaffProvisionMode = "temporary_password" | "invite_link";
export type ResetPasswordMode = "temporary_password" | "reset_link";

export interface StaffUserDTO {
  id: string;
  organization_id: string;
  email: string;
  full_name: string;
  role: UserRole;
  is_active: boolean;
  must_change_password: boolean;
  password_updated_at?: string | null;
  created_at: string;
}

export interface CreateStaffPayload {
  full_name: string;
  email: string;
  role: ClinicStaffRole;
  mode: StaffProvisionMode;
  password?: string;
}

export interface CreateStaffResult {
  user: StaffUserDTO;
  mode: StaffProvisionMode;
  temporary_password?: string;
  action_link_path?: string;
  action_token_expires_at?: string;
}

export interface UpdateStaffPayload {
  full_name?: string;
  role?: ClinicStaffRole;
  is_active?: boolean;
}

export interface ResetStaffPasswordPayload {
  mode: ResetPasswordMode;
  password?: string;
}

export interface ResetStaffPasswordResult {
  user: StaffUserDTO;
  mode: ResetPasswordMode;
  temporary_password?: string;
  action_link_path?: string;
  action_token_expires_at?: string;
}

export interface ActionTokenInfo {
  purpose: "invite" | "reset_password";
  email: string;
  full_name: string;
  organization_name: string;
  expires_at: string;
}
