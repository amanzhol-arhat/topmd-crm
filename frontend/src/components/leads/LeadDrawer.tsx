import {
  AlertCircle,
  Bot,
  Building2,
  Calendar,
  CalendarCheck2,
  Check,
  CheckCircle2,
  Clock,
  Cpu,
  Eye,
  Loader2,
  Phone,
  PhoneOff,
  Play,
  ShieldAlert,
  Sparkles,
  User,
  X,
} from "lucide-react";
import { useCallback, useEffect, useState, type FormEvent } from "react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input, Textarea } from "@/components/ui/input";
import {
  ApiError,
  bookLeadIn1C,
  fetch1CCatalog,
  fetch1CSlots,
  getLead,
  markLeadDone,
  markLeadNoCall,
  revealContactPII,
  takeLead,
  updateLead,
} from "@/lib/api";
import {
  displayOrDash,
  formatDateTime,
  formatKZT,
  getAlmatyDateString,
} from "@/lib/format";
import { cn } from "@/lib/utils";
import {
  CHANNELS,
  STAGES,
  type CatalogResponse,
  type ContactDTO,
  type LeadDetailDTO,
  type LeadStageId,
  type SlotsResponse,
  type UserProfile,
} from "@/types/crm";

interface LeadDrawerProps {
  leadId: string | null;
  organizationId?: string;
  user: UserProfile;
  refreshTick?: number;
  onClose: () => void;
  onLeadUpdated: (lead: LeadDetailDTO) => void;
}

