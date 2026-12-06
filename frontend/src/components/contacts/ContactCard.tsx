import {
  AlertCircle,
  ArrowLeft,
  Building2,
  CalendarCheck,
  Eye,
  History,
  Instagram,
  Languages,
  Loader2,
  MessageSquare,
  Pencil,
  Phone,
  ShieldAlert,
} from "lucide-react";
import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { ApiError, getContact, revealContactPII, updateContact } from "@/lib/api";
import { displayOrDash, formatDateTime, formatKZT } from "@/lib/format";
import {
  formatRevealCountdown,
  getRevealedContact,
  saveRevealedContact,
} from "@/lib/piiRevealCache";
import { buildPath, useAppRouter } from "@/lib/router";
import { cn } from "@/lib/utils";
import {
  CHANNELS,
  CONTACT_LANGUAGES,
  DIALOG_STATE_BY_ID,
  STAGE_BY_ID,
  type ContactDTO,
  type ContactDetailDTO,
  type UserProfile,
} from "@/types/crm";
import {
  bookingActionLabel,
  buildContactPatch,
  contactLanguageLabel,
  contactToFormValues,
  describeContactChange,
  type ContactFormValues,
} from "./contactUtils";

interface ContactCardProps {
  user: UserProfile;
  contactId: string;
  organizationId?: string;
  realtimeTick?: number;
  onBack: () => void;
}

const sectionTitle =
  "flex items-center gap-2 text-[11px] font-semibold tracking-widest text-muted uppercase";

