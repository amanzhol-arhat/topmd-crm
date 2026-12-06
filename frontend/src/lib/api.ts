import type {
  ActionTokenInfo,
  AnalyticsSummary,
  BookLeadPayload,
  BookLeadResult,
  CancelBookingPayload,
  CancelBookingResult,
  CatalogResponse,
  ChannelFilter,
  ContactDetailDTO,
  ContactListItemDTO,
  CreateLeadPayload,
  CreateLeadResult,
  CreateProjectPayload,
  CreateStaffPayload,
  CreateStaffResult,
  CreateTaskPayload,
  DialogListResponse,
  DialogMessagesResponse,
  DialogStateFilter,
  HealthReport,
  LeadDetailDTO,
  LeadListResponse,
  LeadStageId,
  ProjectDTO,
  ReleaseDialogResult,
  RescheduleBookingPayload,
  RescheduleBookingResult,
  ResetStaffPasswordPayload,
  ResetStaffPasswordResult,
  RevealContactResult,
  SendDialogMessageResult,
  SlotsResponse,
  StaffUserDTO,
  TakeoverDialogResult,
  TaskDTO,
  TaskListResponse,
  UpdateContactPayload,
  UpdateLeadPayload,
  UpdateProjectPayload,
  UpdateStaffPayload,
  UpdateTaskPayload,
  UserProfile,
} from "@/types/crm";

export class ApiError extends Error {
  readonly status: number;
  readonly code?: string;
  readonly warming?: boolean;
  readonly retryAllowed?: boolean;
  readonly previousCancelled?: boolean;
  readonly cancelledExternalRef?: string;
  /** Field rejected by validation (e.g. `phone` for PATCH /api/contacts/{id}). */
  readonly field?: string;
  /** Raw server error string kept only for diagnostics when localized for the user. */
  readonly rawDetail?: string;

  constructor(
    message: string,
    status: number,
    options?: {
      code?: string;
      warming?: boolean;
      retryAllowed?: boolean;
      previousCancelled?: boolean;
      cancelledExternalRef?: string;
      field?: string;
      rawDetail?: string;
    },
  ) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = options?.code;
    this.warming = options?.warming;
    this.retryAllowed = options?.retryAllowed;
    this.previousCancelled = options?.previousCancelled;
    this.cancelledExternalRef = options?.cancelledExternalRef;
    this.field = options?.field;
    this.rawDetail = options?.rawDetail;
  }
}

interface RawErrorPayload {
  error?: string;
  code?: string;
  warming?: boolean;
  retry_allowed?: boolean;
  previous_cancelled?: boolean;
  cancelled_external_ref?: string;
  field?: string;
}

type UnauthorizedHandler = () => void;
let unauthorizedHandler: UnauthorizedHandler | null = null;

/** Registers a callback invoked when a protected API request receives HTTP 401. */
export function setUnauthorizedHandler(
  handler: UnauthorizedHandler | null,
): void {
  unauthorizedHandler = handler;
}

const PUBLIC_AUTH_PATHS = new Set([
  "/api/auth/login",
  "/api/auth/logout",
  "/api/auth/me",
  "/api/auth/action-token",
  "/api/auth/setup-password",
]);

const CYRILLIC_RE = /[А-Яа-яЁёӘәІіҢңҒғҮүҰұҚқӨөҺһ]/;

