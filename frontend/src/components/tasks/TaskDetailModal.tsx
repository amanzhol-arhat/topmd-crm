import {
  AlertCircle,
  Check,
  ExternalLink,
  Trash2,
  X,
} from "lucide-react";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { ApiError, updateTask } from "@/lib/api";
import { formatDateTime } from "@/lib/format";
import { cn } from "@/lib/utils";
import type {
  ProjectDTO,
  StaffUserDTO,
  TaskDTO,
  UpdateTaskPayload,
  UserProfile,
} from "@/types/crm";
import {
  almatyLocalInputToRFC3339,
  canUserDeleteTask,
  rfc3339ToAlmatyLocalInput,
} from "./taskUtils";

interface TaskDetailModalProps {
  task: TaskDTO | null;
  user: UserProfile;
  projects: ProjectDTO[];
  staff: StaffUserDTO[];
  onClose: () => void;
  onUpdated: (task: TaskDTO) => void;
  onRequestDelete: (task: TaskDTO) => void;
  onOpenLead?: (leadCode: string) => void;
}

const SELECT_CLASS =
  "h-9 w-full rounded-xl border border-default bg-surface px-3 text-sm text-ink focus:border-primary focus:outline-none focus:ring-2 focus:ring-primary/20";

export function TaskDetailModal({
  task,
  user,
  projects,
  staff,
  onClose,
  onUpdated,
  onRequestDelete,
  onOpenLead,
}: TaskDetailModalProps) {
  const isTeam = user.role === "topmd_team";
  const [title, setTitle] = useState("");
  const [projectId, setProjectId] = useState("");
  const [assigneeId, setAssigneeId] = useState("");
  const [due, setDue] = useState("");
  const [isDone, setIsDone] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const initializedTaskIdRef = useRef<string | null>(null);

  useEffect(() => {
    if (!task) {
      initializedTaskIdRef.current = null;
      return;
    }
    if (initializedTaskIdRef.current === task.id) {
      return;
    }
    initializedTaskIdRef.current = task.id;
    setTitle(task.title);
    setProjectId(task.project_id ?? "");
    setAssigneeId(task.assignee_id ?? "");
    setDue(rfc3339ToAlmatyLocalInput(task.due_at));
    setIsDone(task.is_done);
    setError(null);
    setSubmitting(false);
  }, [task]);

  if (!task) return null;

  const canDelete = canUserDeleteTask(user, task);
  const availableProjects = projects.filter(
    (p) => p.organization_id === task.organization_id,
  );
  const activeStaff = staff.filter((s) => s.is_active);
  const hasCurrentAssigneeInStaff =
    Boolean(task.assignee_id) &&
    activeStaff.some((s) => s.id === task.assignee_id);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);

    if (!title.trim()) {
      setError("Опишите задачу");
      return;
    }

    let dueAtPayload: string | null | undefined;
    if (due.trim()) {
      const converted = almatyLocalInputToRFC3339(due);
      if (!converted) {
        setError("Некорректный срок");
        return;
      }
      dueAtPayload = converted;
    } else if (task.due_at) {
      dueAtPayload = null;
    }

    const payload: UpdateTaskPayload = {
      title: title.trim(),
      project_id: projectId,
      is_done: isDone,
    };

    if (assigneeId !== (task.assignee_id ?? "")) {
      payload.assignee_id = assigneeId;
      if (!assigneeId) {
        payload.assignee_label = "";
      }
    }

    if (dueAtPayload !== undefined) {
      payload.due_at = dueAtPayload;
    }

    setSubmitting(true);
    try {
      const updated = await updateTask(task.id, payload);
      onUpdated(updated);
    } catch (err) {
      setError(
        err instanceof ApiError ? err.message : "Не удалось сохранить задачу",
      );
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Dialog
      open={true}
      onClose={onClose}
      title="Карточка задачи"
      subtitle={`Создана ${formatDateTime(task.created_at)}`}
    >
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

        <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-primary/15 bg-page px-3 py-2.5">
          <button
            type="button"
            onClick={() => setIsDone((prev) => !prev)}
            className={cn(
              "inline-flex items-center gap-2 rounded-full border px-3 py-1 text-xs font-semibold transition-colors cursor-pointer",
              isDone
                ? "border-success bg-success text-white"
                : "border-primary/25 bg-surface text-body hover:bg-surface-subtle",
            )}
          >
            <Check className="h-3.5 w-3.5" />
            {isDone ? "Выполнена" : "В работе"}
          </button>

          {task.lead_code && (
            <button
              type="button"
              data-testid="task-card-open-lead"
              onClick={() => onOpenLead?.(task.lead_code!)}
              className="inline-flex items-center gap-1.5 rounded-full border border-primary/25 bg-primary-subtle px-3 py-1 font-mono text-xs font-semibold text-primary-strong transition-colors hover:bg-primary-soft cursor-pointer tabular-nums"
            >
              Заявка {task.lead_code}
              <ExternalLink className="h-3 w-3" />
            </button>
          )}
        </div>

        <div className="space-y-1">
          <label
            htmlFor="edit-task-title"
            className="block text-xs font-medium text-body"
          >
            Задача *
          </label>
          <Input
            id="edit-task-title"
            value={title}
            onChange={(e) => setTitle(e.target.value)}
            maxLength={300}
          />
        </div>

        <div className="space-y-1">
          <label
            htmlFor="edit-task-project"
            className="block text-xs font-medium text-body"
          >
            Проект
          </label>
          <select
            id="edit-task-project"
            value={projectId}
            onChange={(e) => setProjectId(e.target.value)}
            className={SELECT_CLASS}
          >
            <option value="">— без проекта —</option>
            {availableProjects.map((p) => (
              <option key={p.id} value={p.id}>
                {isTeam ? `${p.organization_name} · ${p.name}` : p.name}
              </option>
            ))}
          </select>
        </div>

        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div className="space-y-1">
            <label
              htmlFor="edit-task-assignee"
              className="block text-xs font-medium text-body"
            >
              Исполнитель
            </label>
            <select
              id="edit-task-assignee"
              value={assigneeId}
              onChange={(e) => setAssigneeId(e.target.value)}
              className={SELECT_CLASS}
            >
              <option value="">
                {!task.assignee_id && task.assignee_label
                  ? `${task.assignee_label} (без привязки)`
                  : "— не назначен —"}
              </option>
              {task.assignee_id && !hasCurrentAssigneeInStaff && (
                <option value={task.assignee_id}>
                  {task.assignee_label || "Текущий исполнитель"}
                </option>
              )}
              {activeStaff.map((member) => (
                <option key={member.id} value={member.id}>
                  {member.id === user.id
                    ? `${member.full_name} (я)`
                    : member.full_name}
                </option>
              ))}
            </select>
          </div>

          <div className="space-y-1">
            <div className="flex items-center justify-between">
              <label
                htmlFor="edit-task-due"
                className="block text-xs font-medium text-body"
              >
                Срок (Алматы)
              </label>
              {due && (
                <button
                  type="button"
                  onClick={() => setDue("")}
                  className="inline-flex items-center gap-0.5 text-[11px] text-muted hover:text-danger-strong cursor-pointer"
                >
                  <X className="h-3 w-3" />
                  Снять
                </button>
              )}
            </div>
            <Input
              id="edit-task-due"
              type="datetime-local"
              value={due}
              onChange={(e) => setDue(e.target.value)}
            />
          </div>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-2 border-t border-divider pt-3">
          <div>
            {canDelete && (
              <Button
                type="button"
                variant="danger"
                size="sm"
                disabled={submitting}
                onClick={() => onRequestDelete(task)}
              >
                <Trash2 className="h-3.5 w-3.5" />
                Удалить задачу
              </Button>
            )}
          </div>
          <div className="flex items-center gap-2">
            <Button
              type="button"
              variant="outline"
              disabled={submitting}
              onClick={onClose}
            >
              Отмена
            </Button>
            <Button type="submit" disabled={submitting}>
              {submitting ? "Сохраняем..." : "Сохранить"}
            </Button>
          </div>
        </div>
      </form>
    </Dialog>
  );
}
