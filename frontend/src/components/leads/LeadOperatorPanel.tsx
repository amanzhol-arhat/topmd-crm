import { MessageSquarePlus, PhoneCall, UserRound } from "lucide-react";
import { useEffect, useState, type FormEvent } from "react";
import type { StaffOption } from "@/components/leads/useStaffOptions";
import { Button } from "@/components/ui/button";
import { Input, Textarea } from "@/components/ui/input";
import {
  ApiError,
  addLeadComment,
  setLeadCallback,
  updateLead,
} from "@/lib/api";
import { formatDateTime, getAlmatyDateString } from "@/lib/format";
import {
  REFUSAL_REASONS,
  REFUSAL_REASON_LABELS,
  type LeadDetailDTO,
  type RefusalReason,
} from "@/types/crm";

/** `YYYY-MM-DDTHH:mm` typed in clinic (Asia/Almaty, UTC+5) time → ISO 8601 UTC. */
export function almatyLocalToISO(value: string): string | null {
  if (!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/.test(value)) return null;
  const date = new Date(`${value}:00+05:00`);
  return Number.isNaN(date.getTime()) ? null : date.toISOString();
}

const selectClass =
  "h-9 w-full rounded-md border border-primary/20 bg-surface px-3 text-sm text-ink focus:border-primary focus:outline-none disabled:opacity-60";

const sectionTitle =
  "mb-2 flex items-center gap-1.5 text-[11px] font-semibold tracking-widest text-muted uppercase";

interface LeadOperatorPanelProps {
  lead: LeadDetailDTO;
  staff: StaffOption[];
  /** Locked while a 1C booking is active: the lead leaves «Записан» via cancellation only. */
  has1CBooking: boolean;
  busy: boolean;
  onBusyChange: (busy: boolean) => void;
  onUpdated: (lead: LeadDetailDTO, notice: string) => void;
  onError: (message: string) => void;
}

/**
 * CRM-19 operator tools in the lead card: responsible employee, «Перезвонить в…»
 * with an automatic task, refusal reason and comments.
 */
