import { AlertCircle, Lock, Mail, ShieldCheck } from "lucide-react";
import { useState, type FormEvent } from "react";
import { TopmdEmblem } from "@/components/ui/TopmdLogo";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { ApiError, login } from "@/lib/api";
import type { UserProfile } from "@/types/crm";

interface LoginPageProps {
  isDemoSource: boolean;
  notice?: string | null;
  onSuccess: (user: UserProfile) => void;
}

const DEMO_ACCOUNTS = [
  {
    email: "operator@rakhat.kz",
    role: "Оператор «Рахат»",
    hint: "Канбан, быстрые действия, запись в 1С",
  },
  {
    email: "admin@rakhat.kz",
    role: "Админ «Рахат»",
    hint: "Полный доступ + аудит-лог клиники",
  },
  {
    email: "operator@ndda.kz",
    role: "Оператор NDDA",
    hint: "Изолированный контур клиники NDDA",
  },
  {
    email: "support@topmd.kz",
    role: "Поддержка TopMD",
    hint: "Режим PII Masking + раскрытие по причине",
  },
  {
    email: "team@topmd.kz",
    role: "Команда TopMD",
    hint: "Внутренние задачи внедрения",
  },
];

export function LoginPage({
  isDemoSource,
  notice,
  onSuccess,
}: LoginPageProps) {
  const [email, setEmail] = useState(isDemoSource ? "operator@rakhat.kz" : "");
  const [password, setPassword] = useState(isDemoSource ? "TopMD2026!" : "");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);

    if (!email.trim() || !password) {
      setError("Введите email и пароль");
      return;
    }

    setSubmitting(true);
    try {
      const user = await login(email.trim(), password);
      onSuccess(user);
    } catch (err) {
      if (err instanceof ApiError) {
        setError(
          err.status === 401
            ? "Неверный email или пароль"
            : err.message,
        );
      } else {
        setError("Не удалось подключиться к серверу");
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="flex min-h-screen flex-col items-center justify-center bg-page p-4">
      <div className="w-full max-w-md overflow-hidden rounded-2xl border border-primary/20 bg-surface shadow-sm">
        <div className="bg-sidebar px-6 py-5 text-white">
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-3">
              <div className="flex h-10 w-12 shrink-0 items-center justify-center rounded-xl bg-accent-green/20 px-1.5 text-white ring-1 ring-accent-mint/30">
                <TopmdEmblem className="h-[18px] w-auto" />
              </div>
              <div>
                <div className="text-lg font-semibold tracking-tight">
                  TopMD CRM
                </div>
                <div className="mt-0.5 text-xs text-sidebar-text">
                  B2B CRM для клиник и команды TopMD Health
                </div>
              </div>
            </div>
            {isDemoSource && <Badge variant="warning">Демо-данные</Badge>}
          </div>
        </div>

        <form onSubmit={handleSubmit} className="space-y-4 p-6">
          <div>
            <h1 className="text-base font-semibold text-ink">
              Вход в систему
            </h1>
            <p className="mt-1 text-xs text-muted">
              Используйте корпоративный аккаунт клиники или TopMD Health.
            </p>
          </div>

          {notice && !error && (
            <div
              role="status"
              className="flex items-start gap-2 rounded-xl border border-warning-border bg-warning-bg px-3 py-2 text-xs text-warning-strong"
            >
              <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
              <span>{notice}</span>
            </div>
          )}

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
              htmlFor="login-email"
              className="block text-xs font-medium text-body"
            >
              Email
            </label>
            <div className="relative">
              <Mail className="pointer-events-none absolute top-2.5 left-3 h-4 w-4 text-muted" />
              <Input
                id="login-email"
                type="email"
                autoComplete="email"
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                placeholder="operator@rakhat.kz"
                className="pl-9"
              />
            </div>
          </div>

          <div className="space-y-1.5">
            <label
              htmlFor="login-password"
              className="block text-xs font-medium text-body"
            >
              Пароль
            </label>
            <div className="relative">
              <Lock className="pointer-events-none absolute top-2.5 left-3 h-4 w-4 text-muted" />
              <Input
                id="login-password"
                type="password"
                autoComplete="current-password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder="••••••••"
                className="pl-9"
              />
            </div>
          </div>

          <Button type="submit" className="w-full" disabled={submitting}>
            {submitting ? "Входим..." : "Войти"}
          </Button>

          <p className="text-center text-[11px] text-muted">
            Забыли пароль? Обратитесь к администратору вашей клиники для сброса.
          </p>

          {isDemoSource && (
            <div className="border-t border-divider pt-4">
              <div className="mb-2 flex items-center gap-1.5 text-xs font-medium text-muted">
                <ShieldCheck className="h-3.5 w-3.5 text-primary" />
                Быстрый вход (демо-пароль: <code className="font-mono text-ink">TopMD2026!</code>)
              </div>
              <div className="grid grid-cols-1 gap-1.5">
                {DEMO_ACCOUNTS.map((acc) => (
                  <button
                    key={acc.email}
                    type="button"
                    onClick={() => {
                      setEmail(acc.email);
                      setPassword("TopMD2026!");
                      setError(null);
                    }}
                    className="flex items-center justify-between rounded-xl border border-primary/15 bg-page px-3 py-2 text-left transition-colors hover:border-primary/40 hover:bg-surface-subtle cursor-pointer"
                  >
                    <div>
                      <div className="text-xs font-medium text-ink">
                        {acc.role}
                      </div>
                      <div className="text-[11px] text-muted">
                        {acc.email}
                      </div>
                    </div>
                    <span className="max-w-[160px] text-right text-[11px] text-muted">
                      {acc.hint}
                    </span>
                  </button>
                ))}
              </div>
            </div>
          )}
        </form>
      </div>
    </div>
  );
}