const ERROR_CODE_MESSAGES_RU: Record<string, string> = {
  unauthorized: "Требуется авторизация",
  forbidden: "Недостаточно прав для выполнения действия",
  support_access_disabled: "Доступ поддержки для этой клиники отключён",
  not_found: "Запись не найдена или недоступна",
  bad_request: "Некорректные данные запроса",
  validation_error: "Проверьте заполнение полей запроса",
  invalid_callback_at: "Укажите корректную дату и время перезвона",
  dialog_already_linked: "У этого диалога уже есть связанная заявка",
  dialog_closed: "Диалог закрыт. Нажмите «Открыть снова», чтобы продолжить переписку.",
  contact_conflict: "Пациент с таким телефоном или Instagram уже есть в базе клиники",
  already_booked: "У заявки уже есть активная запись в 1С. Сначала отмените или перенесите её.",
  no_active_booking: "У заявки нет активной записи в 1С",
  not_configured: "Интеграция не подключена для этой клиники",
  booking_rejected: "1С отклонила запись — выберите другое время или проверьте данные",
  warming: "Справочник 1С прогревается — повторите запрос через несколько секунд",
  book_timeout_uncertain:
    "Таймаут при записи в 1С: статус записи неопределён, проверьте расписание перед повтором",
  upstream_transport_error: "Внешний сервис интеграции временно недоступен",
  email_exists: "Сотрудник с таким email уже существует",
  user_inactive: "Учётная запись сотрудника отключена",
  cannot_deactivate_self: "Нельзя отключить собственную учётную запись",
  cannot_demote_self: "Нельзя понизить собственную роль администратора",
  last_active_admin: "В клинике должен остаться хотя бы один активный администратор",
  invalid_current_password: "Неверный текущий пароль",
  password_too_short: "Новый пароль должен содержать не менее 8 символов",
  password_unchanged: "Новый пароль должен отличаться от текущего",
  token_invalid_or_expired: "Ссылка недействительна или срок её действия истёк",
  conflict: "Конфликт данных — обновите страницу и повторите попытку",
  internal_error: "Внутренняя ошибка сервера — попробуйте позже",
};

const RAW_ENGLISH_MESSAGES_RU: Record<string, string> = {
  unauthorized: "Требуется авторизация",
  forbidden: "Недостаточно прав для выполнения действия",
  "not found": "Запись не найдена или недоступна",
  "bad request": "Некорректные данные запроса",
  "internal server error": "Внутренняя ошибка сервера — попробуйте позже",
  conflict: "Конфликт данных — обновите страницу и повторите попытку",
  "support access is disabled for this organization":
    "Доступ поддержки для этой клиники отключён",
  "dialog already has a lead": "У этого диалога уже есть связанная заявка",
  "callback_at must be an RFC 3339 timestamp":
    "Укажите корректную дату и время перезвона",
  "1c integration is not configured for this clinic":
    "Интеграция с 1С не подключена для этой клиники",
  "booking rejected by 1c":
    "1С отклонила запись — выберите другое время или проверьте данные",
  "1c cache is warming up":
    "Справочник 1С прогревается — повторите запрос через несколько секунд",
  "booking timeout: outcome uncertain, do not retry automatically":
    "Таймаут при записи в 1С: статус записи неопределён, проверьте расписание перед повтором",
  "1c middlelayer unavailable": "Прослойка 1С временно недоступна",
  "auth service unavailable": "Сервис авторизации временно недоступен",
  "user service unavailable": "Сервис сотрудников временно недоступен",
  "realtime service unavailable": "Сервис обновлений временно недоступен",
};

function statusFallbackMessageRu(status: number): string {
  switch (status) {
    case 400:
      return "Некорректные данные запроса";
    case 401:
      return "Требуется авторизация";
    case 403:
      return "Недостаточно прав для выполнения действия";
    case 404:
      return "Запись не найдена или недоступна";
    case 409:
      return "Конфликт данных — обновите страницу и повторите попытку";
    case 410:
      return "Ссылка недействительна или устарела";
    case 429:
      return "Слишком много запросов — подождите немного";
    case 501:
      return "Интеграция не подключена для этой клиники";
    case 502:
    case 503:
    case 504:
      return "Сервис временно недоступен — попробуйте позже";
    default:
      return status >= 500
        ? "Внутренняя ошибка сервера — попробуйте позже"
        : `Не удалось выполнить запрос (код ${status})`;
  }
}

/**
 * CRM-23: translates technical/English server error payloads into Russian user-facing text.
 * Russian domain messages from the backend are preserved verbatim.
 */