export function LeadOperatorPanel({
  lead,
  staff,
  has1CBooking,
  busy,
  onBusyChange,
  onUpdated,
  onError,
}: LeadOperatorPanelProps) {
  const [callbackValue, setCallbackValue] = useState(
    () => `${getAlmatyDateString(1)}T10:00`,
  );
  const [callbackNote, setCallbackNote] = useState("");
  const [comment, setComment] = useState("");

  useEffect(() => {
    setCallbackNote("");
    setComment("");
  }, [lead.id]);

  const run = async (
    action: () => Promise<LeadDetailDTO>,
    notice: string,
    fallbackError: string,
  ): Promise<boolean> => {
    onBusyChange(true);
    try {
      const updated = await action();
      onUpdated(updated, notice);
      return true;
    } catch (err) {
      onError(err instanceof ApiError ? err.message : fallbackError);
      return false;
    } finally {
      onBusyChange(false);
    }
  };

  const assigneeInList =
    !lead.assignee_id || staff.some((member) => member.id === lead.assignee_id);

  const handleAssigneeChange = (assigneeId: string) => {
    if (assigneeId === (lead.assignee_id ?? "")) return;
    void run(
      () => updateLead(lead.id, { assignee_id: assigneeId }),
      assigneeId ? "Ответственный назначен" : "Ответственный снят",
      "Не удалось назначить ответственного",
    );
  };

  const handleCallback = async (e: FormEvent) => {
    e.preventDefault();
    const iso = almatyLocalToISO(callbackValue);
    if (!iso) {
      onError("Укажите дату и время перезвона");
      return;
    }
    if (new Date(iso).getTime() < Date.now()) {
      onError("Время перезвона уже прошло — выберите время в будущем");
      return;
    }
    const ok = await run(
      () =>
        setLeadCallback(lead.id, {
          callback_at: iso,
          note: callbackNote.trim() || undefined,
        }),
      `Перезвон назначен на ${formatDateTime(iso)}, задача создана`,
      "Не удалось назначить перезвон",
    );
    if (ok) setCallbackNote("");
  };

  const handleRefusalReason = (reason: RefusalReason | "") => {
    if (reason === (lead.refusal_reason ?? "")) return;
    void run(
      () => updateLead(lead.id, { refusal_reason: reason }),
      reason ? `Причина отказа: ${REFUSAL_REASON_LABELS[reason]}` : "Причина отказа снята",
      "Не удалось сохранить причину отказа",
    );
  };

  const handleComment = async (e: FormEvent) => {
    e.preventDefault();
    const text = comment.trim();
    if (!text) return;
    const ok = await run(
      () => addLeadComment(lead.id, text),
      "Комментарий добавлен",
      "Не удалось добавить комментарий",
    );
    if (ok) setComment("");
  };

  return (
    <section
      data-testid="lead-operator-panel"
      className="space-y-4 rounded-2xl border border-primary/15 bg-surface p-4 shadow-2xs"
    >
      <div>
        <label htmlFor="lead-assignee" className={sectionTitle}>
          <UserRound className="h-3.5 w-3.5" />
          Ответственный
        </label>
        <select
          id="lead-assignee"
          aria-label="Ответственный"
          value={lead.assignee_id ?? ""}
          disabled={busy}
          onChange={(e) => handleAssigneeChange(e.target.value)}
          className={selectClass}
        >
          <option value="">Не назначен</option>
          {!assigneeInList && lead.assignee_id && (
            <option value={lead.assignee_id} disabled>
              {lead.assignee_label || "Сотрудник отключён"}
            </option>
          )}
          {staff.map((member) => (
            <option key={member.id} value={member.id}>
              {member.name}
            </option>
          ))}
        </select>
      </div>

      {lead.status === "ref" && (
        <div>
          <label htmlFor="lead-refusal-reason" className={sectionTitle}>
            Причина отказа
          </label>
          <select
            id="lead-refusal-reason"
            aria-label="Причина отказа"
            value={lead.refusal_reason ?? ""}
            disabled={busy}
            onChange={(e) => handleRefusalReason(e.target.value as RefusalReason | "")}
            className={selectClass}
          >
            <option value="">Не указана</option>
            {REFUSAL_REASONS.map((reason) => (
              <option key={reason.id} value={reason.id}>
                {reason.label}
              </option>
            ))}
          </select>
          <p className="mt-1 text-[11px] text-muted">
            «Спам» и «Дубль» отделяют мусор от реальных отказов пациентов.
          </p>
        </div>
      )}

      {!has1CBooking && (
        <form onSubmit={(e) => void handleCallback(e)} className="space-y-2">
          <div className={sectionTitle}>
            <PhoneCall className="h-3.5 w-3.5" />
            Перезвонить в…
          </div>
          {lead.status === "cb" && lead.callback_at && (
            <div
              data-testid="lead-callback-at"
              className="rounded-md bg-primary-soft px-3 py-1.5 text-xs text-primary-strong"
            >
              Перезвон назначен на{" "}
              <span className="font-mono font-semibold tabular-nums">
                {formatDateTime(lead.callback_at)}
              </span>
            </div>
          )}
          <div className="flex flex-wrap gap-2">
            <Input
              type="datetime-local"
              aria-label="Дата и время перезвона"
              value={callbackValue}
              onChange={(e) => setCallbackValue(e.target.value)}
              disabled={busy}
              className="min-w-[200px] flex-1"
              required
            />
            <Button type="submit" size="sm" disabled={busy}>
              {lead.status === "cb" && lead.callback_at ? "Перенести" : "Назначить"}
            </Button>
          </div>
          <Input
            aria-label="Заметка к перезвону"
            placeholder="Заметка (необязательно)"
            value={callbackNote}
            maxLength={2000}
            onChange={(e) => setCallbackNote(e.target.value)}
            disabled={busy}
          />
          <p className="text-[11px] text-muted">
            Время по Алматы. Заявка перейдёт в «Перезвонить», ответственному
            создастся задача.
          </p>
        </form>
      )}

      <form onSubmit={(e) => void handleComment(e)} className="space-y-2">
        <label htmlFor="lead-comment" className={sectionTitle}>
          <MessageSquarePlus className="h-3.5 w-3.5" />
          Комментарий
        </label>
        <Textarea
          id="lead-comment"
          placeholder="Заметка для коллег: появится в истории с вашим именем"
          value={comment}
          maxLength={2000}
          rows={2}
          onChange={(e) => setComment(e.target.value)}
          disabled={busy}
        />
        <div className="flex justify-end">
          <Button
            type="submit"
            size="sm"
            variant="outline"
            disabled={busy || !comment.trim()}
          >
            Добавить комментарий
          </Button>
        </div>
      </form>
    </section>
  );
}
