import { AlertCircle, AlertTriangle, CalendarX2 } from "lucide-react";
import { useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { STAGE_BY_ID, type LeadStageId } from "@/types/crm";

interface ConfirmLeaveDoneDialogProps {
  open: boolean;
  leadCode: string;
  externalRef?: string | null;
  targetStage: LeadStageId | null;
  busy: boolean;
  error?: string | null;
  onClose: () => void;
  onChangeStageOnly: () => void;
  onCancel1CAndChangeStage: (reason: string) => void;
}

export function ConfirmLeaveDoneDialog({
  open,
  leadCode,
  externalRef,
  targetStage,
  busy,
  error,
  onClose,
  onChangeStageOnly,
  onCancel1CAndChangeStage,
}: ConfirmLeaveDoneDialogProps) {
  const [reason, setReason] = useState("");

  useEffect(() => {
    if (open) {
      setReason("");
    }
  }, [open, leadCode, targetStage]);

  if (!open || !targetStage) return null;

  const has1CBooking = Boolean(externalRef && externalRef.trim() !== "");
  const stageLabel = STAGE_BY_ID[targetStage]?.label ?? targetStage;

  return (
    <Dialog
      open={open}
      onClose={busy ? () => {} : onClose}
      title="Вернуть заявку из этапа «Записан»?"
      subtitle={`Заявка ${leadCode} → «${stageLabel}»`}
    >
      <div data-testid="confirm-leave-done-dialog" className="space-y-4">
        {error && (
          <div
            role="alert"
            className="flex items-start gap-2 rounded-xl border border-danger-border bg-danger-bg px-3 py-2 text-xs text-danger-strong"
          >
            <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
            <span>{error}</span>
          </div>
        )}

        {has1CBooking ? (
          <>
            <div className="flex items-start gap-2.5 rounded-xl border border-warning-border bg-warning-subtle p-3 text-xs leading-relaxed text-warning-ink">
              <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-warning" />
              <div>
                <p className="font-semibold text-ink">
                  У заявки есть активная запись в 1С ({externalRef})
                </p>
                <p className="mt-1">
                  Если сменить только этап, приём останется в расписании клиники
                  в 1С. Вы можете сразу отменить запись в 1С или оставить её без
                  изменений.
                </p>
              </div>
            </div>

            <div className="space-y-1">
              <label
                htmlFor="leave-done-cancel-reason"
                className="block text-xs font-medium text-body"
              >
                Причина отмены записи в 1С (опционально)
              </label>
              <Input
                id="leave-done-cancel-reason"
                value={reason}
                onChange={(e) => setReason(e.target.value)}
                disabled={busy}
                placeholder="Например: пациент перенёс визит или ошибся временем"
              />
            </div>

            <div className="flex flex-wrap items-center justify-end gap-2 pt-1">
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={busy}
                onClick={onClose}
              >
                Отмена
              </Button>
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={busy}
                onClick={onChangeStageOnly}
              >
                Только сменить этап
              </Button>
              <Button
                type="button"
                size="sm"
                variant="danger"
                disabled={busy}
                onClick={() => onCancel1CAndChangeStage(reason.trim())}
              >
                <CalendarX2 className="h-3.5 w-3.5" />
                {busy ? "Отменяем..." : "Отменить запись в 1С и сменить этап"}
              </Button>
            </div>
          </>
        ) : (
          <>
            <p className="text-sm leading-relaxed text-body">
              Вы возвращаете заявку <strong>{leadCode}</strong> с этапа
              «Записан» на этап <strong>«{stageLabel}»</strong>. Подтвердите
              смену этапа.
            </p>
            <div className="flex items-center justify-end gap-2 pt-1">
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={busy}
                onClick={onClose}
              >
                Отмена
              </Button>
              <Button
                type="button"
                size="sm"
                disabled={busy}
                onClick={onChangeStageOnly}
              >
                {busy ? "Сохраняем..." : "Сменить этап"}
              </Button>
            </div>
          </>
        )}
      </div>
    </Dialog>
  );
}