export function localizeApiErrorMessage(
  status: number,
  errPayload: RawErrorPayload,
): string {
  const raw = errPayload.error?.trim() ?? "";
  if (raw && CYRILLIC_RE.test(raw)) {
    return raw;
  }
  if (raw) {
    const exactMatch = RAW_ENGLISH_MESSAGES_RU[raw.toLowerCase()];
    if (exactMatch) {
      return exactMatch;
    }
  }
  if (errPayload.code) {
    const byCode = ERROR_CODE_MESSAGES_RU[errPayload.code];
    if (byCode) {
      return byCode;
    }
  }
  return statusFallbackMessageRu(status);
}

async function requestJSON<T>(
  url: string,
  init: RequestInit = {},
): Promise<T> {
  const headers = new Headers(init.headers);
  if (init.body !== undefined && !headers.has("Content-Type")) {
    headers.set("Content-Type", "application/json");
  }

  let res: Response;
  try {
    res = await fetch(url, {
      credentials: "include",
      ...init,
      headers,
    });
  } catch (err) {
    throw new ApiError(
      "Не удалось подключиться к серверу. Проверьте соединение.",
      0,
      {
        code: "network_error",
        rawDetail: err instanceof Error ? err.message : String(err),
      },
    );
  }

  let payload: unknown = null;
  const text = await res.text();
  if (text) {
    try {
      payload = JSON.parse(text);
    } catch {
      payload = null;
    }
  }

  if (!res.ok) {
    const pathname = url.split("?")[0];
    if (res.status === 401 && !PUBLIC_AUTH_PATHS.has(pathname)) {
      unauthorizedHandler?.();
    }
    const errPayload = (payload ?? {}) as RawErrorPayload;
    const message = localizeApiErrorMessage(res.status, errPayload);
    const rawTrimmed = errPayload.error?.trim();
    throw new ApiError(message, res.status, {
      code: errPayload.code,
      warming: errPayload.warming,
      retryAllowed: errPayload.retry_allowed,
      previousCancelled: errPayload.previous_cancelled,
      cancelledExternalRef: errPayload.cancelled_external_ref,
      field: errPayload.field,
      rawDetail: rawTrimmed && rawTrimmed !== message ? rawTrimmed : undefined,
    });
  }

  return payload as T;
}

export async function fetchHealth(): Promise<HealthReport> {
  const res = await fetch("/healthz", { credentials: "include" });
  return (await res.json()) as HealthReport;
}

export async function fetchMe(): Promise<UserProfile> {
  const data = await requestJSON<{ user: UserProfile }>("/api/auth/me");
  return data.user;
}

export async function login(
  email: string,
  password: string,
): Promise<UserProfile> {
  const data = await requestJSON<{ user: UserProfile }>("/api/auth/login", {
    method: "POST",
    body: JSON.stringify({ email, password }),
  });
  return data.user;
}

export async function logout(): Promise<void> {
  await requestJSON<{ status: string }>("/api/auth/logout", {
    method: "POST",
  });
}

export async function changeOwnPassword(
  currentPassword: string,
  newPassword: string,
): Promise<UserProfile> {
  const data = await requestJSON<{ user: UserProfile }>("/api/auth/password", {
    method: "POST",
    body: JSON.stringify({
      current_password: currentPassword,
      new_password: newPassword,
    }),
  });
  return data.user;
}

export async function inspectActionToken(
  token: string,
): Promise<ActionTokenInfo> {
  const qs = new URLSearchParams({ token });
  return requestJSON<ActionTokenInfo>(`/api/auth/action-token?${qs.toString()}`);
}

export async function setupPasswordWithToken(
  token: string,
  newPassword: string,
): Promise<UserProfile> {
  const data = await requestJSON<{ user: UserProfile }>(
    "/api/auth/setup-password",
    {
      method: "POST",
      body: JSON.stringify({
        token,
        new_password: newPassword,
      }),
    },
  );
  return data.user;
}

