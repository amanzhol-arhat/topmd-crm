import {
  AlertCircle,
  Check,
  ExternalLink,
  Loader2,
  Lock,
  Plus,
  Trash2,
  UserCheck,
} from "lucide-react";
import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import {
  ApiError,
  deleteTask,
  getTask,
  listLeads,
  listProjects,
  listStaffUsers,
  listTasksPage,
  toggleTask,
} from "@/lib/api";
import { buildPath, useAppRouter } from "@/lib/router";
import { cn } from "@/lib/utils";
import type {
  LeadDTO,
  PageMeta,
  ProjectDTO,
  StaffUserDTO,
  TaskCounts,
  TaskDTO,
  UserProfile,
} from "@/types/crm";
import { CreateTaskModal } from "./CreateTaskModal";
import { TaskDetailModal } from "./TaskDetailModal";
import {
  canUserDeleteTask,
  countOverdueTasks,
  formatDueLabel,
  isMyTask,
  isTaskOverdue,
} from "./taskUtils";

type StatusFilter = "open" | "all" | "done";

interface TasksPageProps {
  user: UserProfile;
  searchQuery?: string;
  realtimeTick?: number;
  onOverdueSync?: (overdueCount: number) => void;
  onInteract?: () => void;
}

const STATUS_FILTERS: { id: StatusFilter; label: string }[] = [
  { id: "open", label: "Открытые" },
  { id: "all", label: "Все" },
  { id: "done", label: "Выполненные" },
];

function hasMoreTasks(
  isServerPaginated: boolean,
  page: PageMeta | null,
  statusFilter: StatusFilter,
  visibleCount: number,
): boolean {
  if (!page?.has_more) return false;
  if (isServerPaginated) return true;
  return statusFilter === "all" && visibleCount < page.total;
}

function chipClass(active: boolean) {
  return active
    ? "rounded-full border border-primary bg-primary-soft px-3.5 py-1 text-xs font-semibold text-primary-strong cursor-pointer"
    : "rounded-full border border-primary/20 bg-surface px-3.5 py-1 text-xs text-muted hover:bg-surface-subtle cursor-pointer";
}

