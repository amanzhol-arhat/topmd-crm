import {
  AlertCircle,
  Bot,
  Building2,
  Calendar,
  CalendarCheck2,
  CalendarClock,
  CalendarX2,
  Check,
  CheckCircle2,
  CheckSquare,
  Clock,
  Cpu,
  Eye,
  Loader2,
  Phone,
  PhoneOff,
  Play,
  SearchX,
  ShieldAlert,
  Sparkles,
  User,
  UserRound,
  X,
} from "lucide-react";
import { useCallback, useEffect, useState, type FormEvent } from "react";
import { ConfirmLeaveDoneDialog } from "@/components/leads/ConfirmLeaveDoneDialog";
import { LeadOperatorPanel } from "@/components/leads/LeadOperatorPanel";
import { useStaffOptions } from "@/components/leads/useStaffOptions";
import { CreateTaskModal } from "@/components/tasks/CreateTaskModal";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Input, Textarea } from "@/components/ui/input";
import {
  ApiError,
  bookLeadIn1C,
  cancelLeadBooking,
  fetch1CCatalog,
  fetch1CSlots,
  getLead,
  listProjects,
  listStaffUsers,
  markLeadDone,
  markLeadNoCall,
  rescheduleLeadBooking,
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
import {
  formatRevealCountdown,
  getRevealedContact,
  saveRevealedContact,
} from "@/lib/piiRevealCache";
import { buildPath, navigate } from "@/lib/router";
import { cn } from "@/lib/utils";
import {
  CHANNELS,
  REFUSAL_REASON_LABELS,
  STAGES,
  type CatalogResponse,
  type ContactDTO,
  type LeadDetailDTO,
  type LeadStageId,
  type ProjectDTO,
  type SlotsResponse,
  type StaffUserDTO,
  type UserProfile,
} from "@/types/crm";

interface LeadDrawerProps {
  /** Lead UUID or code (L-1041): GET /api/leads/{id} accepts both. */
  leadId: string | null;
  organizationId?: string;
  user: UserProfile;
  refreshTick?: number;
  onClose: () => void;
  onLeadUpdated: (lead: LeadDetailDTO) => void;
}

type BookingPanelMode = "book" | "reschedule" | null;

type LeaveDoneTarget =
  | { kind: "stage"; stageId: Exclude<LeadStageId, "done"> }
  | { kind: "take"; stageId: "work" }
  | { kind: "nocall"; stageId: "nocall" };

interface ActiveBookingDetails {
  doctorName?: string;
  branchName?: string;
  date?: string;
  time?: string;
}

function extractActiveBookingDetails(
  lead: LeadDetailDTO | null,
): ActiveBookingDetails | null {
  if (!lead?.external_ref) return null;
  const ref = lead.external_ref.trim();
  if (!ref) return null;

  for (let i = lead.timeline.length - 1; i >= 0; i--) {
    const meta = lead.timeline[i].metadata;
    if (!meta || typeof meta !== "object") continue;
    if (meta.external_ref !== ref) continue;
    const doctorName =
      typeof meta.doctor_name === "string" && meta.doctor_name.trim()
        ? meta.doctor_name.trim()
        : undefined;
    const branchName =
      typeof meta.branch_name === "string" && meta.branch_name.trim()
        ? meta.branch_name.trim()
        : undefined;
    const date =
      typeof meta.date === "string" && meta.date.trim()
        ? meta.date.trim()
        : undefined;
    const time =
      typeof meta.time === "string" && meta.time.trim()
        ? meta.time.trim()
        : undefined;
    if (doctorName || date || time) {
      return { doctorName, branchName, date, time };
    }
  }
  return null;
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
  const [notFound, setNotFound] = useState(false);
  const [actionBusy, setActionBusy] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  // Editable fields (amount & need)
  const [editingDetails, setEditingDetails] = useState(false);
  const [editNeed, setEditNeed] = useState("");
  const [editAmount, setEditAmount] = useState("");

  // 1C Booking & Reschedule state
  const [bookingMode, setBookingMode] = useState<BookingPanelMode>(null);
  const [catalog, setCatalog] = useState<CatalogResponse | null>(null);
  const [catalogLoading, setCatalogLoading] = useState(false);
  const [selectedDoctorId, setSelectedDoctorId] = useState("");
  const [selectedDate, setSelectedDate] = useState(() => getAlmatyDateString(1));
  const [slotsData, setSlotsData] = useState<SlotsResponse | null>(null);
  const [slotsLoading, setSlotsLoading] = useState(false);
  const [selectedSlot, setSelectedSlot] = useState("");
  const [bookingComment, setBookingComment] = useState("");
  const [rescheduleReason, setRescheduleReason] = useState("");
  const [bookingError, setBookingError] = useState<string | null>(null);

  // 1C Cancel modal state
  const [cancelModalOpen, setCancelModalOpen] = useState(false);
  const [cancelReason, setCancelReason] = useState("");
  const [cancelError, setCancelError] = useState<string | null>(null);

  // Confirmation when leaving "done" stage
  const [leaveDoneTarget, setLeaveDoneTarget] =
    useState<LeaveDoneTarget | null>(null);
  const [leaveDoneError, setLeaveDoneError] = useState<string | null>(null);

  // Confirmation for marking "Записан вне 1С"
  const [manualDoneModalOpen, setManualDoneModalOpen] = useState(false);
  const [manualDoneNote, setManualDoneNote] = useState("");

  // Quick-create task bound to this lead (CRM-20)
  const [createTaskOpen, setCreateTaskOpen] = useState(false);
  const [taskProjects, setTaskProjects] = useState<ProjectDTO[]>([]);
  const [taskStaff, setTaskStaff] = useState<StaffUserDTO[]>([]);

  // PII Reveal state (topmd_support)
  const [revealOpen, setRevealOpen] = useState(false);
  const [revealReason, setRevealReason] = useState("");
  const [revealedContact, setRevealedContact] = useState<ContactDTO | null>(null);
  const [revealAuditInfo, setRevealAuditInfo] = useState<string | null>(null);
  const [revealRemainingSec, setRevealRemainingSec] = useState<number | null>(null);
  const [revealError, setRevealError] = useState<string | null>(null);

  const canEdit =
    user.role === "clinic_operator" || user.role === "clinic_admin";
  const canRevealPII = user.role === "topmd_support";
  const staffOptions = useStaffOptions(user);
  const bookingOpen = bookingMode !== null;

  useEffect(() => {
    if (!createTaskOpen || !canEdit) return;
    let active = true;
    Promise.all([
      listProjects().catch(() => [] as ProjectDTO[]),
      listStaffUsers().catch(() => [] as StaffUserDTO[]),
    ]).then(([projItems, staffItems]) => {
      if (!active) return;
      setTaskProjects(projItems);
      setTaskStaff(staffItems);
    });
    return () => {
      active = false;
    };
  }, [createTaskOpen, canEdit]);

  const loadLead = useCallback(async (id: string) => {
    setLoading(true);
    setError(null);
    setNotice(null);
    setBookingMode(null);
    setBookingError(null);
    setRescheduleReason("");
    setCancelModalOpen(false);
    setCancelReason("");
    setCancelError(null);
    setLeaveDoneTarget(null);
    setLeaveDoneError(null);
    setManualDoneModalOpen(false);
    setManualDoneNote("");
    setEditingDetails(false);
    setRevealOpen(false);
    setRevealReason("");
    setRevealedContact(null);
    setRevealAuditInfo(null);
    setRevealRemainingSec(null);
    setRevealError(null);

    setNotFound(false);
    try {
      const detail = await getLead(id, organizationId);
      setLead(detail);
      setEditNeed(detail.need);
      setEditAmount(String(detail.amount_kzt ?? 0));
      if (canRevealPII) {
        const cached = getRevealedContact(
          user.id,
          detail.organization_id,
          detail.contact.id,
        );
        if (cached) {
          setRevealedContact(cached.contact);
          setRevealAuditInfo(cached.auditInfo);
          setRevealRemainingSec(cached.remainingSec);
        }
      }
    } catch (err) {
      // A deep link to a lead of another clinic or a non-existent code is a 404
      // (tenant isolation on the backend); a malformed reference is a 400.
      setNotFound(
        err instanceof ApiError && (err.status === 404 || err.status === 400),
      );
      setError(
        err instanceof ApiError
          ? err.message
          : "Не удалось загрузить карточку заявки",
      );
      setLead(null);
    } finally {
      setLoading(false);
    }
  }, [organizationId, canRevealPII, user.id]);

  // Live 15-minute countdown timer for PII reveal (CRM-23).
  useEffect(() => {
    if (!canRevealPII || !lead || !revealedContact) return;
    const syncTimer = () => {
      const cached = getRevealedContact(
        user.id,
        lead.organization_id,
        lead.contact.id,
      );
      if (!cached) {
        setRevealedContact(null);
        setRevealAuditInfo(null);
        setRevealRemainingSec(null);
        return;
      }
      setRevealRemainingSec(cached.remainingSec);
    };
    const id = window.setInterval(syncTimer, 1000);
    return () => window.clearInterval(id);
  }, [canRevealPII, lead, revealedContact, user.id]);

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
      if (
        e.key === "Escape" &&
        !leaveDoneTarget &&
        !cancelModalOpen &&
        !manualDoneModalOpen
      ) {
        onClose();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [leadId, onClose, leaveDoneTarget, cancelModalOpen, manualDoneModalOpen]);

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

  const has1CBooking = Boolean(lead?.external_ref && lead.external_ref.trim() !== "");
  const activeBookingDetails = extractActiveBookingDetails(lead);

  const applyStageChange = async (stageId: LeadStageId) => {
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

  const handleStageChange = async (stageId: LeadStageId) => {
    if (!lead || !canEdit || lead.status === stageId) return;
    if (lead.status === "done" && stageId !== "done") {
      setLeaveDoneError(null);
      setLeaveDoneTarget({ kind: "stage", stageId });
      return;
    }
    if (stageId === "done" && !has1CBooking) {
      setManualDoneNote("");
      setManualDoneModalOpen(true);
      return;
    }
    await applyStageChange(stageId);
  };

  const executeQuickAction = async (kind: "take" | "nocall") => {
    if (!lead || !canEdit) return;
    setActionBusy(kind);
    setError(null);
    setNotice(null);
    try {
      const updated =
        kind === "take"
          ? await takeLead(lead.id)
          : await markLeadNoCall(lead.id);
      applyUpdate(
        updated,
        kind === "take"
          ? "Заявка взята в работу"
          : "Отмечено: «Не дозвонились»",
      );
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

  const handleQuickAction = async (kind: "take" | "nocall") => {
    if (!lead || !canEdit) return;
    if (lead.status === "done") {
      setLeaveDoneError(null);
      setLeaveDoneTarget(
        kind === "take"
          ? { kind: "take", stageId: "work" }
          : { kind: "nocall", stageId: "nocall" },
      );
      return;
    }
    await executeQuickAction(kind);
  };

  const handleConfirmManualDone = async (e: FormEvent) => {
    e.preventDefault();
    if (!lead || !canEdit) return;
    setActionBusy("done");
    setError(null);
    setNotice(null);
    try {
      const updated = await markLeadDone(lead.id, {
        note: manualDoneNote.trim() || undefined,
      });
      setManualDoneModalOpen(false);
      setManualDoneNote("");
      applyUpdate(updated, "Статус изменён на «Записан» (вне 1С)");
    } catch (err) {
      setError(
        err instanceof ApiError
          ? err.message
          : "Не удалось изменить статус заявки",
      );
    } finally {
      setActionBusy(null);
    }
  };

  const handleLeaveDoneStageOnly = async () => {
    if (!lead || !leaveDoneTarget) return;
    const target = leaveDoneTarget;
    setLeaveDoneError(null);
    setActionBusy("leave-done");
    setError(null);
    setNotice(null);
    try {
      if (target.kind === "take") {
        const updated = await takeLead(lead.id);
        setLeaveDoneTarget(null);
        applyUpdate(updated, "Заявка взята в работу (запись в 1С сохранена)");
      } else if (target.kind === "nocall") {
        const updated = await markLeadNoCall(lead.id);
        setLeaveDoneTarget(null);
        applyUpdate(
          updated,
          "Отмечено: «Не дозвонились» (запись в 1С сохранена)",
        );
      } else {
        const updated = await updateLead(lead.id, { status: target.stageId });
        setLeaveDoneTarget(null);
        applyUpdate(updated, "Этап заявки обновлён");
      }
    } catch (err) {
      setLeaveDoneError(
        err instanceof ApiError ? err.message : "Не удалось обновить этап",
      );
    } finally {
      setActionBusy(null);
    }
  };

  const handleLeaveDoneCancel1C = async (reason: string) => {
    if (!lead || !leaveDoneTarget) return;
    setLeaveDoneError(null);
    setActionBusy("leave-done");
    setError(null);
    setNotice(null);
    try {
      const res = await cancelLeadBooking(lead.id, {
        reason: reason || undefined,
        target_status: leaveDoneTarget.stageId,
      });
      setLeaveDoneTarget(null);
      setBookingMode(null);
      applyUpdate(
        res.lead,
        `Запись в 1С (${res.cancelled_external_ref}) отменена, этап обновлён`,
      );
    } catch (err) {
      setLeaveDoneError(
        err instanceof ApiError
          ? err.message
          : "Не удалось отменить запись в 1С",
      );
    } finally {
      setActionBusy(null);
    }
  };

  const handleCancel1CBooking = async (e: FormEvent) => {
    e.preventDefault();
    if (!lead || !canEdit || !has1CBooking) return;
    setActionBusy("cancel-1c");
    setCancelError(null);
    setNotice(null);
    try {
      const res = await cancelLeadBooking(lead.id, {
        reason: cancelReason.trim() || undefined,
      });
      setCancelModalOpen(false);
      setCancelReason("");
      setBookingMode(null);
      applyUpdate(
        res.lead,
        `Запись в 1С (${res.cancelled_external_ref}) отменена`,
      );
    } catch (err) {
      setCancelError(
        err instanceof ApiError
          ? err.message
          : "Не удалось отменить запись в 1С",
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

  const handleBookOrReschedule1C = async (e: FormEvent) => {
    e.preventDefault();
    if (!lead || !canEdit || !bookingMode || !selectedDoctorId || !selectedDate || !selectedSlot) {
      setBookingError("Выберите врача, дату и свободный слот");
      return;
    }
    const isReschedule = bookingMode === "reschedule";
    setActionBusy(isReschedule ? "reschedule-1c" : "book-1c");
    setBookingError(null);
    setNotice(null);
    try {
      const doctor = catalog?.doctors.find((d) => d.id === selectedDoctorId);
      const commonPayload = {
        doctor_id: selectedDoctorId,
        branch_id: doctor?.branch_id,
        date: selectedDate,
        time: selectedSlot,
        comment: bookingComment.trim() || undefined,
        amount_kzt:
          lead.amount_kzt > 0 ? lead.amount_kzt : doctor?.price_kzt,
      };

      if (isReschedule) {
        const res = await rescheduleLeadBooking(lead.id, {
          ...commonPayload,
          reason: rescheduleReason.trim() || undefined,
        });
        setBookingMode(null);
        setBookingComment("");
        setRescheduleReason("");
        const refLabel = res.booking.externalRef || res.booking.appointmentId || "";
        applyUpdate(
          res.lead,
          refLabel
            ? `Запись перенесена в 1С (${res.previous_external_ref} → ${refLabel})`
            : "Запись перенесена в 1С",
        );
      } else {
        const res = await bookLeadIn1C(lead.id, commonPayload);
        setBookingMode(null);
        setBookingComment("");
        const refLabel = res.booking.externalRef || res.booking.appointmentId || "";
        applyUpdate(
          res.lead,
          refLabel
            ? `Пациент записан в 1С (${refLabel})`
            : "Пациент записан в 1С",
        );
      }
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.previousCancelled) {
          // Old appointment was cancelled in 1C, but the new slot failed — refresh lead state immediately.
          try {
            const refreshed = await getLead(lead.id, organizationId);
            applyUpdate(refreshed);
            setBookingMode("book");
          } catch {
            // Keep UI interactive even if background refresh fails.
          }
          const baseErr =
            err.status === 504 || err.code === "book_timeout_uncertain"
              ? "таймаут ответа 1С — проверьте расписание в 1С перед повторной отправкой"
              : err.message;
          setBookingError(
            `Предыдущая запись (${err.cancelledExternalRef || "1С"}) отменена, но новую создать не удалось: ${baseErr}.`,
          );
        } else if (err.code === "already_booked") {
          setBookingError(err.message);
          try {
            const refreshed = await getLead(lead.id, organizationId);
            applyUpdate(refreshed);
            setBookingMode(null);
          } catch {
            // Ignore reload error.
          }
        } else if (err.status === 504 || err.code === "book_timeout_uncertain") {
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
        setBookingError(
          isReschedule ? "Ошибка переноса записи в 1С" : "Ошибка записи в 1С",
        );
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
      const auditInfo = `Зафиксировано в журнале доступа (${result.audit_log.action}, ${formatDateTime(result.audit_log.created_at)})`;
      const saved = saveRevealedContact(user.id, result.contact, auditInfo);
      setRevealedContact(result.contact);
      setRevealAuditInfo(auditInfo);
      setRevealRemainingSec(
        Math.ceil(Math.max(0, saved.expiresAt - Date.now()) / 1000),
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
      className="fixed inset-0 z-40 flex justify-end bg-sidebar/35 backdrop-blur-[1px]"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <aside
        data-testid="lead-drawer"
        role="dialog"
        aria-modal="true"
        aria-label={lead ? `Карточка заявки ${lead.code}` : "Карточка заявки"}
        className="flex h-full w-full max-w-[600px] flex-col border-l border-primary/20 bg-surface shadow-2xl"
      >
        {/* Drawer Header */}
        <div className="flex shrink-0 items-center justify-between gap-3 border-b border-divider px-5 py-4">
          <div className="flex min-w-0 items-center gap-2.5">
            <h2 className="font-mono text-base font-bold text-ink tabular-nums">
              {lead ? lead.code : notFound ? leadId : "Загрузка..."}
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
              <span className="truncate text-xs text-muted">
                {lead.lead_type}
              </span>
            )}
            {lead?.external_ref && (
              <Badge variant="success" className="gap-1 font-mono">
                <CalendarCheck2 className="h-3 w-3" />
                {lead.external_ref}
              </Badge>
            )}
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Закрыть карточку"
            className="rounded-full p-1.5 text-muted transition-colors hover:bg-surface-subtle hover:text-ink cursor-pointer"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        {/* Drawer Body */}
        <div className="flex-1 overflow-y-auto p-5">
          {loading && !lead ? (
            <div className="flex items-center justify-center py-16 text-sm text-muted">
              <Loader2 className="mr-2 h-4 w-4 animate-spin text-primary" />
              Загружаем карточку заявки...
            </div>
          ) : notFound && !lead ? (
            <div
              data-testid="lead-not-found"
              className="flex flex-col items-center gap-3 py-16 text-center"
            >
              <SearchX className="h-8 w-8 text-muted" />
              <div className="text-base font-semibold text-ink">
                Заявка не найдена
              </div>
              <p className="max-w-sm text-sm text-muted">
                Заявки <span className="font-mono">{leadId}</span> нет среди заявок
                вашей клиники: она удалена, в
                ссылке опечатка или заявка принадлежит другой клинике.
              </p>
              <Button variant="outline" size="sm" onClick={onClose}>
                К списку заявок
              </Button>
            </div>
          ) : error && !lead ? (
            <div className="flex items-start gap-2 rounded-md border border-danger-border bg-danger-bg p-3 text-sm text-danger-strong">
              <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
              <span>{error}</span>
            </div>
          ) : lead ? (
            <div className="space-y-5">
              {/* Alerts / Notices */}
              {error && (
                <div
                  role="alert"
                  className="flex items-start gap-2 rounded-md border border-danger-border bg-danger-bg px-3 py-2 text-xs text-danger-strong"
                >
                  <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
                  <span>{error}</span>
                </div>
              )}
              {notice && (
                <div className="flex items-center gap-2 rounded-md border border-success-border bg-success-bg px-3 py-2 text-xs font-medium text-success-strong">
                  <CheckCircle2 className="h-4 w-4 shrink-0" />
                  <span>{notice}</span>
                </div>
              )}

              {/* Stage Switcher */}
              <section>
                <div className="mb-2 text-[11px] font-semibold tracking-widest text-muted uppercase">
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
                              }
                            : undefined
                        }
                        className={cn(
                          "rounded-full border px-2 py-1.5 text-center text-[11.5px] font-medium transition-colors",
                          active
                            ? "text-white shadow-xs"
                            : "border-primary/20 bg-surface text-body hover:bg-surface-subtle",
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
                <section
                  className={cn(
                    "grid gap-2 rounded-2xl border border-primary/15 bg-surface-subtle p-3",
                    !has1CBooking && lead.status === "done"
                      ? "grid-cols-1 sm:grid-cols-3"
                      : "grid-cols-1 sm:grid-cols-2",
                  )}
                >
                  <Button
                    size="sm"
                    variant="default"
                    disabled={actionBusy !== null}
                    onClick={() => void handleQuickAction("take")}
                    className="w-full"
                  >
                    <Play className="h-3.5 w-3.5" />
                    Взять в работу
                  </Button>

                  {!has1CBooking && (
                    <Button
                      size="sm"
                      variant={bookingMode === "book" ? "subtle" : "outline"}
                      disabled={actionBusy !== null}
                      onClick={() => {
                        setBookingError(null);
                        setBookingMode((prev) => (prev === "book" ? null : "book"));
                      }}
                      className="w-full border-primary/40 text-primary hover:bg-primary-soft"
                    >
                      <Calendar className="h-3.5 w-3.5" />
                      Записать в 1С
                    </Button>
                  )}

                  <Button
                    size="sm"
                    variant="outline"
                    disabled={actionBusy !== null}
                    onClick={() => void handleQuickAction("nocall")}
                    className="w-full"
                  >
                    <PhoneOff className="h-3.5 w-3.5" />
                    Не дозвонились
                  </Button>

                  {!has1CBooking && lead.status !== "done" && (
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={actionBusy !== null}
                      onClick={() => {
                        setManualDoneNote("");
                        setManualDoneModalOpen(true);
                      }}
                      className="w-full border-success/40 text-success-strong hover:bg-success-subtle"
                    >
                      <Check className="h-3.5 w-3.5" />
                      Записан вне 1С
                    </Button>
                  )}

                  <Button
                    size="sm"
                    variant="outline"
                    data-testid="lead-create-task-btn"
                    disabled={actionBusy !== null}
                    onClick={() => setCreateTaskOpen(true)}
                    className="w-full"
                  >
                    <CheckSquare className="h-3.5 w-3.5" />
                    Задача
                  </Button>
                </section>
              )}

              {/* CRM-19: responsible, callback, refusal reason, comments */}
              {canEdit && (
                <LeadOperatorPanel
                  lead={lead}
                  staff={staffOptions}
                  has1CBooking={has1CBooking}
                  busy={actionBusy !== null}
                  onBusyChange={(busy) => setActionBusy(busy ? "operator" : null)}
                  onUpdated={(updated, msg) => {
                    setError(null);
                    applyUpdate(updated, msg);
                  }}
                  onError={(msg) => {
                    setNotice(null);
                    setError(msg);
                  }}
                />
              )}

              {/* Active 1C Booking Info & Actions */}
              {has1CBooking && (
                <section
                  data-testid="active-1c-booking"
                  className="space-y-3 rounded-2xl border border-success-border bg-success-subtle/80 p-4 text-xs text-success-strong shadow-2xs"
                >
                  <div className="flex items-start gap-2 min-w-0">
                    <CalendarCheck2 className="mt-0.5 h-4 w-4 shrink-0" />
                    <div className="min-w-0">
                      <div className="font-semibold">
                        Активная запись в 1С: {lead.external_ref}
                      </div>
                      {activeBookingDetails && (
                        <div className="mt-0.5 text-[11px] text-success-strong/90">
                          {[
                            activeBookingDetails.doctorName,
                            activeBookingDetails.branchName
                              ? `(${activeBookingDetails.branchName})`
                              : null,
                            activeBookingDetails.date && activeBookingDetails.time
                              ? `${activeBookingDetails.date} ${activeBookingDetails.time}`
                              : activeBookingDetails.date,
                          ]
                            .filter(Boolean)
                            .join(" · ")}
                        </div>
                      )}
                      {canEdit && (
                        <div className="mt-0.5 text-[11px] text-body">
                          Повторная запись заблокирована: перенесите или отмените
                          текущую запись.
                        </div>
                      )}
                    </div>
                  </div>

                  {canEdit && (
                    <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                      <Button
                        size="sm"
                        variant={bookingMode === "reschedule" ? "subtle" : "outline"}
                        disabled={actionBusy !== null}
                        onClick={() => {
                          setBookingError(null);
                          setBookingMode((prev) =>
                            prev === "reschedule" ? null : "reschedule",
                          );
                        }}
                        className="w-full border-primary/40 bg-surface text-primary hover:bg-primary-soft"
                      >
                        <CalendarClock className="h-3.5 w-3.5" />
                        Перенести
                      </Button>
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={actionBusy !== null}
                        onClick={() => {
                          setCancelReason("");
                          setCancelError(null);
                          setCancelModalOpen(true);
                        }}
                        className="w-full border-danger/40 bg-surface text-danger-strong hover:bg-danger-bg"
                      >
                        <CalendarX2 className="h-3.5 w-3.5" />
                        Отменить запись
                      </Button>
                    </div>
                  )}
                </section>
              )}

              {/* 1C Booking / Reschedule Panel */}
              {canEdit && bookingMode && (
                <section
                  data-testid="booking-1c-panel"
                  className="rounded-2xl border border-primary/25 bg-primary-tint p-4 shadow-2xs"
                >
                  <div className="mb-3 flex items-center justify-between">
                    <div className="flex items-center gap-2">
                      {bookingMode === "reschedule" ? (
                        <CalendarClock className="h-4 w-4 text-primary" />
                      ) : (
                        <CalendarCheck2 className="h-4 w-4 text-primary" />
                      )}
                      <h3 className="text-sm font-semibold text-ink">
                        {bookingMode === "reschedule"
                          ? `Перенос записи в 1С (${lead.external_ref})`
                          : "Запись в 1С через topmd-middlelayer"}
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

                  {bookingMode === "reschedule" && (
                    <p className="mb-3 text-xs text-body">
                      Текущая запись <strong>{lead.external_ref}</strong> будет
                      отменена в 1С, и сразу создастся новая на выбранного врача
                      и время.
                    </p>
                  )}

                  {bookingError && (
                    <div
                      role="alert"
                      className="mb-3 flex items-start gap-2 rounded-md border border-danger-border bg-danger-bg px-3 py-2 text-xs text-danger-strong"
                    >
                      <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
                      <span>{bookingError}</span>
                    </div>
                  )}

                  {catalogLoading ? (
                    <div className="flex items-center py-4 text-xs text-muted">
                      <Loader2 className="mr-2 h-3.5 w-3.5 animate-spin" />
                      Загружаем врачей и филиалы из 1С...
                    </div>
                  ) : (
                    <form onSubmit={handleBookOrReschedule1C} className="space-y-3">
                      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                        <div className="space-y-1">
                          <label
                            htmlFor="book-doctor"
                            className="block text-xs font-medium text-body"
                          >
                            Врач и филиал
                          </label>
                          <select
                            id="book-doctor"
                            value={selectedDoctorId}
                            onChange={(e) => setSelectedDoctorId(e.target.value)}
                            className="flex h-9 w-full rounded-xl border border-default bg-surface px-2.5 text-xs text-ink focus:border-primary focus:outline-none"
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
                            className="block text-xs font-medium text-body"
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
                        <span className="block text-xs font-medium text-body">
                          Свободные слоты
                        </span>
                        {slotsLoading ? (
                          <div className="flex items-center py-2 text-xs text-muted">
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
                                    "rounded-full border px-3 py-1 font-mono text-xs font-medium tabular-nums transition-colors",
                                    !slot.available
                                      ? "border-divider bg-page text-muted/50 line-through cursor-not-allowed"
                                      : isChosen
                                        ? "border-primary bg-primary text-white cursor-pointer"
                                        : "border-primary/20 bg-surface text-ink hover:border-primary cursor-pointer",
                                  )}
                                >
                                  {slot.start}
                                </button>
                              );
                            })}
                          </div>
                        ) : (
                          <div className="text-xs text-muted">
                            Свободных слотов на выбранную дату нет
                          </div>
                        )}
                      </div>

                      {bookingMode === "reschedule" && (
                        <div className="space-y-1">
                          <label
                            htmlFor="reschedule-reason"
                            className="block text-xs font-medium text-body"
                          >
                            Причина переноса (опционально)
                          </label>
                          <Input
                            id="reschedule-reason"
                            value={rescheduleReason}
                            onChange={(e) => setRescheduleReason(e.target.value)}
                            placeholder="Например: пациент попросил другое время"
                          />
                        </div>
                      )}

                      <div className="space-y-1">
                        <label
                          htmlFor="book-comment"
                          className="block text-xs font-medium text-body"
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
                          onClick={() => setBookingMode(null)}
                        >
                          Скрыть
                        </Button>
                        <Button
                          type="submit"
                          size="sm"
                          disabled={
                            !selectedSlot ||
                            actionBusy === "book-1c" ||
                            actionBusy === "reschedule-1c"
                          }
                        >
                          {bookingMode === "reschedule"
                            ? actionBusy === "reschedule-1c"
                              ? "Переносим..."
                              : "Подтвердить перенос"
                            : actionBusy === "book-1c"
                              ? "Записываем..."
                              : "Подтвердить запись в 1С"}
                        </Button>
                      </div>
                    </form>
                  )}
                </section>
              )}

              {/* Patient & Lead Details Card */}
              <section className="rounded-2xl border border-primary/20 bg-surface p-4 shadow-sm">
                <div className="mb-3 flex items-center justify-between gap-2">
                  <h3 className="text-[11px] font-semibold tracking-widest text-muted uppercase">
                    Карточка пациента и заявки
                  </h3>
                  {canEdit && !editingDetails && (
                    <button
                      type="button"
                      onClick={() => setEditingDetails(true)}
                      className="text-xs font-medium text-primary hover:underline cursor-pointer"
                    >
                      Редактировать
                    </button>
                  )}
                </div>

                <dl className="grid grid-cols-1 gap-3 text-sm sm:grid-cols-2">
                  <div>
                    <dt className="text-[11px] text-muted">Пациент</dt>
                    <dd className="mt-0.5 font-semibold text-ink">
                      {displayOrDash(effectiveContact?.display_name)}
                    </dd>
                    {lead.contact_id && (
                      <button
                        type="button"
                        onClick={() =>
                          navigate(
                            buildPath(["contacts", lead.contact_id], {
                              org: canRevealPII ? lead.organization_id : null,
                            }),
                          )
                        }
                        className="mt-1 inline-flex items-center gap-1 text-xs font-medium text-primary hover:underline cursor-pointer"
                      >
                        <UserRound className="h-3.5 w-3.5" />
                        Карточка пациента
                      </button>
                    )}
                  </div>
                  <div>
                    <dt className="text-[11px] text-muted">
                      Телефон / Контакт
                    </dt>
                    <dd className="mt-0.5 flex items-center gap-1.5 font-medium text-ink">
                      <Phone className="h-3.5 w-3.5 text-muted" />
                      <span>
                        {displayOrDash(
                          effectiveContact?.phone ||
                            effectiveContact?.ig_username,
                        )}
                      </span>
                    </dd>
                  </div>
                  <div>
                    <dt className="text-[11px] text-muted">Филиал</dt>
                    <dd className="mt-0.5 flex items-center gap-1.5 text-body">
                      <Building2 className="h-3.5 w-3.5 text-muted" />
                      <span>{displayOrDash(effectiveContact?.last_filial)}</span>
                    </dd>
                  </div>
                  <div>
                    <dt className="text-[11px] text-muted">
                      Ответственный
                    </dt>
                    <dd className="mt-0.5 flex items-center gap-1.5 text-body">
                      <User className="h-3.5 w-3.5 text-muted" />
                      <span>{displayOrDash(lead.assignee_label)}</span>
                    </dd>
                  </div>
                  {lead.status === "cb" && lead.callback_at && (
                    <div>
                      <dt className="text-[11px] text-muted">Перезвонить</dt>
                      <dd className="mt-0.5 font-mono text-body tabular-nums">
                        {formatDateTime(lead.callback_at)}
                      </dd>
                    </div>
                  )}
                  {lead.status === "ref" && lead.refusal_reason && (
                    <div>
                      <dt className="text-[11px] text-muted">Причина отказа</dt>
                      <dd
                        data-testid="lead-refusal-reason"
                        className="mt-0.5 text-body"
                      >
                        {REFUSAL_REASON_LABELS[lead.refusal_reason]}
                      </dd>
                    </div>
                  )}
                  <div>
                    <dt className="text-[11px] text-muted">Сумма</dt>
                    <dd className="mt-0.5 font-mono font-semibold text-ink tabular-nums">
                      {formatKZT(lead.amount_kzt, { zeroAsDash: true })}
                    </dd>
                  </div>
                  <div>
                    <dt className="text-[11px] text-muted">Создана</dt>
                    <dd className="mt-0.5 flex items-center gap-1.5 font-mono text-xs text-muted tabular-nums">
                      <Clock className="h-3.5 w-3.5" />
                      <span>{formatDateTime(lead.created_at)}</span>
                    </dd>
                  </div>
                </dl>

                {/* Need field or inline editor */}
                {editingDetails ? (
                  <form
                    onSubmit={handleSaveDetails}
                    className="mt-4 space-y-3 border-t border-divider pt-3"
                  >
                    <div className="space-y-1">
                      <label
                        htmlFor="edit-lead-need"
                        className="block text-xs font-medium text-body"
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
                        className="block text-xs font-medium text-body"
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
                  <div className="mt-3.5 border-t border-divider pt-3">
                    <div className="text-[11px] text-muted">
                      Запрос пациента
                    </div>
                    <p className="mt-1 text-sm text-ink">
                      {displayOrDash(lead.need)}
                    </p>
                  </div>
                )}

                {/* PII Masking & Reveal for topmd_support */}
                {canRevealPII && (
                  <div className="mt-4 border-t border-divider pt-3">
                    {revealedContact ? (
                      <div className="rounded-md border border-success-border bg-success-bg px-3 py-2 text-xs text-success-strong">
                        <div className="flex items-center justify-between gap-2 font-semibold">
                          <span>PII раскрыто для этой сессии</span>
                          {revealRemainingSec !== null && (
                            <span
                              data-testid="pii-reveal-timer"
                              className="rounded-full bg-surface/80 px-2 py-0.5 font-mono text-[11px] font-medium text-success-strong tabular-nums"
                            >
                              Скроется через {formatRevealCountdown(revealRemainingSec)}
                            </span>
                          )}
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
                          <span className="flex items-center gap-1.5 text-xs text-muted">
                            <ShieldAlert className="h-3.5 w-3.5 text-warning" />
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
                            className="space-y-2 rounded-md border border-default bg-surface-subtle p-3"
                          >
                            {revealError && (
                              <div className="text-xs text-danger-strong">
                                {revealError}
                              </div>
                            )}
                            <label
                              htmlFor="pii-reveal-reason"
                              className="block text-xs font-medium text-body"
                            >
                              Причина раскрытия (записывается в журнал доступа) *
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
              <section className="rounded-2xl border border-primary/20 bg-surface-subtle p-4">
                <div className="mb-2 flex items-center gap-2">
                  <Sparkles className="h-4 w-4 text-primary" />
                  <h3 className="text-[11px] font-semibold tracking-widest text-ink uppercase">
                    Итог разговора (ИИ-сводка)
                  </h3>
                </div>
                <p className="text-sm leading-relaxed text-body">
                  {displayOrDash(lead.ai_summary)}
                </p>
              </section>

              {/* Timeline (История) */}
              <section>
                <div className="mb-3 flex items-center justify-between">
                  <h3 className="text-[11px] font-semibold tracking-widest text-muted uppercase">
                    История
                  </h3>
                  <span className="font-mono text-xs text-muted tabular-nums">
                    {lead.timeline.length} событий
                  </span>
                </div>

                {lead.timeline.length === 0 ? (
                  <div className="rounded-xl border border-dashed border-default p-4 text-center text-xs text-muted">
                    Событий пока нет
                  </div>
                ) : (
                  <ol
                    data-testid="lead-timeline"
                    className="relative space-y-3 border-l-2 border-divider pl-4"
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
                            ? event.actor_name || "Оператор"
                            : "Система";

                      return (
                        <li
                          key={event.id}
                          className="relative rounded-xl border border-primary/15 bg-surface p-3 shadow-2xs"
                        >
                          <span className="absolute top-3.5 -left-[23px] flex h-3 w-3 items-center justify-center rounded-full border-2 border-surface bg-primary" />
                          <div className="flex items-center justify-between gap-2">
                            <span className="flex items-center gap-1.5 text-xs font-semibold text-ink">
                              <ActorIcon className="h-3.5 w-3.5 text-primary" />
                              {event.kind}
                            </span>
                            <span className="shrink-0 font-mono text-[11px] text-muted tabular-nums">
                              {formatDateTime(event.created_at)}
                            </span>
                          </div>
                          {event.body && (
                            <p className="mt-1 text-xs leading-relaxed text-body">
                              {event.body}
                            </p>
                          )}
                          <div className="mt-1.5 text-[10px] font-medium text-muted">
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

      {/* Cancel 1C Booking Confirmation Modal */}
      {lead && (
        <Dialog
          open={cancelModalOpen}
          onClose={
            actionBusy === "cancel-1c" ? () => {} : () => setCancelModalOpen(false)
          }
          title="Отменить запись в 1С?"
          subtitle={`Заявка ${lead.code} · ${lead.external_ref ?? ""}`}
        >
          <form
            data-testid="cancel-1c-dialog"
            onSubmit={handleCancel1CBooking}
            className="space-y-4"
          >
            {cancelError && (
              <div
                role="alert"
                className="flex items-start gap-2 rounded-md border border-danger-border bg-danger-bg px-3 py-2 text-xs text-danger-strong"
              >
                <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
                <span>{cancelError}</span>
              </div>
            )}

            <p className="text-sm leading-relaxed text-body">
              Запись <strong>{lead.external_ref}</strong> будет отменена в 1С
              через <code>topmd-middlelayer</code>, слот освободится, а заявка
              вернётся на этап «В работе».
            </p>

            <div className="space-y-1">
              <label
                htmlFor="cancel-1c-reason"
                className="block text-xs font-medium text-body"
              >
                Причина отмены (опционально)
              </label>
              <Input
                id="cancel-1c-reason"
                value={cancelReason}
                onChange={(e) => setCancelReason(e.target.value)}
                disabled={actionBusy === "cancel-1c"}
                placeholder="Например: записали не на то время"
              />
            </div>

            <div className="flex items-center justify-end gap-2 pt-1">
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={actionBusy === "cancel-1c"}
                onClick={() => setCancelModalOpen(false)}
              >
                Назад
              </Button>
              <Button
                type="submit"
                size="sm"
                variant="danger"
                disabled={actionBusy === "cancel-1c"}
              >
                <CalendarX2 className="h-3.5 w-3.5" />
                {actionBusy === "cancel-1c"
                  ? "Отменяем..."
                  : "Подтвердить отмену записи"}
              </Button>
            </div>
          </form>
        </Dialog>
      )}

      {/* Manual "Записан вне 1С" Confirmation Modal */}
      {lead && (
        <Dialog
          open={manualDoneModalOpen}
          onClose={
            actionBusy === "done" ? () => {} : () => setManualDoneModalOpen(false)
          }
          title="Отметить «Записан вне 1С»?"
          subtitle={`Заявка ${lead.code}`}
        >
          <form
            data-testid="manual-done-dialog"
            onSubmit={handleConfirmManualDone}
            className="space-y-4"
          >
            <p className="text-sm leading-relaxed text-body">
              Заявка перейдёт на этап «Записан» <strong>без создания приёма в 1С</strong>.
              Используйте это действие, только если пациент уже записан вручную в
              1С или по телефону.
            </p>

            <div className="space-y-1">
              <label
                htmlFor="manual-done-note"
                className="block text-xs font-medium text-body"
              >
                Комментарий (опционально)
              </label>
              <Input
                id="manual-done-note"
                value={manualDoneNote}
                onChange={(e) => setManualDoneNote(e.target.value)}
                disabled={actionBusy === "done"}
                placeholder="Например: записан напрямую в регистратуре 1С"
              />
            </div>

            <div className="flex flex-wrap items-center justify-end gap-2 pt-1">
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={actionBusy === "done"}
                onClick={() => setManualDoneModalOpen(false)}
              >
                Отмена
              </Button>
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={actionBusy === "done"}
                onClick={() => {
                  setManualDoneModalOpen(false);
                  setBookingError(null);
                  setBookingMode("book");
                }}
                className="border-primary/40 text-primary hover:bg-primary-soft"
              >
                <Calendar className="h-3.5 w-3.5" />
                Записать в 1С
              </Button>
              <Button
                type="submit"
                size="sm"
                variant="success"
                disabled={actionBusy === "done"}
              >
                <Check className="h-3.5 w-3.5" />
                {actionBusy === "done"
                  ? "Сохраняем..."
                  : "Подтвердить «Записан вне 1С»"}
              </Button>
            </div>
          </form>
        </Dialog>
      )}

      {/* Confirmation when returning a lead from "Записан" to another stage */}
      {lead && (
        <ConfirmLeaveDoneDialog
          open={leaveDoneTarget !== null}
          leadCode={lead.code}
          externalRef={lead.external_ref}
          targetStage={leaveDoneTarget?.stageId ?? null}
          busy={actionBusy === "leave-done"}
          error={leaveDoneError}
          onClose={() => {
            setLeaveDoneTarget(null);
            setLeaveDoneError(null);
          }}
          onChangeStageOnly={() => void handleLeaveDoneStageOnly()}
          onCancel1CAndChangeStage={(reason) =>
            void handleLeaveDoneCancel1C(reason)
          }
        />
      )}

      {/* Quick-create task linked to this lead (CRM-20) */}
      {lead && canEdit && (
        <CreateTaskModal
          open={createTaskOpen}
          user={user}
          projects={taskProjects}
          staff={taskStaff}
          defaultLead={{
            id: lead.id,
            code: lead.code,
            need: lead.need,
          }}
          onClose={() => setCreateTaskOpen(false)}
          onCreated={(createdTask) => {
            setCreateTaskOpen(false);
            setNotice(
              `Создана задача «${createdTask.title}» по заявке ${lead.code}`,
            );
          }}
        />
      )}
    </div>
  );
}