export async function listStaffUsers(): Promise<StaffUserDTO[]> {
  const data = await requestJSON<{ items: StaffUserDTO[] }>("/api/users");
  return data.items ?? [];
}

export async function createStaffUser(
  payload: CreateStaffPayload,
): Promise<CreateStaffResult> {
  return requestJSON<CreateStaffResult>("/api/users", {
    method: "POST",
    body: JSON.stringify(payload),
  });
}

export async function updateStaffUser(
  id: string,
  payload: UpdateStaffPayload,
): Promise<StaffUserDTO> {
  const data = await requestJSON<{ user: StaffUserDTO }>(
    `/api/users/${encodeURIComponent(id)}`,
    {
      method: "PATCH",
      body: JSON.stringify(payload),
    },
  );
  return data.user;
}

export async function resetStaffPassword(
  id: string,
  payload: ResetStaffPasswordPayload,
): Promise<ResetStaffPasswordResult> {
  return requestJSON<ResetStaffPasswordResult>(
    `/api/users/${encodeURIComponent(id)}/reset-password`,
    {
      method: "POST",
      body: JSON.stringify(payload),
    },
  );
}

export interface ListLeadsParams {
  channel?: ChannelFilter;
  status?: LeadStageId | "";
  q?: string;
  organizationId?: string;
  /** "" — все, "me", "none" или id сотрудника. */
  assignee?: string;
  /** "new" | "old" | "updated" | "amount" | "callback". */
  sort?: string;
  limit?: number;
  offset?: number;
}

export async function listLeads(
  params: ListLeadsParams = {},
): Promise<LeadListResponse> {
  const qs = new URLSearchParams();
  if (params.channel && params.channel !== "all") {
    qs.set("channel", params.channel);
  }
  if (params.status) {
    qs.set("status", params.status);
  }
  if (params.q && params.q.trim()) {
    qs.set("q", params.q.trim());
  }
  if (params.organizationId && params.organizationId.trim()) {
    qs.set("organization_id", params.organizationId.trim());
  }
  if (params.assignee) {
    qs.set("assignee", params.assignee);
  }
  if (params.sort && params.sort !== "new") {
    qs.set("sort", params.sort);
  }
  if (typeof params.limit === "number") {
    qs.set("limit", String(params.limit));
  }
  if (typeof params.offset === "number" && params.offset > 0) {
    qs.set("offset", String(params.offset));
  }
  const suffix = qs.toString() ? `?${qs.toString()}` : "";
  return requestJSON<LeadListResponse>(`/api/leads${suffix}`);
}

export async function getLead(
  id: string,
  organizationId?: string,
): Promise<LeadDetailDTO> {
  const suffix = organizationId
    ? `?organization_id=${encodeURIComponent(organizationId)}`
    : "";
  return requestJSON<LeadDetailDTO>(
    `/api/leads/${encodeURIComponent(id)}${suffix}`,
  );
}

export async function createLead(
  payload: CreateLeadPayload,
): Promise<CreateLeadResult> {
  return requestJSON<CreateLeadResult>("/api/leads", {
    method: "POST",
    body: JSON.stringify(payload),
  });
}

export async function updateLead(
  id: string,
  payload: UpdateLeadPayload,
): Promise<LeadDetailDTO> {
  return requestJSON<LeadDetailDTO>(`/api/leads/${encodeURIComponent(id)}`, {
    method: "PATCH",
    body: JSON.stringify(payload),
  });
}

export async function takeLead(id: string): Promise<LeadDetailDTO> {
  return requestJSON<LeadDetailDTO>(
    `/api/leads/${encodeURIComponent(id)}/take`,
    { method: "POST" },
  );
}

