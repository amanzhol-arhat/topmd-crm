import { AlertCircle, Check, Copy, KeyRound, Link2 } from "lucide-react";
import { useEffect, useState, type FormEvent } from "react";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { ApiError, resetStaffPassword } from "@/lib/api";
import { cn } from "@/lib/utils";
import type {
  ResetPasswordMode,
  ResetStaffPasswordResult,
  StaffUserDTO,
} from "@/types/crm";

interface ResetPasswordModalProps {
  staff: StaffUserDTO | null;
  onClose: () => void;
  onReset: (result: ResetStaffPasswordResult) => void;
}

export function ResetPasswordModal({
  staff,
  onClose,
  onReset,
}: ResetPasswordModalProps) {
  const [mode, setMode] = useState<ResetPasswordMode>("temporary_password");
  const [password, setPassword] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<ResetStaffPasswordResult | null>(null);
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    if (!staff) return;
    setMode("temporary_password");
    setPassword("");
    setError(null);
    setResult(null);
    setCopied(false);
    setSubmitting(false);
  }, [staff]);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (!staff) return;
    setError(null);

    if (
      mode === "temporary_password" &&
      password.length > 0 &&
      password.length < 8
    ) {
      setError("Временный пароль должен содержать минимум 8 символов");
      return;
    }

    setSubmitting(true);
    try {
      const res = await resetStaffPassword(staff.id, {
        mode,
        ...(mode === "temporary_password" && password ? { password } : {}),
      });
      setResult(res);
      onReset(res);
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message);
      } else {
        setError("Не удалось сбросить пароль");
      }
    } finally {
      setSubmitting(false);
    }
  };

  const fullActionUrl = result?.action_link_path
    ? `${window.location.origin}${result.action_link_path}`
    : "";

  const copyText = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 2000);
    } catch {
      // Clipboard API may be unavailable in non-HTTPS contexts.
    }
  };

  return (
    <Dialog
      open={Boolean(staff)}
      onClose={onClose}
      title={result ? "Пароль сброшен" : "Сброс пароля сотрудника"}
      subtitle={
        staff ? `${staff.full_name} (${staff.email})` : undefined
      }
      className="max-w-md"
    >
      {result ? (
        <div className="space-y-4">
          <div className="rounded-xl border border-warning-border bg-warning-bg px-3.5 py-2.5 text-xs text-warning-strong">
            Все прежние сессии сотрудника завершены. Передайте новые данные для
            входа (показываются один раз).
          </div>

          {result.temporary_password ? (
            <div className="space-y-2 rounded-xl border border-primary/20 bg-page p-4">
              <div className="text-[11px] font-semibold tracking-widest text-muted uppercase">
                Новый временный пароль
              </div>
              <div className="flex items-center justify-between gap-2">
                <code
                  data-testid="reset-temp-password"
                  className="rounded-lg border border-default bg-surface px-3 py-1.5 font-mono text-sm font-semibold text-ink select-all"
                >
                  {result.temporary_password}
                </code>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() =>
                    void copyText(
                      `Логин: ${result.user.email}\nНовый временный пароль: ${result.temporary_password}`,
                    )
                  }
                >
                  {copied ? (
                    <>
                      <Check className="h-3.5 w-3.5 text-success" />
                      Скопировано
                    </>
                  ) : (
                    <>
                      <Copy className="h-3.5 w-3.5" />
                      Скопировать
                    </>
                  )}
                </Button>
              </div>
            </div>
          ) : (
            <div className="space-y-2 rounded-xl border border-primary/20 bg-page p-4">
              <div className="text-[11px] font-semibold tracking-widest text-muted uppercase">
                Одноразовая ссылка сброса (24 ч)
              </div>
              <div className="flex items-center gap-2">
                <input
                  type="text"
                  readOnly
                  data-testid="reset-action-link"
                  value={fullActionUrl}
                  className="h-9 flex-1 rounded-xl border border-default bg-surface px-3 font-mono text-xs text-ink"
                />
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => void copyText(fullActionUrl)}
                >
                  {copied ? (
                    <>
                      <Check className="h-3.5 w-3.5 text-success" />
                      Скопировано
                    </>
                  ) : (
                    <>
                      <Copy className="h-3.5 w-3.5" />
                      Скопировать
                    </>
                  )}
                </Button>
              </div>
            </div>
          )}

          <div className="flex justify-end">
            <Button type="button" onClick={onClose}>
              Готово
            </Button>
          </div>
        </div>
      ) : (
        <form onSubmit={handleSubmit} className="space-y-4">
          {error && (
            <div
              role="alert"
              className="flex items-start gap-2 rounded-xl border border-danger-border bg-danger-bg px-3 py-2 text-xs text-danger-strong"
            >
              <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
              <span>{error}</span>
            </div>
          )}

          <div className="rounded-xl border border-warning-border bg-warning-bg px-3 py-2 text-xs text-warning-strong">
            Текущий пароль и все активные сессии сотрудника перестанут работать
            сразу после сброса.
          </div>

          <div className="grid grid-cols-2 gap-2">
            <button
              type="button"
              onClick={() => setMode("temporary_password")}
              className={cn(
                "flex items-center gap-2 rounded-xl border px-3 py-2.5 text-left text-xs transition-colors cursor-pointer",
                mode === "temporary_password"
                  ? "border-primary bg-primary-soft text-primary font-semibold"
                  : "border-default bg-page text-body hover:bg-surface-subtle",
              )}
            >
              <KeyRound className="h-4 w-4 shrink-0" />
              <div>
                <div>Временный пароль</div>
                <div className="text-[11px] font-normal text-muted">
                  Задать сейчас
                </div>
              </div>
            </button>
            <button
              type="button"
              onClick={() => setMode("reset_link")}
              className={cn(
                "flex items-center gap-2 rounded-xl border px-3 py-2.5 text-left text-xs transition-colors cursor-pointer",
                mode === "reset_link"
                  ? "border-primary bg-primary-soft text-primary font-semibold"
                  : "border-default bg-page text-body hover:bg-surface-subtle",
              )}
            >
              <Link2 className="h-4 w-4 shrink-0" />
              <div>
                <div>Ссылка сброса</div>
                <div className="text-[11px] font-normal text-muted">
                  Одноразовая (24 ч)
                </div>
              </div>
            </button>
          </div>

          {mode === "temporary_password" && (
            <div className="space-y-1.5">
              <label
                htmlFor="reset-temp-password-input"
                className="block text-xs font-medium text-body"
              >
                Новый временный пароль (необязательно)
              </label>
              <Input
                id="reset-temp-password-input"
                type="text"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder="Оставьте пустым — сгенерируется автоматически"
              />
            </div>
          )}

          <div className="flex items-center justify-end gap-2 pt-2">
            <Button
              type="button"
              variant="outline"
              onClick={onClose}
              disabled={submitting}
            >
              Отмена
            </Button>
            <Button type="submit" disabled={submitting}>
              {submitting ? "Сбрасываем..." : "Сбросить пароль"}
            </Button>
          </div>
        </form>
      )}
    </Dialog>
  );
}
