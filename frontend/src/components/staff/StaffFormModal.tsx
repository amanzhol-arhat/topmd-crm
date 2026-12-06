import {
  AlertCircle,
  Check,
  Copy,
  KeyRound,
  Link2,
  Mail,
  Shield,
  User,
} from "lucide-react";
import { useEffect, useState, type FormEvent } from "react";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { ApiError, createStaffUser } from "@/lib/api";
import { cn } from "@/lib/utils";
import type {
  ClinicStaffRole,
  CreateStaffResult,
  StaffProvisionMode,
} from "@/types/crm";

interface StaffFormModalProps {
  open: boolean;
  onClose: () => void;
  onCreated: (result: CreateStaffResult) => void;
}

export function StaffFormModal({
  open,
  onClose,
  onCreated,
}: StaffFormModalProps) {
  const [fullName, setFullName] = useState("");
  const [email, setEmail] = useState("");
  const [role, setRole] = useState<ClinicStaffRole>("clinic_operator");
  const [mode, setMode] = useState<StaffProvisionMode>("temporary_password");
  const [password, setPassword] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<CreateStaffResult | null>(null);
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    if (!open) return;
    setFullName("");
    setEmail("");
    setRole("clinic_operator");
    setMode("temporary_password");
    setPassword("");
    setError(null);
    setResult(null);
    setCopied(false);
    setSubmitting(false);
  }, [open]);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);

    if (!fullName.trim()) {
      setError("Укажите имя и фамилию сотрудника");
      return;
    }
    if (!email.trim() || !email.includes("@")) {
      setError("Укажите корректный email");
      return;
    }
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
      const created = await createStaffUser({
        full_name: fullName.trim(),
        email: email.trim(),
        role,
        mode,
        ...(mode === "temporary_password" && password
          ? { password }
          : {}),
      });
      setResult(created);
      onCreated(created);
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message);
      } else {
        setError("Не удалось создать сотрудника");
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
      open={open}
      onClose={onClose}
      title={result ? "Сотрудник добавлен" : "Новый сотрудник"}
      subtitle={
        result
          ? "Сохраните и передайте данные для входа — они показываются один раз"
          : "Сотрудник получит доступ только к данным вашей клиники"
      }
    >
      {result ? (
        <div className="space-y-4">
          <div className="rounded-xl border border-success-border bg-success-bg p-4 text-xs text-success-strong">
            <div className="font-semibold text-sm">{result.user.full_name}</div>
            <div className="mt-0.5 font-mono text-body">{result.user.email}</div>
          </div>

          {result.temporary_password ? (
            <div className="space-y-2 rounded-xl border border-primary/20 bg-page p-4">
              <div className="text-[11px] font-semibold tracking-widest text-muted uppercase">
                Временный пароль
              </div>
              <div className="flex items-center justify-between gap-2">
                <code
                  data-testid="created-temp-password"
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
                      `Логин: ${result.user.email}\nПароль: ${result.temporary_password}`,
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
              <p className="text-[11px] text-muted">
                После входа система предложит сотруднику сменить временный пароль
                в меню профиля.
              </p>
            </div>
          ) : (
            <div className="space-y-2 rounded-xl border border-primary/20 bg-page p-4">
              <div className="text-[11px] font-semibold tracking-widest text-muted uppercase">
                Одноразовая ссылка-приглашение (24 ч)
              </div>
              <div className="flex items-center gap-2">
                <input
                  type="text"
                  readOnly
                  data-testid="created-invite-link"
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
              <p className="text-[11px] text-muted">
                Отправьте ссылку сотруднику (например, в WhatsApp). Перейдя по
                ней, он сам задаст свой пароль и войдёт в CRM.
              </p>
            </div>
          )}

          <div className="flex justify-end pt-1">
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

          <div className="space-y-1.5">
            <label
              htmlFor="staff-full-name"
              className="block text-xs font-medium text-body"
            >
              Имя и фамилия
            </label>
            <div className="relative">
              <User className="pointer-events-none absolute top-2.5 left-3 h-4 w-4 text-muted" />
              <Input
                id="staff-full-name"
                value={fullName}
                onChange={(e) => setFullName(e.target.value)}
                placeholder="Например, Мадина Серикова"
                className="pl-9"
              />
            </div>
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor="staff-email"
              className="block text-xs font-medium text-body"
            >
              Email (логин для входа)
            </label>
            <div className="relative">
              <Mail className="pointer-events-none absolute top-2.5 left-3 h-4 w-4 text-muted" />
              <Input
                id="staff-email"
                type="email"
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                placeholder="operator2@rakhat.kz"
                className="pl-9"
              />
            </div>
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor="staff-role"
              className="block text-xs font-medium text-body"
            >
              Роль в клинике
            </label>
            <div className="relative">
              <Shield className="pointer-events-none absolute top-2.5 left-3 h-4 w-4 text-muted" />
              <select
                id="staff-role"
                value={role}
                onChange={(e) => setRole(e.target.value as ClinicStaffRole)}
                className="flex h-9 w-full rounded-xl border border-default bg-surface pr-3 pl-9 text-sm text-ink focus:border-primary focus:outline-none focus:ring-2 focus:ring-primary/25"
              >
                <option value="clinic_operator">Оператор клиники</option>
                <option value="clinic_admin">Администратор клиники</option>
              </select>
            </div>
          </div>

          <div className="space-y-2">
            <div className="text-xs font-medium text-body">
              Способ выдачи доступа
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
                    Передать вручную
                  </div>
                </div>
              </button>
              <button
                type="button"
                onClick={() => setMode("invite_link")}
                className={cn(
                  "flex items-center gap-2 rounded-xl border px-3 py-2.5 text-left text-xs transition-colors cursor-pointer",
                  mode === "invite_link"
                    ? "border-primary bg-primary-soft text-primary font-semibold"
                    : "border-default bg-page text-body hover:bg-surface-subtle",
                )}
              >
                <Link2 className="h-4 w-4 shrink-0" />
                <div>
                  <div>Одноразовая ссылка</div>
                  <div className="text-[11px] font-normal text-muted">
                    Сам задаст пароль
                  </div>
                </div>
              </button>
            </div>
          </div>

          {mode === "temporary_password" && (
            <div className="space-y-1.5">
              <label
                htmlFor="staff-temp-password"
                className="block text-xs font-medium text-body"
              >
                Временный пароль (необязательно)
              </label>
              <Input
                id="staff-temp-password"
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
              {submitting ? "Создаём..." : "Добавить сотрудника"}
            </Button>
          </div>
        </form>
      )}
    </Dialog>
  );
}