export async function markLeadDone(
  id: string,
  payload?: { note?: string; external_ref?: string; amount_kzt?: number },
): Promise<LeadDetailDTO> {
  return requestJSON<LeadDetailDTO>(
    `/api/leads/${encodeURIComponent(id)}/done`,
    {
      method: "POST",
      body: JSON.stringify(payload ?? {}),
    },
  );
}

export async function markLeadNoCall(
  id: string,
  payload?: { note?: string },
): Promise<LeadDetailDTO> {
  return requestJSON<LeadDetailDTO>(
    `/api/leads/${encodeURIComponent(id)}/nocall`,
    {
      method: "POST",
      body: JSON.stringify(payload ?? {}),
    },
  );
}

/** CRM-19: «Перезвонить в…» — stage «Перезвонить», time and an automatic task. */
export async function setLeadCallback(
  id: string,
  payload: { callback_at: string; note?: string },
): Promise<LeadDetailDTO> {
  return requestJSON<LeadDetailDTO>(
    `/api/leads/${encodeURIComponent(id)}/callback`,
    { method: "POST", body: JSON.stringify(payload) },
  );
}

/** CRM-19: comment in the lead history (author and time come from the server). */
export async function addLeadComment(
  id: string,
  text: string,
): Promise<LeadDetailDTO> {
  return requestJSON<LeadDetailDTO>(
    `/api/leads/${encodeURIComponent(id)}/comments`,
    { method: "POST", body: JSON.stringify({ text }) },
  );
}

/** CRM-19: create a lead for a dialog that has none and link them. */
export async function createLeadFromDialog(
  dialogId: string,
  payload: { need?: string } = {},
): Promise<CreateLeadResult> {
  return requestJSON<CreateLeadResult>(
    `/api/dialogs/${encodeURIComponent(dialogId)}/lead`,
    { method: "POST", body: JSON.stringify(payload) },
  );
}

export async function fetch1CCatalog(): Promise<CatalogResponse> {
  return requestJSON<CatalogResponse>("/api/1c/catalog");
}

export async function fetch1CSlots(
  doctorId: string,
  date: string,
): Promise<SlotsResponse> {
  const qs = new URLSearchParams({ doctor: doctorId, date });
  return requestJSON<SlotsResponse>(`/api/1c/slots?${qs.toString()}`);
}

export async function bookLeadIn1C(
  leadId: string,
  payload: BookLeadPayload,
): Promise<BookLeadResult> {
  return requestJSON<BookLeadResult>(
    `/api/leads/${encodeURIComponent(leadId)}/book`,
    {
      method: "POST",
      body: JSON.stringify(payload),
    },
  );
}

export async function cancelLeadBooking(
  leadId: string,
  payload?: CancelBookingPayload,
): Promise<CancelBookingResult> {
  return requestJSON<CancelBookingResult>(
    `/api/leads/${encodeURIComponent(leadId)}/booking/cancel`,
    {
      method: "POST",
      body: JSON.stringify(payload ?? {}),
    },
  );
}

export async function rescheduleLeadBooking(
  leadId: string,
  payload: RescheduleBookingPayload,
): Promise<RescheduleBookingResult> {
  return requestJSON<RescheduleBookingResult>(
    `/api/leads/${encodeURIComponent(leadId)}/booking/reschedule`,
    {
      method: "POST",
      body: JSON.stringify(payload),
    },
  );
}

export async function revealContactPII(
  contactId: string,
  reason: string,
  organizationId?: string,
): Promise<RevealContactResult> {
  return requestJSON<RevealContactResult>(
    `/api/contacts/${encodeURIComponent(contactId)}/reveal`,
    {
      method: "POST",
      body: JSON.stringify({
        reason,
        ...(organizationId ? { organization_id: organizationId } : {}),
      }),
    },
  );
}

export interface ListContactsParams {
  q?: string;
  organizationId?: string;
}

