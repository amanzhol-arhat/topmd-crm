import {
  AlertCircle,
  KeyRound,
  Loader2,
  Plus,
  Search,
  ShieldAlert,
  UserCheck,
  UserX,
} from "lucide-react";
import { useCallback, useEffect, useMemo, useState } from "react";
import { ResetPasswordModal } from "@/components/staff/ResetPasswordModal";
import { StaffFormModal } from "@/components/staff/StaffFormModal";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { ApiError, listStaffUsers, updateStaffUser } from "@/lib/api";
import { formatDateTime, formatRoleLabel } from "@/lib/format";
import { cn } from "@/lib/utils";
import type {
  ClinicStaffRole,
  StaffUserDTO,
  UserProfile,
} from "@/types/crm";

interface StaffPageProps {
  user: UserProfile;
  searchQuery?: string;
}

type StatusFilter = "all" | "active" | "inactive";

export function StaffPage({ user, searchQuery = "" }: StaffPageProps) {
  const isClinicAdmin = user.role === "clinic_admin";

  const [staff, setStaff] = useState<StaffUserDTO[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [filter, setFilter] = useState<StatusFilter>("all");
  const [query, setQuery] = useState("");
  const [busyUserId, setBusyUserId] = useState<string | null>(null);

  const [createOpen, setCreateOpen] = useState(false);
  const [resetTarget, setResetTarget] = useState<StaffUserDTO | null>(null);
  const [deactivateTarget, setDeactivateTarget] =
    useState<StaffUserDTO | null>(null);

  const loadStaff = useCallback(async () => {
    if (!isClinicAdmin) {
      setLoading(false);
      return;
    }
    setLoading(true);
    setError(null);
    try {
      const items = await listStaffUsers();
      setStaff(items);
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message);
      } else {
        setError("Не удалось загрузить список сотрудников");
      }
    } finally {
      setLoading(false);
    }
  }, [isClinicAdmin]);

  useEffect(() => {
    void loadStaff();
  }, [loadStaff]);

  const counts = useMemo(() => {
    let active = 0;
    let inactive = 0;
    for (const item of staff) {
      if (item.is_active) active++;
      else inactive++;
    }
    return { total: staff.length, active, inactive };
  }, [staff]);

  const filteredStaff = useMemo(() => {
    const q = (query.trim() || searchQuery.trim()).toLowerCase();
    return staff.filter((item) => {
      if (filter === "active" && !item.is_active) return false;
      if (filter === "inactive" && item.is_active) return false;
      if (
        q &&
        !item.full_name.toLowerCase().includes(q) &&
        !item.email.toLowerCase().includes(q)
      ) {
        return false;
      }
      return true;
    });
  }, [staff, filter, query, searchQuery]);

  const handleRoleChange = async (
    target: StaffUserDTO,
    nextRole: ClinicStaffRole,
  ) => {
    if (target.role === nextRole) return;
    setActionError(null);
    setBusyUserId(target.id);
    try {
      const updated = await updateStaffUser(target.id, { role: nextRole });
      setStaff((prev) => prev.map((u) => (u.id === updated.id ? updated : u)));
    } catch (err) {
      setActionError(
        err instanceof ApiError ? err.message : "Не удалось обновить роль",
      );
    } finally {
      setBusyUserId(null);
    }
  };

  const handleToggleActive = async (
    target: StaffUserDTO,
    nextActive: boolean,
  ) => {
    setActionError(null);
    setBusyUserId(target.id);
    try {
      const updated = await updateStaffUser(target.id, {
        is_active: nextActive,
      });
      setStaff((prev) => prev.map((u) => (u.id === updated.id ? updated : u)));
      setDeactivateTarget(null);
    } catch (err) {
      setActionError(
        err instanceof ApiError
          ? err.message
          : "Не удалось изменить статус сотрудника",
      );
    } finally {
      setBusyUserId(null);
    }
  };

  if (!isClinicAdmin) {
    return (
      <div className="flex flex-1 items-center justify-center p-6">
        <div className="max-w-md rounded-2xl border border-primary/20 bg-surface p-6 text-center shadow-sm">
          <div className="mx-auto mb-3 flex h-11 w-11 items-center justify-center rounded-full bg-danger-bg text-danger-strong">
            <ShieldAlert className="h-5 w-5" />
          </div>
          <h1 className="text-base font-semibold text-ink">
            Раздел доступен только администратору клиники
          </h1>
          <p className="mt-1.5 text-xs text-muted">
            Управление сотрудниками, ролями и сбросом паролей доступно роли «
            {formatRoleLabel("clinic_admin")}». Свой пароль можно сменить через
            меню профиля в правом верхнем углу.
          </p>
        </div>
      </div>
    );
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
      {/* Header Bar */}
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-default bg-surface px-6 py-4">
        <div>
          <h1 className="text-lg font-semibold text-ink">Сотрудники</h1>
          <p className="mt-0.5 text-xs text-muted">
            {user.organization_name} · Активных:{" "}
            <span className="font-mono font-semibold text-ink tabular-nums">
              {counts.active}
            </span>{" "}
            из{" "}
            <span className="font-mono font-semibold text-ink tabular-nums">
              {counts.total}
            </span>
          </p>
        </div>

        <Button
          type="button"
          onClick={() => setCreateOpen(true)}
          data-testid="add-staff-btn"
        >
          <Plus className="h-4 w-4" />
          Добавить сотрудника
        </Button>
      </div>

      {/* Filters & Search */}
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-divider bg-page px-6 py-3">
        <div className="flex items-center gap-1.5">
          {(
            [
              { id: "all", label: `Все (${counts.total})` },
              { id: "active", label: `Активные (${counts.active})` },
              { id: "inactive", label: `Отключённые (${counts.inactive})` },
            ] as const
          ).map((tab) => (
            <button
              key={tab.id}
              type="button"
              onClick={() => setFilter(tab.id)}
              className={cn(
                "rounded-full px-3 py-1 text-xs font-medium transition-colors cursor-pointer",
                filter === tab.id
                  ? "bg-primary text-white"
                  : "border border-primary/20 bg-surface text-body hover:bg-surface-subtle",
              )}
            >
              {tab.label}
            </button>
          ))}
        </div>

        <div className="relative w-full max-w-xs">
          <Search className="pointer-events-none absolute top-2.5 left-3 h-3.5 w-3.5 text-muted" />
          <Input
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Поиск по имени или email"
            className="h-8 rounded-full pl-8 text-xs"
          />
        </div>
      </div>

      {/* Content */}
      <div className="min-h-0 flex-1 overflow-y-auto p-6">
        {actionError && (
          <div
            role="alert"
            className="mb-4 flex items-start gap-2 rounded-xl border border-danger-border bg-danger-bg px-3.5 py-2.5 text-xs text-danger-strong"
          >
            <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
            <span>{actionError}</span>
          </div>
        )}

        {loading ? (
          <div className="flex items-center justify-center py-12 text-sm text-muted">
            <Loader2 className="mr-2 h-4 w-4 animate-spin text-primary" />
            Загружаем сотрудников...
          </div>
        ) : error ? (
          <div
            role="alert"
            className="rounded-2xl border border-danger-border bg-danger-bg p-5 text-sm text-danger-strong"
          >
            <div>{error}</div>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="mt-3"
              onClick={() => void loadStaff()}
            >
              Повторить
            </Button>
          </div>
        ) : filteredStaff.length === 0 ? (
          <div className="rounded-2xl border border-primary/20 bg-surface p-8 text-center text-sm text-muted shadow-sm">
            Сотрудники по выбранному фильтру не найдены.
          </div>
        ) : (
          <div className="overflow-hidden rounded-2xl border border-primary/20 bg-surface shadow-sm">
            <div className="overflow-x-auto">
              <table className="w-full border-collapse text-left text-sm">
                <thead>
                  <tr className="border-b border-divider bg-page">
                    <th className="px-4 py-3 text-[11px] font-semibold tracking-widest text-muted uppercase">
                      Сотрудник
                    </th>
                    <th className="px-4 py-3 text-[11px] font-semibold tracking-widest text-muted uppercase">
                      Роль
                    </th>
                    <th className="px-4 py-3 text-[11px] font-semibold tracking-widest text-muted uppercase">
                      Статус
                    </th>
                    <th className="px-4 py-3 text-[11px] font-semibold tracking-widest text-muted uppercase">
                      Добавлен
                    </th>
                    <th className="px-4 py-3 text-right text-[11px] font-semibold tracking-widest text-muted uppercase">
                      Действия
                    </th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-divider">
                  {filteredStaff.map((member) => {
                    const isSelf = member.id === user.id;
                    const isBusy = busyUserId === member.id;
                    return (
                      <tr
                        key={member.id}
                        data-testid={`staff-row-${member.email}`}
                        className={cn(
                          "transition-colors hover:bg-page/60",
                          !member.is_active && "opacity-70",
                        )}
                      >
                        <td className="px-4 py-3">
                          <div className="flex flex-wrap items-center gap-1.5">
                            <span className="font-medium text-ink">
                              {member.full_name}
                            </span>
                            {isSelf && <Badge variant="default">Вы</Badge>}
                            {member.must_change_password && member.is_active && (
                              <Badge variant="warning">Временный пароль</Badge>
                            )}
                          </div>
                          <div className="mt-0.5 font-mono text-xs text-muted">
                            {member.email}
                          </div>
                        </td>
                        <td className="px-4 py-3">
                          {isSelf ||
                          (member.role !== "clinic_operator" &&
                            member.role !== "clinic_admin") ? (
                            <span className="text-xs font-medium text-body">
                              {formatRoleLabel(member.role)}
                            </span>
                          ) : (
                            <select
                              aria-label={`Роль для ${member.full_name}`}
                              value={member.role}
                              disabled={isBusy}
                              onChange={(e) =>
                                void handleRoleChange(
                                  member,
                                  e.target.value as ClinicStaffRole,
                                )
                              }
                              className="h-8 rounded-xl border border-default bg-surface px-2.5 text-xs text-ink focus:border-primary focus:outline-none focus:ring-2 focus:ring-primary/25 disabled:opacity-50"
                            >
                              <option value="clinic_operator">
                                Оператор клиники
                              </option>
                              <option value="clinic_admin">
                                Администратор клиники
                              </option>
                            </select>
                          )}
                        </td>
                        <td className="px-4 py-3">
                          {member.is_active ? (
                            <Badge variant="success">Активен</Badge>
                          ) : (
                            <Badge variant="danger">Отключён</Badge>
                          )}
                        </td>
                        <td className="px-4 py-3 font-mono text-xs text-muted tabular-nums">
                          {formatDateTime(member.created_at)}
                        </td>
                        <td className="px-4 py-3">
                          <div className="flex items-center justify-end gap-2">
                            {member.is_active && !isSelf && (
                              <Button
                                type="button"
                                variant="outline"
                                size="sm"
                                disabled={isBusy}
                                onClick={() => setResetTarget(member)}
                              >
                                <KeyRound className="h-3.5 w-3.5" />
                                Сбросить пароль
                              </Button>
                            )}
                            {!isSelf &&
                              (member.is_active ? (
                                <Button
                                  type="button"
                                  variant="danger"
                                  size="sm"
                                  disabled={isBusy}
                                  onClick={() => setDeactivateTarget(member)}
                                >
                                  <UserX className="h-3.5 w-3.5" />
                                  Отключить
                                </Button>
                              ) : (
                                <Button
                                  type="button"
                                  variant="outline"
                                  size="sm"
                                  disabled={isBusy}
                                  onClick={() =>
                                    void handleToggleActive(member, true)
                                  }
                                >
                                  <UserCheck className="h-3.5 w-3.5" />
                                  Включить
                                </Button>
                              ))}
                          </div>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          </div>
        )}
      </div>

      {/* Add Staff Modal */}
      <StaffFormModal
        open={createOpen}
        onClose={() => setCreateOpen(false)}
        onCreated={(res) => {
          setStaff((prev) => [res.user, ...prev]);
        }}
      />

      {/* Reset Password Modal */}
      <ResetPasswordModal
        staff={resetTarget}
        onClose={() => setResetTarget(null)}
        onReset={(res) => {
          setStaff((prev) =>
            prev.map((u) => (u.id === res.user.id ? res.user : u)),
          );
        }}
      />

      {/* Deactivate Confirmation Dialog */}
      <Dialog
        open={Boolean(deactivateTarget)}
        onClose={() => setDeactivateTarget(null)}
        title="Отключить сотрудника?"
        subtitle={
          deactivateTarget
            ? `${deactivateTarget.full_name} (${deactivateTarget.email})`
            : undefined
        }
        className="max-w-md"
      >
        <div className="space-y-4">
          <p className="text-xs leading-relaxed text-body">
            Сотрудник немедленно потеряет доступ к CRM: все его активные сессии
            перестанут работать, а повторный вход будет заблокирован. При
            необходимости учётную запись можно включить обратно.
          </p>
          <div className="flex justify-end gap-2">
            <Button
              type="button"
              variant="outline"
              onClick={() => setDeactivateTarget(null)}
              disabled={busyUserId !== null}
            >
              Отмена
            </Button>
            <Button
              type="button"
              variant="danger"
              disabled={busyUserId !== null}
              onClick={() =>
                deactivateTarget &&
                void handleToggleActive(deactivateTarget, false)
              }
            >
              Отключить доступ
            </Button>
          </div>
        </div>
      </Dialog>
    </div>
  );
}