export function ContactCard({
  user,
  contactId,
  organizationId,
  realtimeTick = 0,
  onBack,
}: ContactCardProps) {
  const { navigate } = useAppRouter();
  const canEdit = user.role === "clinic_operator" || user.role === "clinic_admin";
  const isSupport = user.role === "topmd_support";

  const [contact, setContact] = useState<ContactDetailDTO | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [banner, setBanner] = useState<string | null>(null);

  const [editing, setEditing] = useState(false);
  const [form, setForm] = useState<ContactFormValues | null>(null);
  const [saving, setSaving] = useState(false);
  const [formError, setFormError] = useState<string | null>(null);
  const [errorField, setErrorField] = useState<string | null>(null);

  const [revealOpen, setRevealOpen] = useState(false);
  const [revealReason, setRevealReason] = useState("");
  const [revealBusy, setRevealBusy] = useState(false);
  const [revealError, setRevealError] = useState<string | null>(null);
  const [revealed, setRevealed] = useState<ContactDTO | null>(null);
  const [revealInfo, setRevealInfo] = useState<string | null>(null);
  const [revealRemainingSec, setRevealRemainingSec] = useState<number | null>(null);

  const requestSeq = useRef(0);

  const load = useCallback(async () => {
    const seq = ++requestSeq.current;
    setLoading(true);
    setLoadError(null);
    try {
      const data = await getContact(contactId, organizationId);
      if (seq !== requestSeq.current) return;
      setContact(data);
      if (isSupport) {
        const cached = getRevealedContact(user.id, data.organization_id, data.id);
        if (cached) {
          setRevealed(cached.contact);
          setRevealInfo(cached.auditInfo);
          setRevealRemainingSec(cached.remainingSec);
        } else {
          setRevealed(null);
          setRevealInfo(null);
          setRevealRemainingSec(null);
        }
      }
    } catch (err) {
      if (seq !== requestSeq.current) return;
      if (err instanceof ApiError && (err.status === 404 || err.status === 400)) {
        setLoadError("Пациент не найден. Возможно, ссылка устарела или пациент принадлежит другой клинике.");
      } else {
        setLoadError(
          err instanceof ApiError ? err.message : "Не удалось загрузить карточку пациента",
        );
      }
    } finally {
      if (seq === requestSeq.current) setLoading(false);
    }
  }, [contactId, organizationId, isSupport, user.id]);

  useEffect(() => {
    if (!isSupport || !contact || !revealed) return;
    const syncTimer = () => {
      const cached = getRevealedContact(
        user.id,
        contact.organization_id,
        contact.id,
      );
      if (!cached) {
        setRevealed(null);
        setRevealInfo(null);
        setRevealRemainingSec(null);
        return;
      }
      setRevealRemainingSec(cached.remainingSec);
    };
    const id = window.setInterval(syncTimer, 1000);
    return () => window.clearInterval(id);
  }, [isSupport, contact, revealed, user.id]);

  useEffect(() => {
    if (editing) return;
    void load();
  }, [load, realtimeTick, editing]);

  const startEdit = () => {
    if (!contact) return;
    setForm(contactToFormValues(contact));
    setFormError(null);
    setErrorField(null);
    setBanner(null);
    setEditing(true);
  };

  const cancelEdit = () => {
    setEditing(false);
    setForm(null);
    setFormError(null);
    setErrorField(null);
  };

  const handleSave = async (e: FormEvent) => {
    e.preventDefault();
    if (!contact || !form) return;
    const patch = buildContactPatch(contactToFormValues(contact), form);
    if (Object.keys(patch).length === 0) {
      cancelEdit();
      return;
    }
    if (patch.display_name !== undefined && !patch.display_name) {
      setFormError("Укажите имя пациента");
      setErrorField("display_name");
      return;
    }
    setSaving(true);
    setFormError(null);
    setErrorField(null);
    try {
      const updated = await updateContact(contact.id, patch);
      setContact(updated);
      setEditing(false);
      setForm(null);
      setBanner("Данные пациента сохранены, изменение записано в историю");
    } catch (err) {
      if (err instanceof ApiError) {
        setFormError(err.message);
        setErrorField(err.field ?? (err.code === "contact_conflict" ? "phone" : null));
      } else {
        setFormError("Не удалось сохранить данные пациента");
      }
    } finally {
      setSaving(false);
    }
  };

  const handleReveal = async (e: FormEvent) => {
    e.preventDefault();
    if (!contact) return;
    if (!revealReason.trim()) {
      setRevealError("Укажите причину раскрытия PII");
      return;
    }
    setRevealBusy(true);
    setRevealError(null);
    try {
      const result = await revealContactPII(
        contact.id,
        revealReason.trim(),
        contact.organization_id,
      );
      const auditInfo = `Зафиксировано в журнале доступа (${result.audit_log.action}, ${formatDateTime(result.audit_log.created_at)})`;
      const saved = saveRevealedContact(user.id, result.contact, auditInfo);
      setRevealed(result.contact);
      setRevealInfo(auditInfo);
      setRevealRemainingSec(
        Math.ceil(Math.max(0, saved.expiresAt - Date.now()) / 1000),
      );
      setRevealOpen(false);
      setRevealReason("");
    } catch (err) {
      setRevealError(
        err instanceof ApiError ? err.message : "Не удалось раскрыть контактные данные",
      );
    } finally {
      setRevealBusy(false);
    }
  };

  const openLead = (code: string, orgId: string) => {
    navigate(buildPath(["leads", code], { org: isSupport ? orgId : null }));
  };

  const backButton = (
    <button
      type="button"
      onClick={onBack}
      className="inline-flex items-center gap-1.5 text-xs font-medium text-primary hover:underline cursor-pointer"
    >
      <ArrowLeft className="h-3.5 w-3.5" />
      Все пациенты
    </button>
  );

  if (loading && !contact) {
    return (
      <div className="flex flex-1 items-center justify-center gap-2 p-8 text-sm text-muted">
        <Loader2 className="h-4 w-4 animate-spin text-primary" />
        Загружаем карточку пациента...
      </div>
    );
  }

  if (!contact) {
    return (
      <div className="flex-1 overflow-y-auto p-6">
        <div className="mx-auto max-w-2xl space-y-3">
          {backButton}
          <Card>
            <CardHeader>
              <CardTitle>Карточка недоступна</CardTitle>
            </CardHeader>
            <CardContent className="text-sm text-body" role="alert">
              {loadError ?? "Пациент не найден"}
            </CardContent>
          </Card>
        </div>
      </div>
    );
  }

  const shown: ContactDTO = revealed ?? contact;
  const fieldClass = (field: keyof ContactFormValues) =>
    cn(errorField === field && "border-danger focus-visible:ring-danger/30");

  return (
    <div className="flex-1 overflow-y-auto px-5 pt-4 pb-6">
      <div className="mx-auto max-w-5xl space-y-4">
        {backButton}

        {banner && (
          <div
            role="status"
            className="rounded-xl border border-success-border bg-success-bg px-3.5 py-2 text-xs font-medium text-success-strong"
          >
            {banner}
          </div>
        )}
        {loadError && (
          <div
            role="alert"
            className="flex items-start gap-2 rounded-md border border-danger-border bg-danger-bg px-3 py-2 text-xs text-danger-strong"
          >
            <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
            <span>{loadError}</span>
          </div>
        )}

        {/* Patient header */}
        <section className="rounded-2xl border border-primary/20 bg-surface p-5 shadow-sm">
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div>
              <div className="text-[11px] font-semibold tracking-widest text-muted uppercase">
                Карточка пациента
              </div>
              <h1 className="mt-1 text-xl font-semibold text-ink">
                {displayOrDash(shown.display_name)}
              </h1>
              <div className="mt-0.5 text-xs text-muted">
                В базе с {formatDateTime(contact.created_at)}
              </div>
            </div>
            {canEdit && !editing && (
              <Button size="sm" variant="outline" onClick={startEdit}>
                <Pencil className="h-3.5 w-3.5" />
                Исправить данные
              </Button>
            )}
          </div>

          {editing && form ? (
            <form
              onSubmit={handleSave}
              aria-label="Редактирование данных пациента"
              className="mt-4 space-y-3 rounded-xl border border-default bg-surface-subtle p-4"
            >
              {formError && (
                <div
                  role="alert"
                  className="flex items-start gap-2 rounded-md border border-danger-border bg-danger-bg px-3 py-2 text-xs text-danger-strong"
                >
                  <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
                  <span>{formError}</span>
                </div>
              )}
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <label className="block space-y-1 text-xs font-medium text-body">
                  <span>Имя пациента *</span>
                  <Input
                    name="display_name"
                    value={form.display_name}
                    onChange={(e) => setForm({ ...form, display_name: e.target.value })}
                    aria-invalid={errorField === "display_name"}
                    className={fieldClass("display_name")}
                    maxLength={120}
                    autoFocus
                  />
                </label>
                <label className="block space-y-1 text-xs font-medium text-body">
                  <span>Телефон</span>
                  <Input
                    name="phone"
                    type="tel"
                    value={form.phone}
                    onChange={(e) => setForm({ ...form, phone: e.target.value })}
                    aria-invalid={errorField === "phone"}
                    className={cn("font-mono", fieldClass("phone"))}
                    placeholder="+7 701 555 01 34"
                  />
                </label>
                <label className="block space-y-1 text-xs font-medium text-body">
                  <span>Instagram</span>
                  <Input
                    name="ig_username"
                    value={form.ig_username}
                    onChange={(e) => setForm({ ...form, ig_username: e.target.value })}
                    aria-invalid={errorField === "ig_username"}
                    className={fieldClass("ig_username")}
                    placeholder="@username"
                  />
                </label>
                <label className="block space-y-1 text-xs font-medium text-body">
                  <span>Язык общения</span>
                  <select
                    name="language"
                    value={form.language}
                    onChange={(e) => setForm({ ...form, language: e.target.value })}
                    aria-invalid={errorField === "language"}
                    className={cn(
                      "flex h-9 w-full rounded-xl border border-default bg-surface px-3 text-sm text-ink focus-visible:border-primary focus-visible:ring-2 focus-visible:ring-primary/30 focus-visible:outline-none",
                      fieldClass("language"),
                    )}
                  >
                    {CONTACT_LANGUAGES.map((lang) => (
                      <option key={lang.id} value={lang.id}>
                        {lang.label}
                      </option>
                    ))}
                  </select>
                </label>
                <label className="block space-y-1 text-xs font-medium text-body sm:col-span-2">
                  <span>Последний филиал</span>
                  <Input
                    name="last_filial"
                    value={form.last_filial}
                    onChange={(e) => setForm({ ...form, last_filial: e.target.value })}
                    aria-invalid={errorField === "last_filial"}
                    className={fieldClass("last_filial")}
                    maxLength={120}
                    placeholder="Например, Жетысу"
                  />
                </label>
              </div>
              <p className="text-[11px] text-muted">
                Нужен хотя бы один способ связи: телефон или Instagram. Изменение
                попадёт в историю карточки и журнал аудита.
              </p>
              <div className="flex justify-end gap-2">
                <Button type="button" size="sm" variant="outline" onClick={cancelEdit} disabled={saving}>
                  Отмена
                </Button>
                <Button type="submit" size="sm" disabled={saving}>
                  {saving ? "Сохраняем..." : "Сохранить"}
                </Button>
              </div>
            </form>
          ) : (
            <dl className="mt-4 grid grid-cols-1 gap-3 text-sm sm:grid-cols-2 lg:grid-cols-4">
              <div>
                <dt className="text-[11px] text-muted">Телефон</dt>
                <dd className="mt-0.5 flex items-center gap-1.5 font-mono text-ink tabular-nums">
                  <Phone className="h-3.5 w-3.5 text-muted" />
                  {displayOrDash(shown.phone)}
                </dd>
              </div>
              <div>
                <dt className="text-[11px] text-muted">Instagram</dt>
                <dd className="mt-0.5 flex items-center gap-1.5 text-ink">
                  <Instagram className="h-3.5 w-3.5 text-muted" />
                  {displayOrDash(shown.ig_username)}
                </dd>
              </div>
              <div>
                <dt className="text-[11px] text-muted">Язык</dt>
                <dd className="mt-0.5 flex items-center gap-1.5 text-body">
                  <Languages className="h-3.5 w-3.5 text-muted" />
                  {contactLanguageLabel(contact.language)}
                </dd>
              </div>
              <div>
                <dt className="text-[11px] text-muted">Последний филиал</dt>
                <dd className="mt-0.5 flex items-center gap-1.5 text-body">
                  <Building2 className="h-3.5 w-3.5 text-muted" />
                  {displayOrDash(contact.last_filial)}
                </dd>
              </div>
            </dl>
          )}

          {isSupport && (
            <div className="mt-4 border-t border-divider pt-3">
              {revealed ? (
                <div className="rounded-md border border-success-border bg-success-bg px-3 py-2 text-xs text-success-strong">
                  <div className="flex items-center justify-between gap-2 font-semibold">
                    <span>PII раскрыто для этой сессии</span>
                    {revealRemainingSec !== null && (
                      <span
                        data-testid="contact-pii-reveal-timer"
                        className="rounded-full bg-surface/80 px-2 py-0.5 font-mono text-[11px] font-medium text-success-strong tabular-nums"
                      >
                        Скроется через {formatRevealCountdown(revealRemainingSec)}
                      </span>
                    )}
                  </div>
                  {revealInfo && <div className="mt-0.5 text-[11px]">{revealInfo}</div>}
                </div>
              ) : contact.pii_masked ? (
                <div className="space-y-2.5">
                  <div className="flex items-center justify-between gap-2">
                    <span className="flex items-center gap-1.5 text-xs text-muted">
                      <ShieldAlert className="h-3.5 w-3.5 text-warning" />
                      Персональные данные скрыты (PII Masking)
                    </span>
                    {!revealOpen && (
                      <Button type="button" size="xs" variant="outline" onClick={() => setRevealOpen(true)}>
                        <Eye className="h-3.5 w-3.5" />
                        Раскрыть PII
                      </Button>
                    )}
                  </div>
                  {revealOpen && (
                    <form
                      onSubmit={handleReveal}
                      className="space-y-2 rounded-md border border-default bg-surface-subtle p-3"
                    >
                      {revealError && (
                        <div className="text-xs text-danger-strong">{revealError}</div>
                      )}
                      <label htmlFor="contact-reveal-reason" className="block text-xs font-medium text-body">
                        Причина раскрытия (записывается в журнал доступа) *
                      </label>
                      <Input
                        id="contact-reveal-reason"
                        value={revealReason}
                        onChange={(e) => setRevealReason(e.target.value)}
                        placeholder="Разбор обращения пациента"
                      />
                      <div className="flex justify-end gap-2">
                        <Button type="button" size="xs" variant="outline" onClick={() => setRevealOpen(false)}>
                          Отмена
                        </Button>
                        <Button type="submit" size="xs" disabled={revealBusy}>
                          {revealBusy ? "Раскрываем..." : "Подтвердить раскрытие"}
                        </Button>
                      </div>
                    </form>
                  )}
                </div>
              ) : null}
            </div>
          )}
        </section>

        <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
          {/* Leads */}
          <section
            aria-label="Заявки пациента"
            className="rounded-2xl border border-primary/20 bg-surface p-4 shadow-sm lg:col-span-2"
          >
            <h2 className={sectionTitle}>
              Заявки
              <span className="font-mono text-ink tabular-nums">{contact.leads.length}</span>
            </h2>
            {contact.leads.length === 0 ? (
              <p className="mt-3 text-sm text-muted">Заявок пока нет</p>
            ) : (
              <ul className="mt-2 divide-y divide-divider">
                {contact.leads.map((lead) => {
                  const stage = STAGE_BY_ID[lead.status];
                  const channel = CHANNELS[lead.channel] ?? CHANNELS.voice;
                  return (
                    <li key={lead.id}>
                      <button
                        type="button"
                        data-testid="contact-lead"
                        onClick={() => openLead(lead.code, lead.organization_id)}
                        className="flex w-full flex-wrap items-center gap-x-3 gap-y-1 rounded-lg px-2 py-2.5 text-left transition-colors hover:bg-surface-subtle cursor-pointer"
                      >
                        <span className="font-mono text-xs font-semibold text-primary-strong tabular-nums">
                          {lead.code}
                        </span>
                        <span
                          className="rounded-full px-2.5 py-0.5 text-[11px] font-semibold"
                          style={{ backgroundColor: stage?.softBg, color: stage?.color }}
                        >
                          {stage?.label ?? lead.status}
                        </span>
                        <span
                          className="rounded-full px-2 py-0.5 text-[11px] font-medium"
                          style={{ backgroundColor: channel.bg, color: channel.fg }}
                        >
                          {channel.label}
                        </span>
                        <span className="min-w-0 flex-1 truncate text-sm text-body">
                          {displayOrDash(lead.need)}
                        </span>
                        <span className="font-mono text-xs text-ink tabular-nums">
                          {formatKZT(lead.amount_kzt, { zeroAsDash: true })}
                        </span>
                        <span className="font-mono text-xs text-muted tabular-nums">
                          {formatDateTime(lead.created_at)}
                        </span>
                      </button>
                    </li>
                  );
                })}
              </ul>
            )}
          </section>

          {/* 1C bookings */}
          <section
            aria-label="Записи в 1С"
            className="rounded-2xl border border-primary/20 bg-surface p-4 shadow-sm"
          >
            <h2 className={sectionTitle}>
              <CalendarCheck className="h-3.5 w-3.5" />
              Записи в 1С
            </h2>
            {contact.bookings.length === 0 ? (
              <p className="mt-3 text-sm text-muted">Записей в 1С не было</p>
            ) : (
              <ul className="mt-2 space-y-2">
                {contact.bookings.map((booking) => (
                  <li
                    key={booking.id}
                    data-testid="contact-booking"
                    className="rounded-xl border border-default px-3 py-2 text-xs"
                  >
                    <div className="flex flex-wrap items-center gap-2">
                      <span
                        className={cn(
                          "rounded-full px-2 py-0.5 text-[11px] font-semibold",
                          booking.action === "lead.cancel_1c"
                            ? "bg-danger-bg text-danger-strong"
                            : "bg-success-bg text-success-strong",
                        )}
                      >
                        {bookingActionLabel(booking.action)}
                      </span>
                      {(booking.date || booking.time) && (
                        <span className="font-mono text-ink tabular-nums">
                          {[booking.date, booking.time].filter(Boolean).join(" ")}
                        </span>
                      )}
                      <span className="font-mono text-primary-strong tabular-nums">
                        {booking.lead_code}
                      </span>
                      <span className="ml-auto font-mono text-muted tabular-nums">
                        {formatDateTime(booking.created_at)}
                      </span>
                    </div>
                    <div className="mt-1 text-body">
                      {[booking.doctor_name, booking.branch_name].filter(Boolean).join(" · ") ||
                        booking.body}
                    </div>
                    {booking.external_ref && (
                      <div className="mt-0.5 font-mono text-[11px] text-muted">
                        ref: {booking.external_ref}
                      </div>
                    )}
                  </li>
                ))}
              </ul>
            )}
          </section>

          {/* Dialogs */}
          <section
            aria-label="Диалоги пациента"
            className="rounded-2xl border border-primary/20 bg-surface p-4 shadow-sm"
          >
            <h2 className={sectionTitle}>
              <MessageSquare className="h-3.5 w-3.5" />
              Диалоги
            </h2>
            {contact.dialogs.length === 0 ? (
              <p className="mt-3 text-sm text-muted">Переписки нет</p>
            ) : (
              <ul className="mt-2 space-y-2">
                {contact.dialogs.map((dialog) => {
                  const state = DIALOG_STATE_BY_ID[dialog.state];
                  const channel = CHANNELS[dialog.channel] ?? CHANNELS.wa;
                  return (
                    <li
                      key={dialog.id}
                      data-testid="contact-dialog"
                      className="rounded-xl border border-default px-3 py-2 text-xs"
                    >
                      <div className="flex flex-wrap items-center gap-2">
                        <span
                          className="rounded-full px-2 py-0.5 text-[11px] font-medium"
                          style={{ backgroundColor: channel.bg, color: channel.fg }}
                        >
                          {channel.label}
                        </span>
                        {state && (
                          <span
                            className="rounded-full border px-2 py-0.5 text-[11px] font-medium"
                            style={{ backgroundColor: state.bg, color: state.fg, borderColor: state.border }}
                          >
                            {state.label}
                          </span>
                        )}
                        {dialog.lead_code && (
                          <span className="font-mono text-primary-strong tabular-nums">
                            {dialog.lead_code}
                          </span>
                        )}
                        <span className="ml-auto font-mono text-muted tabular-nums">
                          {formatDateTime(dialog.last_message_at)}
                        </span>
                      </div>
                      <div className="mt-1 line-clamp-2 text-body">
                        {displayOrDash(dialog.last_message)}
                      </div>
                    </li>
                  );
                })}
              </ul>
            )}
          </section>

          {/* Correction history */}
          <section
            aria-label="История изменений"
            className="rounded-2xl border border-primary/20 bg-surface p-4 shadow-sm lg:col-span-2"
          >
            <h2 className={sectionTitle}>
              <History className="h-3.5 w-3.5" />
              История изменений
            </h2>
            {contact.history.length === 0 ? (
              <p className="mt-3 text-sm text-muted">Данные пациента не исправлялись</p>
            ) : (
              <ul className="mt-2 space-y-2">
                {contact.history.map((event) => (
                  <li
                    key={event.id}
                    data-testid="contact-history-event"
                    className="rounded-xl border border-default px-3 py-2 text-xs"
                  >
                    <div className="flex flex-wrap items-center gap-2 text-muted">
                      <span className="font-medium text-ink">
                        {event.actor_name || "Сотрудник клиники"}
                      </span>
                      <span className="ml-auto font-mono tabular-nums">
                        {formatDateTime(event.created_at)}
                      </span>
                    </div>
                    <ul className="mt-1 space-y-0.5 text-body">
                      {event.changes.map((change) => (
                        <li key={change.field}>{describeContactChange(change)}</li>
                      ))}
                    </ul>
                  </li>
                ))}
              </ul>
            )}
          </section>
        </div>
      </div>
    </div>
  );
}