export async function listContacts(
  params: ListContactsParams = {},
): Promise<ContactListItemDTO[]> {
  const qs = new URLSearchParams();
  if (params.q && params.q.trim()) {
    qs.set("q", params.q.trim());
  }
  if (params.organizationId && params.organizationId.trim()) {
    qs.set("organization_id", params.organizationId.trim());
  }
  const suffix = qs.toString() ? `?${qs.toString()}` : "";
  const data = await requestJSON<{ items: ContactListItemDTO[] }>(
    `/api/contacts${suffix}`,
  );
  return data.items ?? [];
}

export async function getContact(
  id: string,
  organizationId?: string,
): Promise<ContactDetailDTO> {
  const suffix = organizationId
    ? `?organization_id=${encodeURIComponent(organizationId)}`
    : "";
  return requestJSON<ContactDetailDTO>(
    `/api/contacts/${encodeURIComponent(id)}${suffix}`,
  );
}

export async function updateContact(
  id: string,
  payload: UpdateContactPayload,
): Promise<ContactDetailDTO> {
  return requestJSON<ContactDetailDTO>(
    `/api/contacts/${encodeURIComponent(id)}`,
    {
      method: "PATCH",
      body: JSON.stringify(payload),
    },
  );
}

export interface ListTasksParams {
  status?: "all" | "open" | "done";
  assignee?: string;
  q?: string;
  organizationId?: string;
  limit?: number;
  offset?: number;
}

export async function listTasksPage(
  params: ListTasksParams = {},
): Promise<TaskListResponse> {
  const qs = new URLSearchParams();
  if (params.status && params.status !== "all") {
    qs.set("status", params.status);
  }
  if (params.assignee) {
    qs.set("assignee", params.assignee);
  }
  if (params.q && params.q.trim()) {
    qs.set("q", params.q.trim());
  }
  if (params.organizationId && params.organizationId.trim()) {
    qs.set("organization_id", params.organizationId.trim());
  }
  if (typeof params.limit === "number") {
    qs.set("limit", String(params.limit));
  }
  if (typeof params.offset === "number" && params.offset > 0) {
    qs.set("offset", String(params.offset));
  }
  const suffix = qs.toString() ? `?${qs.toString()}` : "";
  const data = await requestJSON<TaskListResponse>(`/api/tasks${suffix}`);
  return {
    items: data.items ?? [],
    counts: data.counts,
    overdue_count: data.overdue_count,
    page: data.page,
  };
}

export async function listTasks(params: ListTasksParams = {}): Promise<TaskDTO[]> {
  const data = await listTasksPage(params);
  return data.items;
}

export async function getTask(id: string): Promise<TaskDTO> {
  return requestJSON<TaskDTO>(`/api/tasks/${encodeURIComponent(id)}`);
}

export async function createTask(payload: CreateTaskPayload): Promise<TaskDTO> {
  return requestJSON<TaskDTO>("/api/tasks", {
    method: "POST",
    body: JSON.stringify(payload),
  });
}

export async function updateTask(
  id: string,
  payload: UpdateTaskPayload,
): Promise<TaskDTO> {
  return requestJSON<TaskDTO>(`/api/tasks/${encodeURIComponent(id)}`, {
    method: "PATCH",
    body: JSON.stringify(payload),
  });
}

export async function toggleTask(id: string): Promise<TaskDTO> {
  return requestJSON<TaskDTO>(
    `/api/tasks/${encodeURIComponent(id)}/toggle`,
    { method: "POST" },
  );
}

export async function deleteTask(id: string): Promise<void> {
  await requestJSON<null>(`/api/tasks/${encodeURIComponent(id)}`, {
    method: "DELETE",
  });
}

export async function listProjects(): Promise<ProjectDTO[]> {
  const data = await requestJSON<{ items: ProjectDTO[] }>("/api/projects");
  return data.items ?? [];
}

export async function createProject(
  payload: CreateProjectPayload,
): Promise<ProjectDTO> {
  return requestJSON<ProjectDTO>("/api/projects", {
    method: "POST",
    body: JSON.stringify(payload),
  });
}