export function TasksPage({
  user,
  searchQuery = "",
  realtimeTick = 0,
  onOverdueSync,
  onInteract,
}: TasksPageProps) {
  const { section, params, navigate } = useAppRouter();
  const isTeam = user.role === "topmd_team";
  const canAccess = user.role !== "topmd_support";
  const routeTaskId = section === "tasks" ? (params[0] ?? null) : null;

  const [tasks, setTasks] = useState<TaskDTO[]>([]);
  const [serverCounts, setServerCounts] = useState<TaskCounts | null>(null);
  const [page, setPage] = useState<PageMeta | null>(null);
  const [isServerPaginated, setIsServerPaginated] = useState(false);
  const [projects, setProjects] = useState<ProjectDTO[]>([]);
  const [staff, setStaff] = useState<StaffUserDTO[]>([]);
  const [leads, setLeads] = useState<LeadDTO[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [pendingIds, setPendingIds] = useState<Set<string>>(new Set());
  const [statusFilter, setStatusFilter] = useState<StatusFilter>("open");
  const [onlyMine, setOnlyMine] = useState(false);
  const [createOpen, setCreateOpen] = useState(false);
  const [selectedTask, setSelectedTask] = useState<TaskDTO | null>(null);
  const [deletingTask, setDeletingTask] = useState<TaskDTO | null>(null);
  const [deleteSubmitting, setDeleteSubmitting] = useState(false);
  const [deleteError, setDeleteError] = useState<string | null>(null);
  const [nowMs, setNowMs] = useState(() => Date.now());
  const [debouncedQuery, setDebouncedQuery] = useState(searchQuery);
  const listSeqRef = useRef(0);

  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedQuery(searchQuery), 180);
    return () => window.clearTimeout(timer);
  }, [searchQuery]);

  const load = useCallback(async () => {
    if (!canAccess) return;
    const seq = ++listSeqRef.current;
    try {
      const [taskRes, projectItems, staffItems, leadsRes] = await Promise.all([
        listTasksPage(),
        listProjects().catch(() => [] as ProjectDTO[]),
        listStaffUsers().catch(() => [] as StaffUserDTO[]),
        !isTeam ? listLeads().catch(() => null) : Promise.resolve(null),
      ]);
      if (seq !== listSeqRef.current) return;
      const paginated = Boolean(
        taskRes.page &&
          (taskRes.page.has_more ||
            (taskRes.counts?.total ?? taskRes.page.total) >
              taskRes.page.limit),
      );
      setTasks(taskRes.items);
      setServerCounts(taskRes.counts ?? null);
      setPage(taskRes.page ?? null);
      setIsServerPaginated(paginated);
      setProjects(projectItems);
      setStaff(staffItems);
      setLeads(leadsRes?.items ?? []);
      setError(null);
      setNowMs(Date.now());
    } catch (err) {
      if (seq !== listSeqRef.current) return;
      setError(
        err instanceof ApiError ? err.message : "Не удалось загрузить задачи",
      );
    } finally {
      if (seq === listSeqRef.current) {
        setLoading(false);
      }
    }
  }, [canAccess, isTeam]);

  useEffect(() => {
    void load();
  }, [load, realtimeTick]);

  // При большом числе задач (> 1 страницы) фильтрация и поиск выполняются на сервере.
  useEffect(() => {
    if (!canAccess || !isServerPaginated) return;
    const seq = ++listSeqRef.current;
    setLoading(true);
    listTasksPage({
      status: statusFilter,
      assignee: onlyMine ? "me" : undefined,
      q: debouncedQuery,
    })
      .then((res) => {
        if (seq !== listSeqRef.current) return;
        setTasks(res.items);
        if (res.counts) setServerCounts(res.counts);
        setPage(res.page ?? null);
        setError(null);
      })
      .catch((err) => {
        if (seq !== listSeqRef.current) return;
        setError(
          err instanceof ApiError ? err.message : "Не удалось загрузить задачи",
        );
      })
      .finally(() => {
        if (seq === listSeqRef.current) setLoading(false);
      });
  }, [canAccess, isServerPaginated, statusFilter, onlyMine, debouncedQuery]);

  const handleLoadMore = async () => {
    if (!canAccess || loading || loadingMore || !page?.has_more) return;
    const seq = listSeqRef.current;
    setLoadingMore(true);
    setError(null);
    try {
      const res = await listTasksPage({
        status: isServerPaginated ? statusFilter : undefined,
        assignee: isServerPaginated && onlyMine ? "me" : undefined,
        q: isServerPaginated ? debouncedQuery : undefined,
        limit: page.limit || 50,
        offset: tasks.length,
      });
      if (seq !== listSeqRef.current) return;
      setTasks((prev) => {
        const seen = new Set(prev.map((t) => t.id));
        const next = [...prev];
        for (const t of res.items) {
          if (!seen.has(t.id)) {
            seen.add(t.id);
            next.push(t);
          }
        }
        return next;
      });
      if (res.counts) setServerCounts(res.counts);
      setPage(res.page ?? null);
    } catch (err) {
      if (seq !== listSeqRef.current) return;
      setError(
        err instanceof ApiError
          ? err.message
          : "Не удалось загрузить следующие задачи",
      );
    } finally {
      if (seq === listSeqRef.current) {
        setLoadingMore(false);
      }
    }
  };

  // Open task card if URL points to /tasks/:id.
  useEffect(() => {
    if (!canAccess || !routeTaskId) return;
    const found = tasks.find((t) => t.id === routeTaskId);
    if (found) {
      setSelectedTask(found);
      return;
    }
    let active = true;
    getTask(routeTaskId)
      .then((item) => {
        if (active) setSelectedTask(item);
      })
      .catch(() => {
        // Leave modal closed if task does not exist or is inaccessible.
      });
    return () => {
      active = false;
    };
  }, [canAccess, routeTaskId, tasks]);

  // Пересчитываем просрочку раз в минуту без перезагрузки.
  useEffect(() => {
    const id = window.setInterval(() => setNowMs(Date.now()), 60_000);
    return () => window.clearInterval(id);
  }, []);

  const localOverdueCount = useMemo(
    () => countOverdueTasks(tasks, nowMs),
    [tasks, nowMs],
  );
  const overdueCount = isServerPaginated && serverCounts
    ? serverCounts.overdue
    : localOverdueCount;
  const openCount = useMemo(
    () =>
      isServerPaginated && serverCounts
        ? serverCounts.open
        : tasks.filter((t) => !t.is_done).length,
    [isServerPaginated, serverCounts, tasks],
  );
  const myOpenCount = useMemo(
    () =>
      isServerPaginated && serverCounts
        ? serverCounts.my_open
        : tasks.filter((t) => !t.is_done && isMyTask(user, t)).length,
    [isServerPaginated, serverCounts, tasks, user],
  );

  useEffect(() => {
    if (!loading && !error) {
      onOverdueSync?.(overdueCount);
    }
  }, [overdueCount, loading, error, onOverdueSync]);

  const visibleTasks = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return tasks.filter((t) => {
      if (statusFilter === "open" && t.is_done) return false;
      if (statusFilter === "done" && !t.is_done) return false;
      if (onlyMine && !isMyTask(user, t)) return false;
      if (q) {
        const haystack =
          `${t.title} ${t.project_name ?? ""} ${t.lead_code ?? ""} ${t.assignee_label}`.toLowerCase();
        if (!haystack.includes(q)) return false;
      }
      return true;
    });
  }, [tasks, statusFilter, onlyMine, user, searchQuery]);

  const orgNames = useMemo(() => {
    const map = new Map<string, string>();
    for (const p of projects) map.set(p.organization_id, p.organization_name);
    return map;
  }, [projects]);

  const handleOpenTaskCard = (task: TaskDTO) => {
    onInteract?.();
    setSelectedTask(task);
    // Refresh latest state from GET /api/tasks/{id} in the background.
    getTask(task.id)
      .then((fresh) => {
        setTasks((prev) => prev.map((t) => (t.id === fresh.id ? fresh : t)));
        setSelectedTask((cur) => (cur?.id === fresh.id ? fresh : cur));
      })
      .catch(() => {
        // Keep cached task open if background refresh fails.
      });
  };

  const handleCloseTaskCard = () => {
    setSelectedTask(null);
    if (routeTaskId) {
      navigate("/tasks", { replace: true });
    }
  };

  const handleOpenLead = (leadCode: string) => {
    setSelectedTask(null);
    navigate(buildPath(["leads", leadCode]));
  };

  const handleToggle = async (task: TaskDTO) => {
    if (pendingIds.has(task.id)) return;
    setPendingIds((prev) => new Set(prev).add(task.id));
    // Оптимистично переключаем чекбокс, откатываем при ошибке.
    setTasks((prev) =>
      prev.map((t) => (t.id === task.id ? { ...t, is_done: !t.is_done } : t)),
    );
    try {
      const updated = await toggleTask(task.id);
      setTasks((prev) =>
        prev.map((t) => (t.id === updated.id ? { ...t, ...updated } : t)),
      );
      setError(null);
    } catch (err) {
      setTasks((prev) => prev.map((t) => (t.id === task.id ? task : t)));
      setError(
        err instanceof ApiError ? err.message : "Не удалось обновить задачу",
      );
    } finally {
      setPendingIds((prev) => {
        const next = new Set(prev);
        next.delete(task.id);
        return next;
      });
    }
  };

  const handleCreated = (task: TaskDTO) => {
    setCreateOpen(false);
    setTasks((prev) => [task, ...prev]);
    setNowMs(Date.now());
  };

  const handleUpdated = (updated: TaskDTO) => {
    setTasks((prev) => prev.map((t) => (t.id === updated.id ? updated : t)));
    setSelectedTask(null);
    setNowMs(Date.now());
    if (routeTaskId) {
      navigate("/tasks", { replace: true });
    }
  };

  const openDeleteDialog = (task: TaskDTO) => {
    setDeleteError(null);
    setDeletingTask(task);
  };

  const closeDeleteDialog = () => {
    if (deleteSubmitting) return;
    setDeletingTask(null);
    setDeleteError(null);
  };

  const handleConfirmDelete = async () => {
    if (!deletingTask || deleteSubmitting) return;
    setDeleteSubmitting(true);
    setDeleteError(null);
    try {
      await deleteTask(deletingTask.id);
      setTasks((prev) => prev.filter((t) => t.id !== deletingTask.id));
      if (selectedTask?.id === deletingTask.id) {
        setSelectedTask(null);
        if (routeTaskId) {
          navigate("/tasks", { replace: true });
        }
      }
      setDeletingTask(null);
      setError(null);
    } catch (err) {
      setDeleteError(
        err instanceof ApiError ? err.message : "Не удалось удалить задачу",
      );
    } finally {
      setDeleteSubmitting(false);
    }
  };

  if (!canAccess) {
    return (
      <div className="flex flex-1 items-center justify-center p-6">
        <div className="flex max-w-md items-start gap-3 rounded-2xl border border-primary/20 bg-surface p-5 text-sm text-body shadow-sm">
          <Lock className="mt-0.5 h-5 w-5 shrink-0 text-muted" />
          <div>
            <div className="font-semibold text-ink">Раздел недоступен</div>
            <p className="mt-1 text-muted">
              Задачи клиник и внутренние задачи TopMD не показываются роли
              «Поддержка TopMD».
            </p>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div onScroll={onInteract} className="flex-1 overflow-y-auto p-6">
      <div className="mx-auto flex max-w-5xl flex-col gap-4">
        <div className="flex flex-wrap items-center gap-3">
          <div>
            <h1 className="text-lg font-semibold text-ink">Задачи</h1>
            <p className="text-xs text-muted">
              Открыто:{" "}
              <b className="font-mono text-ink tabular-nums">{openCount}</b>
              {" · "}
              просрочено:{" "}
              <b
                data-testid="tasks-overdue-count"
                className={cn(
                  "font-mono tabular-nums",
                  overdueCount > 0 ? "text-danger-strong" : "text-ink",
                )}
              >
                {overdueCount}
              </b>
            </p>
          </div>
          <div className="ml-auto">
            <Button size="sm" onClick={() => setCreateOpen(true)}>
              <Plus className="h-3.5 w-3.5" />
              Задача
            </Button>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {STATUS_FILTERS.map((f) => (
            <button
              key={f.id}
              type="button"
              aria-pressed={statusFilter === f.id}
              onClick={() => setStatusFilter(f.id)}
              className={chipClass(statusFilter === f.id)}
            >
              {f.label}
            </button>
          ))}

          <span aria-hidden="true" className="mx-1 h-4 w-px bg-divider" />

          <button
            type="button"
            data-testid="tasks-filter-mine"
            aria-pressed={onlyMine}
            onClick={() => setOnlyMine((prev) => !prev)}
            className={cn(
              "inline-flex items-center gap-1.5",
              chipClass(onlyMine),
            )}
          >
            <UserCheck className="h-3.5 w-3.5" />
            Мои
            {myOpenCount > 0 && (
              <span className="font-mono text-[11px] tabular-nums">
                ({myOpenCount})
              </span>
            )}
          </button>
        </div>

        {error && (
          <div
            role="alert"
            className="flex items-start gap-2 rounded-md border border-danger-border bg-danger-bg px-3 py-2 text-xs text-danger-strong"
          >
            <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
            <span>{error}</span>
          </div>
        )}

        <div className="rounded-2xl border border-primary/20 bg-surface shadow-sm">
          {loading ? (
            <div className="flex items-center justify-center gap-2 p-8 text-sm text-muted">
              <Loader2 className="h-4 w-4 animate-spin text-primary" />
              Загружаем задачи...
            </div>
          ) : visibleTasks.length === 0 ? (
            <div className="p-8 text-center text-sm text-muted">
              {onlyMine
                ? "На вас пока нет задач по выбранному фильтру"
                : statusFilter === "open"
                  ? "Открытых задач нет 🎉"
                  : "Задач не найдено"}
            </div>
          ) : (
            <ul aria-label="Список задач" className="divide-y divide-divider">
              {visibleTasks.map((task) => {
                const overdue = isTaskOverdue(task, nowMs);
                const pending = pendingIds.has(task.id);
                const canDeleteRow = canUserDeleteTask(user, task);
                return (
                  <li
                    key={task.id}
                    data-testid="task-row"
                    className="flex items-start gap-3 px-4 py-3 transition-colors hover:bg-page/60"
                  >
                    <button
                      type="button"
                      role="checkbox"
                      aria-checked={task.is_done}
                      aria-label={`Отметить «${task.title}» ${task.is_done ? "невыполненной" : "выполненной"}`}
                      disabled={pending}
                      onClick={() => {
                        onInteract?.();
                        void handleToggle(task);
                      }}
                      className={cn(
                        "mt-px flex h-5 w-5 shrink-0 items-center justify-center rounded border transition-colors cursor-pointer disabled:cursor-wait",
                        task.is_done
                          ? "border-success bg-success text-white"
                          : "border-control bg-surface hover:border-primary",
                      )}
                    >
                      {task.is_done && <Check className="h-3.5 w-3.5" />}
                    </button>

                    <div className="min-w-0 flex-1">
                      <button
                        type="button"
                        onClick={() => handleOpenTaskCard(task)}
                        className={cn(
                          "block w-full text-left text-sm transition-colors hover:text-primary cursor-pointer",
                          task.is_done
                            ? "text-stage-nocall line-through"
                            : "text-ink",
                        )}
                      >
                        {task.title}
                      </button>
                      {(isTeam || task.project_name || task.lead_code) && (
                        <div className="mt-1 flex flex-wrap items-center gap-1.5">
                          {isTeam && (
                            <span
                              className={cn(
                                "rounded-full px-2.5 py-0.5 text-[11px] font-semibold",
                                task.scope === "internal"
                                  ? "bg-internal-bg text-internal-fg"
                                  : "bg-success-bg text-success-strong",
                              )}
                            >
                              {task.scope === "internal"
                                ? `Внутренняя · ${orgNames.get(task.organization_id) ?? task.organization_id}`
                                : (orgNames.get(task.organization_id) ??
                                  task.organization_id)}
                            </span>
                          )}
                          {task.project_name && (
                            <span className="rounded-full bg-surface-muted px-2.5 py-0.5 text-xs text-body">
                              {task.project_name}
                            </span>
                          )}
                          {task.lead_code && (
                            <button
                              type="button"
                              data-testid={`task-lead-link-${task.lead_code}`}
                              onClick={() => handleOpenLead(task.lead_code!)}
                              title={`Открыть заявку ${task.lead_code}`}
                              className="inline-flex items-center gap-1 rounded-full bg-primary-subtle px-2.5 py-0.5 font-mono text-xs font-medium text-primary-strong transition-colors hover:bg-primary-soft hover:underline cursor-pointer tabular-nums"
                            >
                              {task.lead_code}
                              <ExternalLink className="h-2.5 w-2.5" />
                            </button>
                          )}
                        </div>
                      )}
                    </div>

                    <button
                      type="button"
                      onClick={() => handleOpenTaskCard(task)}
                      className="hidden w-44 shrink-0 truncate pt-0.5 text-left text-xs text-muted hover:text-ink cursor-pointer md:block"
                      title={task.assignee_label}
                    >
                      {task.assignee_label || "—"}
                    </button>

                    <button
                      type="button"
                      data-testid="task-due"
                      onClick={() => handleOpenTaskCard(task)}
                      className={cn(
                        "w-28 shrink-0 pt-0.5 text-right font-mono text-xs font-semibold cursor-pointer tabular-nums",
                        overdue ? "text-danger-strong" : "text-muted",
                      )}
                    >
                      {overdue && <span className="sr-only">Просрочено: </span>}
                      {formatDueLabel(task.due_at, nowMs)}
                    </button>

                    {canDeleteRow && (
                      <button
                        type="button"
                        disabled={pending}
                        onClick={() => openDeleteDialog(task)}
                        aria-label={`Удалить задачу «${task.title}»`}
                        title="Удалить задачу"
                        className="shrink-0 rounded-full p-1.5 text-subtle transition-colors hover:bg-danger-bg hover:text-danger-strong cursor-pointer disabled:cursor-not-allowed disabled:opacity-50"
                      >
                        <Trash2 className="h-4 w-4" />
                      </button>
                    )}
                  </li>
                );
              })}
            </ul>
          )}

          {hasMoreTasks(isServerPaginated, page, statusFilter, visibleTasks.length) && (
            <div className="flex items-center justify-between gap-3 border-t border-divider bg-surface-subtle px-4 py-2.5 text-xs text-muted">
              <span>
                Показано{" "}
                <strong className="font-mono font-semibold text-ink tabular-nums">
                  {visibleTasks.length}
                </strong>{" "}
                из{" "}
                <strong className="font-mono font-semibold text-ink tabular-nums">
                  {page?.total ?? visibleTasks.length}
                </strong>
              </span>
              <Button
                type="button"
                variant="outline"
                size="sm"
                data-testid="tasks-load-more"
                onClick={() => void handleLoadMore()}
                disabled={loadingMore}
              >
                {loadingMore && (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                )}
                Показать ещё
              </Button>
            </div>
          )}
        </div>
      </div>

      <CreateTaskModal
        open={createOpen}
        user={user}
        projects={projects}
        staff={staff}
        leads={leads}
        onClose={() => setCreateOpen(false)}
        onCreated={handleCreated}
      />

      <TaskDetailModal
        task={selectedTask}
        user={user}
        projects={projects}
        staff={staff}
        onClose={handleCloseTaskCard}
        onUpdated={handleUpdated}
        onRequestDelete={(task) => openDeleteDialog(task)}
        onOpenLead={handleOpenLead}
      />

      <Dialog
        open={deletingTask !== null}
        onClose={closeDeleteDialog}
        title="Удалить задачу?"
        subtitle="Действие нельзя отменить."
      >
        <div className="space-y-4">
          {deleteError && (
            <div
              role="alert"
              className="flex items-start gap-2 rounded-md border border-danger-border bg-danger-bg px-3 py-2 text-xs text-danger-strong"
            >
              <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
              <span>{deleteError}</span>
            </div>
          )}
          <p className="text-sm text-body">
            Задача <b className="text-ink">«{deletingTask?.title}»</b> будет
            удалена навсегда.
          </p>
          <div className="flex items-center justify-end gap-2 border-t border-divider pt-3">
            <Button
              type="button"
              variant="outline"
              disabled={deleteSubmitting}
              onClick={closeDeleteDialog}
            >
              Отмена
            </Button>
            <Button
              type="button"
              variant="danger"
              disabled={deleteSubmitting}
              onClick={() => void handleConfirmDelete()}
            >
              {deleteSubmitting ? "Удаляем..." : "Удалить"}
            </Button>
          </div>
        </div>
      </Dialog>
    </div>
  );
}