export function LeadDrawer({
  leadId,
  organizationId,
  user,
  refreshTick = 0,
  onClose,
  onLeadUpdated,
}: LeadDrawerProps) {
  const [lead, setLead] = useState<LeadDetailDTO | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [actionBusy, setActionBusy] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  // Editable fields (amount & need)
  const [editingDetails, setEditingDetails] = useState(false);
  const [editNeed, setEditNeed] = useState("");
  const [editAmount, setEditAmount] = useState("");

  // 1C Booking state
  const [bookingOpen, setBookingOpen] = useState(false);
  const [catalog, setCatalog] = useState<CatalogResponse | null>(null);
  const [catalogLoading, setCatalogLoading] = useState(false);
  const [selectedDoctorId, setSelectedDoctorId] = useState("");
  const [selectedDate, setSelectedDate] = useState(() => getAlmatyDateString(1));
  const [slotsData, setSlotsData] = useState<SlotsResponse | null>(null);
  const [slotsLoading, setSlotsLoading] = useState(false);
  const [selectedSlot, setSelectedSlot] = useState("");
  const [bookingComment, setBookingComment] = useState("");
  const [bookingError, setBookingError] = useState<string | null>(null);

  // PII Reveal state (topmd_support)
  const [revealOpen, setRevealOpen] = useState(false);
  const [revealReason, setRevealReason] = useState("");
  const [revealedContact, setRevealedContact] = useState<ContactDTO | null>(null);
  const [revealAuditInfo, setRevealAuditInfo] = useState<string | null>(null);
  const [revealError, setRevealError] = useState<string | null>(null);

  const canEdit =
    user.role === "clinic_operator" || user.role === "clinic_admin";
  const canRevealPII = user.role === "topmd_support";

  const loadLead = useCallback(async (id: string) => {
    setLoading(true);
    setError(null);
    setNotice(null);
    setBookingOpen(false);
    setBookingError(null);
    setEditingDetails(false);
    setRevealOpen(false);
    setRevealReason("");
    setRevealedContact(null);
    setRevealAuditInfo(null);
    setRevealError(null);

    try {
      const detail = await getLead(id, organizationId);
      setLead(detail);
      setEditNeed(detail.need);
      setEditAmount(String(detail.amount_kzt ?? 0));
    } catch (err) {
      setError(
        err instanceof ApiError
          ? err.message
          : "Не удалось загрузить карточку заявки",
      );
      setLead(null);
    } finally {
      setLoading(false);
    }
  }, [organizationId]);

  useEffect(() => {
    if (!leadId) {
      setLead(null);
      return;
    }
    void loadLead(leadId);
  }, [leadId, loadLead]);

  useEffect(() => {
    if (!leadId || refreshTick <= 0) return;
    let active = true;
    const refreshSilently = async () => {
      try {
        const detail = await getLead(leadId, organizationId);
        if (!active) return;
        setLead(detail);
      } catch {
        // Keep existing drawer state if background refresh fails.
      }
    };
    void refreshSilently();
    return () => {
      active = false;
    };
  }, [leadId, organizationId, refreshTick]);

  useEffect(() => {
    if (!leadId) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [leadId, onClose]);

  // Load 1C catalog when booking panel opens
  useEffect(() => {
    if (!bookingOpen || !canEdit || catalog) return;
    let active = true;
    setCatalogLoading(true);
    setBookingError(null);
    fetch1CCatalog()
      .then((res) => {
        if (!active) return;
        setCatalog(res);
        if (res.doctors.length > 0) {
          setSelectedDoctorId(res.doctors[0].id);
        }
      })
      .catch((err) => {
        if (!active) return;
        setBookingError(
          err instanceof ApiError
            ? err.message
            : "Не удалось загрузить каталог врачей 1С",
        );
      })
      .finally(() => {
        if (active) setCatalogLoading(false);
      });
    return () => {
      active = false;
    };
  }, [bookingOpen, canEdit, catalog]);

  // Load 1C slots when doctor or date changes
  useEffect(() => {
    if (!bookingOpen || !selectedDoctorId || !selectedDate) return;
    let active = true;
    setSlotsLoading(true);
    setSelectedSlot("");
    setBookingError(null);
    fetch1CSlots(selectedDoctorId, selectedDate)
      .then((res) => {
        if (!active) return;
        setSlotsData(res);
        const firstFree = res.slots.find((s) => s.available);
        if (firstFree) {
          setSelectedSlot(firstFree.start);
        }
      })
      .catch((err) => {
        if (!active) return;
        setSlotsData(null);
        setBookingError(
          err instanceof ApiError
            ? err.message
            : "Не удалось получить свободные слоты 1С",
        );
      })
      .finally(() => {
        if (active) setSlotsLoading(false);
      });
    return () => {
      active = false;
    };
  }, [bookingOpen, selectedDoctorId, selectedDate]);

  if (!leadId) return null;

  const applyUpdate = (updated: LeadDetailDTO, msg?: string) => {
    setLead(updated);
    setEditNeed(updated.need);
    setEditAmount(String(updated.amount_kzt ?? 0));
    if (msg) setNotice(msg);
    onLeadUpdated(updated);
  };

  const handleStageChange = async (stageId: LeadStageId) => {
    if (!lead || !canEdit || lead.status === stageId) return;
    setActionBusy(`stage:${stageId}`);
    setError(null);
    setNotice(null);
    try {
      const updated = await updateLead(lead.id, { status: stageId });
      applyUpdate(updated, "Этап заявки обновлён");
    } catch (err) {
      setError(
        err instanceof ApiError ? err.message : "Не удалось обновить этап",
      );
    } finally {
      setActionBusy(null);
    }
  };

  const handleQuickAction = async (kind: "take" | "done" | "nocall") => {
    if (!lead || !canEdit) return;
    setActionBusy(kind);
    setError(null);
    setNotice(null);
    try {
      let updated: LeadDetailDTO;
      if (kind === "take") {
        updated = await takeLead(lead.id);
        applyUpdate(updated, "Заявка взята в работу");
      } else if (kind === "done") {
        updated = await markLeadDone(lead.id);
        applyUpdate(updated, "Статус изменён на «Записан»");
      } else {
        updated = await markLeadNoCall(lead.id);
        applyUpdate(updated, "Отмечено: «Не дозвонились»");
      }
    } catch (err) {
      setError(
        err instanceof ApiError
          ? err.message
          : "Не удалось выполнить быстрое действие",
      );
    } finally {
      setActionBusy(null);
    }
  };

  const handleSaveDetails = async (e: FormEvent) => {
    e.preventDefault();
    if (!lead || !canEdit) return;
    const parsed = Number(editAmount.replace(/\s+/g, ""));
    if (Number.isNaN(parsed) || parsed < 0) {
      setError("Введите корректную сумму в тенге");
      return;
    }
    setActionBusy("save-details");
    setError(null);
    try {
      const updated = await updateLead(lead.id, {
        need: editNeed.trim(),
        amount_kzt: Math.round(parsed),
      });
      setEditingDetails(false);
      applyUpdate(updated, "Поля заявки сохранены");
    } catch (err) {
      setError(
        err instanceof ApiError ? err.message : "Не удалось сохранить изменения",
      );
    } finally {
      setActionBusy(null);
    }
  };

  const handleBook1C = async (e: FormEvent) => {
    e.preventDefault();
    if (!lead || !canEdit || !selectedDoctorId || !selectedDate || !selectedSlot) {
      setBookingError("Выберите врача, дату и свободный слот");
      return;
    }
    setActionBusy("book-1c");
    setBookingError(null);
    setNotice(null);
    try {
      const doctor = catalog?.doctors.find((d) => d.id === selectedDoctorId);
      const res = await bookLeadIn1C(lead.id, {
        doctor_id: selectedDoctorId,
        branch_id: doctor?.branch_id,
        date: selectedDate,
        time: selectedSlot,
        comment: bookingComment.trim() || undefined,
        amount_kzt:
          lead.amount_kzt > 0 ? lead.amount_kzt : doctor?.price_kzt,
      });
      setBookingOpen(false);
      setBookingComment("");
      const refLabel = res.booking.externalRef || res.booking.appointmentId || "";
      applyUpdate(
        res.lead,
        refLabel
          ? `Пациент записан в 1С (${refLabel})`
          : "Пациент записан в 1С",
      );
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.status === 504 || err.code === "book_timeout_uncertain") {
          setBookingError(
            "Таймаут ответа 1С: статус записи не подтверждён. Проверьте расписание в 1С перед повторной отправкой.",
          );
        } else if (err.status === 409) {
          setBookingError(`Слот недоступен: ${err.message}`);
        } else if (err.warming || err.status === 503) {
          setBookingError(
            `1С временно недоступна (${err.message}). Попробуйте через несколько секунд.`,
          );
        } else {
          setBookingError(err.message);
        }
      } else {
        setBookingError("Ошибка записи в 1С");
      }
    } finally {
      setActionBusy(null);
    }
  };

  const handleRevealPII = async (e: FormEvent) => {
    e.preventDefault();
    if (!lead || !canRevealPII) return;
    if (!revealReason.trim()) {
      setRevealError("Укажите причину раскрытия PII");
      return;
    }
    setActionBusy("reveal-pii");
    setRevealError(null);
    try {
      const result = await revealContactPII(
        lead.contact.id,
        revealReason.trim(),
        lead.organization_id,
      );
      setRevealedContact(result.contact);
      setRevealAuditInfo(
        `Зафиксировано в audit_logs (${result.audit_log.action}, ${formatDateTime(result.audit_log.created_at)})`,
      );
      setRevealOpen(false);
      setRevealReason("");
    } catch (err) {
      setRevealError(
        err instanceof ApiError
          ? err.message
          : "Не удалось раскрыть контактные данные",
      );
    } finally {
      setActionBusy(null);
    }
  };

  const effectiveContact = revealedContact ?? lead?.contact ?? null;
  const channelCfg = lead ? CHANNELS[lead.channel] ?? CHANNELS.voice : null;

  return (
    <div
      className="fixed inset-0 z-40 flex justify-end bg-[#0E2A3E]/35 backdrop-blur-[1px]"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <aside
        data-testid="lead-drawer"
        role="dialog"
        aria-modal="true"
        aria-label={lead ? `Карточка заявки ${lead.code}` : "Карточка заявки"}
        className="flex h-full w-full max-w-[600px] flex-col border-l border-[#DCE3EA] bg-white shadow-2xl"
      >
        {/* Drawer Header */}
        <div className="flex shrink-0 items-center justify-between gap-3 border-b border-[#E6EBF0] px-5 py-4">
          <div className="flex min-w-0 items-center gap-2.5">
            <h2 className="text-base font-bold text-[#1B2733]">
              {lead ? lead.code : "Загрузка..."}
            </h2>
            {channelCfg && (
              <span
                className="rounded-full px-2.5 py-0.5 text-xs font-medium"
                style={{ backgroundColor: channelCfg.bg, color: channelCfg.fg }}
              >
                {channelCfg.label}
              </span>
            )}
            {lead?.lead_type && (
              <span className="truncate text-xs text-[#5A6876]">
                {lead.lead_type}
              </span>
            )}
            {lead?.external_ref && (
              <Badge variant="success" className="gap-1">
                <CalendarCheck2 className="h-3 w-3" />
                {lead.external_ref}
              </Badge>
            )}
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Закрыть карточку"
            className="rounded-md p-1.5 text-[#5A6876] transition-colors hover:bg-[#EEF2F6] hover:text-[#1B2733] cursor-pointer"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        {/* Drawer Body */}
        <div className="flex-1 overflow-y-auto p-5">
          {loading && !lead ? (
            <div className="flex items-center justify-center py-16 text-sm text-[#5A6876]">
              <Loader2 className="mr-2 h-4 w-4 animate-spin text-[#1769C2]" />
              Загружаем карточку заявки...
            </div>
          ) : error && !lead ? (
            <div className="flex items-start gap-2 rounded-md border border-[#F8C6C6] bg-[#FDE8E8] p-3 text-sm text-[#B42323]">
              <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
              <span>{error}</span>
            </div>
          ) : lead ? (
            <div className="space-y-5">
              {/* Alerts / Notices */}
              {error && (
                <div
                  role="alert"
                  className="flex items-start gap-2 rounded-md border border-[#F8C6C6] bg-[#FDE8E8] px-3 py-2 text-xs text-[#B42323]"
                >
                  <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
                  <span>{error}</span>
                </div>
              )}
              {notice && (
                <div className="flex items-center gap-2 rounded-md border border-[#B7E4C7] bg-[#E2F4EA] px-3 py-2 text-xs font-medium text-[#156B3B]">
                  <CheckCircle2 className="h-4 w-4 shrink-0" />
                  <span>{notice}</span>
                </div>
              )}

              {/* Stage Switcher */}
              <section>
                <div className="mb-2 text-xs font-semibold tracking-wide text-[#5A6876] uppercase">
                  Этап воронки
                </div>
                <div className="grid grid-cols-3 gap-1.5 sm:grid-cols-6">
                  {STAGES.map((stage) => {
                    const active = lead.status === stage.id;
                    return (
                      <button
                        key={stage.id}
                        type="button"
                        disabled={!canEdit || actionBusy !== null}
                        onClick={() => void handleStageChange(stage.id)}
                        style={
                          active
                            ? {
                                backgroundColor: stage.color,
                                borderColor: stage.color,
                                color: "#FFFFFF",
                              }
                            : { borderColor: "#DCE3EA" }
                        }
                        className={cn(
                          "rounded-md border px-2 py-1.5 text-center text-[11.5px] font-medium transition-colors",
                          active
                            ? "shadow-xs"
                            : "bg-white text-[#33414E] hover:bg-[#EEF2F6]",
                          canEdit ? "cursor-pointer" : "cursor-default opacity-80",
                        )}
                      >
                        {stage.shortLabel}
                      </button>
                    );
                  })}
                </div>
              </section>

              {/* Quick Actions */}
              {canEdit && (
                <section className="flex flex-wrap items-center gap-2 rounded-lg border border-[#E6EBF0] bg-[#F8FAFC] p-3">
                  <Button
                    size="sm"
                    variant="default"
                    disabled={actionBusy !== null}
                    onClick={() => void handleQuickAction("take")}
                  >
                    <Play className="h-3.5 w-3.5" />
                    Взять в работу
                  </Button>
                  <Button
                    size="sm"
                    variant="success"
                    disabled={actionBusy !== null}
                    onClick={() => void handleQuickAction("done")}
                  >
                    <Check className="h-3.5 w-3.5" />
                    Записан
                  </Button>
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={actionBusy !== null}
                    onClick={() => void handleQuickAction("nocall")}
                  >
                    <PhoneOff className="h-3.5 w-3.5" />
                    Не дозвонились
                  </Button>
                  <Button
                    size="sm"
                    variant={bookingOpen ? "subtle" : "outline"}
                    disabled={actionBusy !== null}
                    onClick={() => setBookingOpen((prev) => !prev)}
                    className="ml-auto border-[#1769C2]/40 text-[#1769C2] hover:bg-[#E3EEFB]"
                  >
                    <Calendar className="h-3.5 w-3.5" />
                    Записать в 1С
                  </Button>
                </section>
              )}

              {/* 1C Booking Panel */}
              {canEdit && bookingOpen && (
                <section
                  data-testid="booking-1c-panel"
                  className="rounded-lg border border-[#1769C2]/30 bg-[#F4F8FD] p-4"
                >
                  <div className="mb-3 flex items-center justify-between">
                    <div className="flex items-center gap-2">
                      <CalendarCheck2 className="h-4 w-4 text-[#1769C2]" />
                      <h3 className="text-sm font-semibold text-[#1B2733]">
                        Запись в 1С через topmd-middlelayer
                      </h3>
                    </div>
                    {catalog && (
                      <Badge variant="default">
                        {catalog.source === "fixtures"
                          ? "1С Фикстуры"
                          : "1С Live"}{" "}
                        · {catalog.timezone}
                      </Badge>
                    )}
                  </div>

                  {bookingError && (
                    <div
                      role="alert"
                      className="mb-3 flex items-start gap-2 rounded-md border border-[#F8C6C6] bg-[#FDE8E8] px-3 py-2 text-xs text-[#B42323]"
                    >
                      <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
                      <span>{bookingError}</span>
                    </div>
                  )}

                  {catalogLoading ? (
                    <div className="flex items-center py-4 text-xs text-[#5A6876]">
                      <Loader2 className="mr-2 h-3.5 w-3.5 animate-spin" />
                      Загружаем врачей и филиалы из 1С...
                    </div>
                  ) : (
                    <form onSubmit={handleBook1C} className="space-y-3">
                      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                        <div className="space-y-1">
                          <label
                            htmlFor="book-doctor"
                            className="block text-xs font-medium text-[#33414E]"
                          >
                            Врач и филиал
                          </label>
                          <select
                            id="book-doctor"
                            value={selectedDoctorId}
                            onChange={(e) => setSelectedDoctorId(e.target.value)}
                            className="flex h-9 w-full rounded-md border border-[#DCE3EA] bg-white px-2.5 text-xs text-[#1B2733] focus:border-[#1769C2] focus:outline-none"
                          >
                            {(catalog?.doctors ?? []).map((doc) => (
                              <option key={doc.id} value={doc.id}>
                                {doc.name} — {doc.specialty} ({doc.branch_name},{" "}
                                {formatKZT(doc.price_kzt)})
                              </option>
                            ))}
                          </select>
                        </div>

                        <div className="space-y-1">
                          <label
                            htmlFor="book-date"
                            className="block text-xs font-medium text-[#33414E]"
                          >
                            Дата приёма (Asia/Almaty)
                          </label>
                          <Input
                            id="book-date"
                            type="date"
                            value={selectedDate}
                            onChange={(e) => setSelectedDate(e.target.value)}
                          />
                        </div>
                      </div>

                      <div className="space-y-1.5">
                        <span className="block text-xs font-medium text-[#33414E]">
                          Свободные слоты
                        </span>
                        {slotsLoading ? (
                          <div className="flex items-center py-2 text-xs text-[#5A6876]">
                            <Loader2 className="mr-2 h-3.5 w-3.5 animate-spin" />
                            Загружаем слоты...
                          </div>
                        ) : slotsData && slotsData.slots.length > 0 ? (
                          <div className="flex flex-wrap gap-1.5">
                            {slotsData.slots.map((slot) => {
                              const isChosen = selectedSlot === slot.start;
                              return (
                                <button
                                  key={slot.start}
                                  type="button"
                                  disabled={!slot.available}
                                  onClick={() => setSelectedSlot(slot.start)}
                                  className={cn(
                                    "rounded-md border px-2.5 py-1 text-xs font-medium transition-colors",
                                    !slot.available
                                      ? "border-[#E6EBF0] bg-[#EEF2F6] text-[#5A6876]/50 line-through cursor-not-allowed"
                                      : isChosen
                                        ? "border-[#1769C2] bg-[#1769C2] text-white cursor-pointer"
                                        : "border-[#DCE3EA] bg-white text-[#1B2733] hover:border-[#1769C2] cursor-pointer",
                                  )}
                                >
                                  {slot.start}
                                </button>
                              );
                            })}
                          </div>
                        ) : (
                          <div className="text-xs text-[#5A6876]">
                            Свободных слотов на выбранную дату нет
                          </div>
                        )}
                      </div>

                      <div className="space-y-1">
                        <label
                          htmlFor="book-comment"
                          className="block text-xs font-medium text-[#33414E]"
                        >
                          Комментарий к записи (опционально)
                        </label>
                        <Input
                          id="book-comment"
                          value={bookingComment}
                          onChange={(e) => setBookingComment(e.target.value)}
                          placeholder="Пожелания пациента для 1С"
                        />
                      </div>

                      <div className="flex items-center justify-end gap-2">
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          onClick={() => setBookingOpen(false)}
                        >
                          Скрыть
                        </Button>
                        <Button
                          type="submit"
                          size="sm"
                          disabled={
                            !selectedSlot || actionBusy === "book-1c"
                          }
                        >
                          {actionBusy === "book-1c"
                            ? "Записываем..."
                            : "Подтвердить запись в 1С"}
                        </Button>
                      </div>
                    </form>
                  )}
                </section>
              )}

              {/* Patient & Lead Details Card */}
              <section className="rounded-lg border border-[#DCE3EA] bg-white p-4">
                <div className="mb-3 flex items-center justify-between gap-2">
                  <h3 className="text-xs font-semibold tracking-wide text-[#5A6876] uppercase">
                    Карточка пациента и заявки
                  </h3>
                  {canEdit && !editingDetails && (
                    <button
                      type="button"
                      onClick={() => setEditingDetails(true)}
                      className="text-xs font-medium text-[#1769C2] hover:underline cursor-pointer"
                    >
                      Редактировать
                    </button>
                  )}
                </div>

                <dl className="grid grid-cols-1 gap-3 text-sm sm:grid-cols-2">
                  <div>
                    <dt className="text-[11px] text-[#5A6876]">Пациент</dt>
                    <dd className="mt-0.5 font-semibold text-[#1B2733]">
                      {displayOrDash(effectiveContact?.display_name)}
                    </dd>
                  </div>
                  <div>
                    <dt className="text-[11px] text-[#5A6876]">
                      Телефон / Контакт
                    </dt>
                    <dd className="mt-0.5 flex items-center gap-1.5 font-medium text-[#1B2733]">
                      <Phone className="h-3.5 w-3.5 text-[#5A6876]" />
                      <span>
                        {displayOrDash(
                          effectiveContact?.phone ||
                            effectiveContact?.ig_username,
                        )}
                      </span>
                    </dd>
                  </div>
                  <div>
                    <dt className="text-[11px] text-[#5A6876]">Филиал</dt>
                    <dd className="mt-0.5 flex items-center gap-1.5 text-[#33414E]">
                      <Building2 className="h-3.5 w-3.5 text-[#5A6876]" />
                      <span>{displayOrDash(effectiveContact?.last_filial)}</span>
                    </dd>
                  </div>
                  <div>
                    <dt className="text-[11px] text-[#5A6876]">
                      Ответственный
                    </dt>
                    <dd className="mt-0.5 flex items-center gap-1.5 text-[#33414E]">
                      <User className="h-3.5 w-3.5 text-[#5A6876]" />
                      <span>{displayOrDash(lead.assignee_label)}</span>
                    </dd>
                  </div>
                  <div>
                    <dt className="text-[11px] text-[#5A6876]">Сумма</dt>
                    <dd className="mt-0.5 font-semibold text-[#1B2733]">
                      {formatKZT(lead.amount_kzt, { zeroAsDash: true })}
                    </dd>
                  </div>
                  <div>
                    <dt className="text-[11px] text-[#5A6876]">Создана</dt>
                    <dd className="mt-0.5 flex items-center gap-1.5 text-xs text-[#5A6876]">
                      <Clock className="h-3.5 w-3.5" />
                      <span>{formatDateTime(lead.created_at)}</span>
                    </dd>
                  </div>
                </dl>

                {/* Need field or inline editor */}
                {editingDetails ? (
                  <form
                    onSubmit={handleSaveDetails}
                    className="mt-4 space-y-3 border-t border-[#E6EBF0] pt-3"
                  >
                    <div className="space-y-1">
                      <label
                        htmlFor="edit-lead-need"
                        className="block text-xs font-medium text-[#33414E]"
                      >
                        Запрос пациента
                      </label>
                      <Textarea
                        id="edit-lead-need"
                        value={editNeed}
                        onChange={(e) => setEditNeed(e.target.value)}
                      />
                    </div>
                    <div className="space-y-1">
                      <label
                        htmlFor="edit-lead-amount"
                        className="block text-xs font-medium text-[#33414E]"
                      >
                        Сумма, ₸
                      </label>
                      <Input
                        id="edit-lead-amount"
                        type="number"
                        min="0"
                        step="500"
                        value={editAmount}
                        onChange={(e) => setEditAmount(e.target.value)}
                      />
                    </div>
                    <div className="flex justify-end gap-2">
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        onClick={() => {
                          setEditingDetails(false);
                          setEditNeed(lead.need);
                          setEditAmount(String(lead.amount_kzt ?? 0));
                        }}
                      >
                        Отмена
                      </Button>
                      <Button
                        type="submit"
                        size="sm"
                        disabled={actionBusy === "save-details"}
                      >
                        Сохранить
                      </Button>
                    </div>
                  </form>
                ) : (
                  <div className="mt-3.5 border-t border-[#E6EBF0] pt-3">
                    <div className="text-[11px] text-[#5A6876]">
                      Запрос пациента
                    </div>
                    <p className="mt-1 text-sm text-[#1B2733]">
                      {displayOrDash(lead.need)}
                    </p>
                  </div>
                )}

                {/* PII Masking & Reveal for topmd_support */}
                {canRevealPII && (
                  <div className="mt-4 border-t border-[#E6EBF0] pt-3">
                    {revealedContact ? (
                      <div className="rounded-md border border-[#B7E4C7] bg-[#E2F4EA] px-3 py-2 text-xs text-[#156B3B]">
                        <div className="font-semibold">
                          PII раскрыто для этой сессии
                        </div>
                        {revealAuditInfo && (
                          <div className="mt-0.5 text-[11px]">
                            {revealAuditInfo}
                          </div>
                        )}
                      </div>
                    ) : effectiveContact?.pii_masked ? (
                      <div className="space-y-2.5">
                        <div className="flex items-center justify-between gap-2">
                          <span className="flex items-center gap-1.5 text-xs text-[#5A6876]">
                            <ShieldAlert className="h-3.5 w-3.5 text-[#C98A00]" />
                            Персональные данные скрыты (PII Masking)
                          </span>
                          {!revealOpen && (
                            <Button
                              type="button"
                              size="xs"
                              variant="outline"
                              onClick={() => setRevealOpen(true)}
                            >
                              <Eye className="h-3.5 w-3.5" />
                              Раскрыть PII
                            </Button>
                          )}
                        </div>

                        {revealOpen && (
                          <form
                            onSubmit={handleRevealPII}
                            className="space-y-2 rounded-md border border-[#DCE3EA] bg-[#F8FAFC] p-3"
                          >
                            {revealError && (
                              <div className="text-xs text-[#B42323]">
                                {revealError}
                              </div>
                            )}
                            <label
                              htmlFor="pii-reveal-reason"
                              className="block text-xs font-medium text-[#33414E]"
                            >
                              Причина раскрытия (пишется в audit_logs) *
                            </label>
                            <Input
                              id="pii-reveal-reason"
                              value={revealReason}
                              onChange={(e) => setRevealReason(e.target.value)}
                              placeholder={`Разбор обращения по заявке ${lead.code}`}
                            />
                            <div className="flex justify-end gap-2">
                              <Button
                                type="button"
                                size="xs"
                                variant="outline"
                                onClick={() => setRevealOpen(false)}
                              >
                                Отмена
                              </Button>
                              <Button
                                type="submit"
                                size="xs"
                                disabled={actionBusy === "reveal-pii"}
                              >
                                {actionBusy === "reveal-pii"
                                  ? "Раскрываем..."
                                  : "Подтвердить раскрытие"}
                              </Button>
                            </div>
                          </form>
                        )}
                      </div>
                    ) : null}
                  </div>
                )}
              </section>

              {/* AI Summary */}
              <section className="rounded-lg border border-[#DCE3EA] bg-[#F8FAFC] p-4">
                <div className="mb-2 flex items-center gap-2">
                  <Sparkles className="h-4 w-4 text-[#1769C2]" />
                  <h3 className="text-xs font-semibold tracking-wide text-[#1B2733] uppercase">
                    Итог разговора (ИИ-сводка)
                  </h3>
                </div>
                <p className="text-sm leading-relaxed text-[#33414E]">
                  {displayOrDash(lead.ai_summary)}
                </p>
              </section>

              {/* Timeline (История) */}
              <section>
                <div className="mb-3 flex items-center justify-between">
                  <h3 className="text-xs font-semibold tracking-wide text-[#5A6876] uppercase">
                    История
                  </h3>
                  <span className="text-xs text-[#5A6876]">
                    {lead.timeline.length} событий
                  </span>
                </div>

                {lead.timeline.length === 0 ? (
                  <div className="rounded-md border border-dashed border-[#DCE3EA] p-4 text-center text-xs text-[#5A6876]">
                    Событий пока нет
                  </div>
                ) : (
                  <ol
                    data-testid="lead-timeline"
                    className="relative space-y-3 border-l-2 border-[#E6EBF0] pl-4"
                  >
                    {lead.timeline.map((event) => {
                      const ActorIcon =
                        event.actor_type === "bot"
                          ? Bot
                          : event.actor_type === "operator"
                            ? User
                            : Cpu;
                      const actorLabel =
                        event.actor_type === "bot"
                          ? "Бот"
                          : event.actor_type === "operator"
                            ? "Оператор"
                            : "Система";

                      return (
                        <li
                          key={event.id}
                          className="relative rounded-md border border-[#E6EBF0] bg-white p-3"
                        >
                          <span className="absolute top-3.5 -left-[23px] flex h-3 w-3 items-center justify-center rounded-full border-2 border-white bg-[#1769C2]" />
                          <div className="flex items-center justify-between gap-2">
                            <span className="flex items-center gap-1.5 text-xs font-semibold text-[#1B2733]">
                              <ActorIcon className="h-3.5 w-3.5 text-[#1769C2]" />
                              {event.kind}
                            </span>
                            <span className="shrink-0 text-[11px] text-[#5A6876]">
                              {formatDateTime(event.created_at)}
                            </span>
                          </div>
                          {event.body && (
                            <p className="mt-1 text-xs leading-relaxed text-[#33414E]">
                              {event.body}
                            </p>
                          )}
                          <div className="mt-1.5 text-[10px] font-medium text-[#5A6876]">
                            {actorLabel}
                          </div>
                        </li>
                      );
                    })}
                  </ol>
                )}
              </section>
            </div>
          ) : null}
        </div>
      </aside>
    </div>
  );
}