export async function updateProject(
  id: string,
  payload: UpdateProjectPayload,
): Promise<ProjectDTO> {
  return requestJSON<ProjectDTO>(`/api/projects/${encodeURIComponent(id)}`, {
    method: "PATCH",
    body: JSON.stringify(payload),
  });
}

export async function fetchAnalyticsSummary(
  organizationId?: string,
): Promise<AnalyticsSummary> {
  const suffix = organizationId
    ? `?organization_id=${encodeURIComponent(organizationId)}`
    : "";
  return requestJSON<AnalyticsSummary>(`/api/analytics/summary${suffix}`);
}

export interface ListDialogsParams {
  channel?: ChannelFilter;
  status?: DialogStateFilter;
  q?: string;
  organizationId?: string;
  limit?: number;
  offset?: number;
}

export async function listDialogs(
  params: ListDialogsParams = {},
): Promise<DialogListResponse> {
  const qs = new URLSearchParams();
  if (params.channel && params.channel !== "all") {
    qs.set("channel", params.channel);
  }
  if (params.status && params.status !== "all") {
    qs.set("status", params.status);
  }
  if (params.q && params.q.trim()) {
    qs.set("q", params.q.trim());
  }
  if (params.organizationId && params.organizationId.trim()) {
    qs.set("organization_id", params.organizationId.trim());
  }
  if (typeof params.limit === "number") {
    qs.set("limit", String(params.limit));
  }
  if (typeof params.offset === "number" && params.offset > 0) {
    qs.set("offset", String(params.offset));
  }
  const suffix = qs.toString() ? `?${qs.toString()}` : "";
  return requestJSON<DialogListResponse>(`/api/dialogs${suffix}`);
}

export async function getDialogMessages(
  dialogId: string,
  organizationId?: string,
): Promise<DialogMessagesResponse> {
  const suffix = organizationId
    ? `?organization_id=${encodeURIComponent(organizationId)}`
    : "";
  return requestJSON<DialogMessagesResponse>(
    `/api/dialogs/${encodeURIComponent(dialogId)}/messages${suffix}`,
  );
}

export async function takeoverDialog(
  dialogId: string,
  reason?: string,
): Promise<TakeoverDialogResult> {
  return requestJSON<TakeoverDialogResult>(
    `/api/dialogs/${encodeURIComponent(dialogId)}/takeover`,
    {
      method: "POST",
      body: JSON.stringify(reason ? { reason } : {}),
    },
  );
}

export async function sendDialogMessage(
  dialogId: string,
  body: string,
): Promise<SendDialogMessageResult> {
  return requestJSON<SendDialogMessageResult>(
    `/api/dialogs/${encodeURIComponent(dialogId)}/messages`,
    {
      method: "POST",
      body: JSON.stringify({ body }),
    },
  );
}

export async function releaseDialog(
  dialogId: string,
  action: "bot" | "close",
  reason?: string,
): Promise<ReleaseDialogResult> {
  return requestJSON<ReleaseDialogResult>(
    `/api/dialogs/${encodeURIComponent(dialogId)}/release`,
    {
      method: "POST",
      body: JSON.stringify({ action, ...(reason ? { reason } : {}) }),
    },
  );
}

/**
 * Queries dialogs waiting for an operator (/api/dialogs?status=need_operator).
 * Returns null if unauthorized or unavailable so callers can degrade gracefully.
 */
export async function fetchNeedOperatorDialogsCount(): Promise<number | null> {
  try {
    const res = await fetch("/api/dialogs?status=need_operator&limit=1", {
      credentials: "include",
    });
    if (!res.ok) return null;
    const data = (await res.json()) as {
      items?: unknown[];
      count?: number;
      need_operator_count?: number;
    };
    if (typeof data.need_operator_count === "number") {
      return data.need_operator_count;
    }
    if (typeof data.count === "number") {
      return data.count;
    }
    return Array.isArray(data.items) ? data.items.length : 0;
  } catch {
    return null;
  }
}
