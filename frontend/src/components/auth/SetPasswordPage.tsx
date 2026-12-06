import { AlertCircle, ArrowLeft, KeyRound, Loader2, Lock } from "lucide-react";
import { useEffect, useState, type FormEvent } from "react";
import { TopmdEmblem } from "@/components/ui/TopmdLogo";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  ApiError,
  inspectActionToken,
  setupPasswordWithToken,
} from "@/lib/api";
import type { ActionTokenInfo, UserProfile } from "@/types/crm";

interface SetPasswordPageProps {
  token: string;
  onSuccess: (user: UserProfile) => void;
  onGoToLogin: () => void;
}

export function SetPasswordPage({
  token,
  onSuccess,
  onGoToLogin,
}: SetPasswordPageProps) {
  const [loading, setLoading] = useState(true);
  const [info, setInfo] = useState<ActionTokenInfo | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);

  const [newPassword, setNewPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState<string | null>(null);

  useEffect(() => {
    let active = true;
    setLoading(true);
    setLoadError(null);

    if (!token.trim()) {
      setLoadError("В ссылке отсутствует токен активации.");
      setLoading(false);
      return;
    }

    inspectActionToken(token.trim())
      .then((res) => {
        if (!active) return;
        setInfo(res);
      })
      .catch((err) => {
        if (!active) return;
        if (err instanceof ApiError) {
          setLoadError(err.message);
        } else {
          setLoadError("Ссылка недействительна или устарела");
        }
      })
      .finally(() => {
        if (active) setLoading(false);
      });

    return () => {
      active = false;
    };
  }, [token]);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setSubmitError(null);

    if (newPassword.length < 8) {
      setSubmitError("Пароль должен содержать минимум 8 символов");
      return;
    }
    if (newPassword !== confirmPassword) {
      setSubmitError("Пароли не совпадают");
      return;
    }

    setSubmitting(true);
    try {
      const user = await setupPasswordWithToken(token.trim(), newPassword);
      onSuccess(user);
    } catch (err) {
      if (err instanceof ApiError) {
        setSubmitError(err.message);
      } else {
        setSubmitError("Не удалось установить пароль");
      }
    } finally {
      setSubmitting(false);
    }
  };

  const title =
    info?.purpose === "reset_password"
      ? "Установка нового пароля"
      : "Активация аккаунта";

  return (
    <div className="flex min-h-screen flex-col items-center justify-center bg-page p-4">
      <div className="w-full max-w-md overflow-hidden rounded-2xl border border-primary/20 bg-surface shadow-sm">
        <div className="bg-sidebar px-6 py-5 text-white">
          <div className="flex items-center gap-3">
            <div className="flex h-10 w-12 shrink-0 items-center justify-center rounded-xl bg-accent-green/20 px-1.5 text-white ring-1 ring-accent-mint/30">
              <TopmdEmblem className="h-[18px] w-auto" />
            </div>
            <div>
              <div className="text-lg font-semibold tracking-tight">
                TopMD CRM
              </div>
              <div className="mt-0.5 text-xs text-sidebar-text">
                Настройка доступа сотрудника
              </div>
            </div>
          </div>
        </div>

        <div className="p-6">
          {loading ? (
            <div className="flex items-center justify-center gap-2 py-8 text-sm text-muted">
              <Loader2 className="h-4 w-4 animate-spin text-primary" />
              Проверяем ссылку...
            </div>
          ) : loadError || !info ? (
            <div className="space-y-4">
              <div
                role="alert"
                className="flex items-start gap-2.5 rounded-xl border border-danger-border bg-danger-bg px-3.5 py-3 text-xs text-danger-strong"
              >
                <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
                <div>
                  <div className="font-semibold">Ссылка недействительна</div>
                  <div className="mt-0.5 text-body">
                    {loadError ||
                      "Срок действия ссылки истёк или она уже была использована. Запросите новую у администратора клиники."}
                  </div>
                </div>
              </div>
              <Button
                type="button"
                variant="outline"
                className="w-full"
                onClick={onGoToLogin}
              >
                <ArrowLeft className="h-4 w-4" />
                Вернуться ко входу
              </Button>
            </div>
          ) : (
            <form onSubmit={handleSubmit} className="space-y-4">
              <div>
                <div className="flex items-center justify-between gap-2">
                  <h1 className="text-base font-semibold text-ink">{title}</h1>
                  <Badge variant="default">
                    <KeyRound className="mr-1 h-3 w-3" />
                    Одноразовая ссылка
                  </Badge>
                </div>
                <p className="mt-1.5 text-xs text-muted">
                  {info.organization_name} ·{" "}
                  <span className="font-medium text-ink">{info.full_name}</span>{" "}
                  (<span className="font-mono">{info.email}</span>)
                </p>
              </div>

              {submitError && (
                <div
                  role="alert"
                  className="flex items-start gap-2 rounded-xl border border-danger-border bg-danger-bg px-3 py-2 text-xs text-danger-strong"
                >
                  <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
                  <span>{submitError}</span>
                </div>
              )}

              <div className="space-y-1.5">
                <label
                  htmlFor="setup-new-password"
                  className="block text-xs font-medium text-body"
                >
                  Новый пароль
                </label>
                <div className="relative">
                  <Lock className="pointer-events-none absolute top-2.5 left-3 h-4 w-4 text-muted" />
                  <Input
                    id="setup-new-password"
                    type="password"
                    autoComplete="new-password"
                    value={newPassword}
                    onChange={(e) => setNewPassword(e.target.value)}
                    placeholder="Минимум 8 символов"
                    className="pl-9"
                  />
                </div>
              </div>

              <div className="space-y-1.5">
                <label
                  htmlFor="setup-confirm-password"
                  className="block text-xs font-medium text-body"
                >
                  Повторите пароль
                </label>
                <div className="relative">
                  <Lock className="pointer-events-none absolute top-2.5 left-3 h-4 w-4 text-muted" />
                  <Input
                    id="setup-confirm-password"
                    type="password"
                    autoComplete="new-password"
                    value={confirmPassword}
                    onChange={(e) => setConfirmPassword(e.target.value)}
                    placeholder="Повторите новый пароль"
                    className="pl-9"
                  />
                </div>
              </div>

              <Button type="submit" className="w-full" disabled={submitting}>
                {submitting ? "Сохраняем..." : "Установить пароль и войти"}
              </Button>

              <button
                type="button"
                onClick={onGoToLogin}
                className="w-full text-center text-xs text-muted hover:text-primary hover:underline cursor-pointer"
              >
                Перейти на страницу входа
              </button>
            </form>
          )}
        </div>
      </div>
    </div>
  );
}
