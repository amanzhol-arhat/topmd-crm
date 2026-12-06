import { AlertCircle, Link2 } from "lucide-react";
import { useEffect, useState, type FormEvent } from "react";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { ApiError, createTask } from "@/lib/api";
import type {
  CreateTaskPayload,
  LeadDTO,
  ProjectDTO,
  StaffUserDTO,
  TaskDTO,
  UserProfile,
} from "@/types/crm";
import { almatyLocalInputToRFC3339 } from "./taskUtils";

export interface TaskLeadBinding {
  id: string;
  code: string;
  need?: string;
}

interface CreateTaskModalProps {
  open: boolean;
  user: UserProfile;
  projects: ProjectDTO[];
  staff?: StaffUserDTO[];
  leads?: LeadDTO[];
  defaultLead?: TaskLeadBinding | null;
  onClose: () => void;
  onCreated: (task: TaskDTO) => void;
}

const SELECT_CLASS =
  "h-9 w-full rounded-xl border border-default bg-surface px-3 text-sm text-ink focus:border-primary focus:outline-none focus:ring-2 focus:ring-primary/20";

export function CreateTaskModal({
  open,
  user,
  projects,
  staff = [],
  leads = [],
  defaultLead = null,
  onClose,
  onCreated,
}: CreateTaskModalProps) {
  const isTeam = user.role === "topmd_team";
  const [title, setTitle] = useState("");
  const [projectId, setProjectId] = useState("");
  const [leadId, setLeadId] = useState("");
  const [assigneeId, setAssigneeId] = useState("");
  const [due, setDue] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const reset = () => {
    setTitle("");
    setProjectId("");
    setLeadId(defaultLead?.id ?? "");
    setAssigneeId("");
    setDue("");
    setError(null);
  };

  useEffect(() => {
    if (!open) return;
    setLeadId(defaultLead?.id ?? "");
    setTitle(
      defaultLead ? `Перезвонить по заявке ${defaultLead.code}` : "",
    );
    setProjectId("");
    setAssigneeId("");
    setDue("");
    setError(null);
  }, [open, defaultLead]);

  const handleClose = () => {
    reset();
    onClose();
  };

  const activeColleagues = staff.filter((s) => s.is_active && s.id !== user.id);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);

    if (!title.trim()) {
      setError("Опишите задачу");
      return;
    }

    const project = projects.find((p) => p.id === projectId);

    let dueAt: string | undefined;
    if (due.trim()) {
      dueAt = almatyLocalInputToRFC3339(due);
      if (!dueAt) {
        setError("Некорректный срок");
        return;
      }
    }

    const effectiveLeadId = defaultLead?.id ?? (leadId.trim() || undefined);

    const payload: CreateTaskPayload = {
      title: title.trim(),
      project_id: project?.id,
      lead_id: !isTeam ? effectiveLeadId : undefined,
      assignee_id: assigneeId || undefined,
      due_at: dueAt,
    };
    if (isTeam) {
      // topmd_team создаёт только внутренние задачи; клиника определяется выбранным проектом.
      payload.scope = "internal";
      payload.organization_id = project?.organization_id ?? user.organization_id;
    }

    setSubmitting(true);
    try {
      const task = await createTask(payload);
      reset();
      onCreated(task);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Не удалось создать задачу");
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Dialog
      open={open}
      onClose={handleClose}
      title="Новая задача"
      subtitle={
        defaultLead
          ? `Задача будет привязана к заявке ${defaultLead.code}`
          : isTeam
            ? "Внутренняя задача TopMD: её видит только команда, операторы клиник — нет."
            : "Задача появится в чек-листе вашей клиники."
      }
    >
      <form onSubmit={handleSubmit} className="space-y-3.5">
        {error && (
          <div
            role="alert"
            className="flex items-start gap-2 rounded-md border border-danger-border bg-danger-bg px-3 py-2 text-xs text-danger-strong"
          >
            <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
            <span>{error}</span>
          </div>
        )}

        {defaultLead && (
          <div
            data-testid="create-task-linked-lead"
            className="flex items-center gap-2 rounded-xl border border-primary/20 bg-primary-subtle px-3 py-2 text-xs text-primary-strong"
          >
            <Link2 className="h-3.5 w-3.5 shrink-0" />
            <span className="font-mono font-semibold tabular-nums">
              {defaultLead.code}
            </span>
            {defaultLead.need && (
              <span className="truncate text-body">— {defaultLead.need}</span>
            )}
          </div>
        )}

        <div className="space-y-1">
          <label htmlFor="create-task-title" className="block text-xs font-medium text-body">
            Задача *
          </label>
          <Input
            id="create-task-title"
            value={title}
            onChange={(e) => setTitle(e.target.value)}
            placeholder="Перезвонить пациенту по ночной заявке"
            maxLength={300}
          />
        </div>

        <div className="space-y-1">
          <label htmlFor="create-task-project" className="block text-xs font-medium text-body">
            Проект
          </label>
          <select
            id="create-task-project"
            value={projectId}
            onChange={(e) => setProjectId(e.target.value)}
            className={SELECT_CLASS}
          >
            <option value="">— без проекта —</option>
            {projects.map((p) => (
              <option key={p.id} value={p.id}>
                {isTeam ? `${p.organization_name} · ${p.name}` : p.name}
              </option>
            ))}
          </select>
        </div>

        {!isTeam && !defaultLead && leads.length > 0 && (
          <div className="space-y-1">
            <label htmlFor="create-task-lead" className="block text-xs font-medium text-body">
              Заявка
            </label>
            <select
              id="create-task-lead"
              value={leadId}
              onChange={(e) => setLeadId(e.target.value)}
              className={SELECT_CLASS}
            >
              <option value="">— без привязки к заявке —</option>
              {leads.map((l) => (
                <option key={l.id} value={l.id}>
                  {l.code} · {l.contact.display_name}
                  {l.need ? ` — ${l.need}` : ""}
                </option>
              ))}
            </select>
          </div>
        )}

        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div className="space-y-1">
            <label htmlFor="create-task-assignee" className="block text-xs font-medium text-body">
              Исполнитель
            </label>
            <select
              id="create-task-assignee"
              value={assigneeId}
              onChange={(e) => setAssigneeId(e.target.value)}
              className={SELECT_CLASS}
            >
              <option value="">{user.full_name} (я)</option>
              {activeColleagues.map((member) => (
                <option key={member.id} value={member.id}>
                  {member.full_name}
                </option>
              ))}
            </select>
          </div>
          <div className="space-y-1">
            <label htmlFor="create-task-due" className="block text-xs font-medium text-body">
              Срок (Алматы)
            </label>
            <Input
              id="create-task-due"
              type="datetime-local"
              value={due}
              onChange={(e) => setDue(e.target.value)}
            />
          </div>
        </div>

        <div className="flex items-center justify-end gap-2 border-t border-divider pt-3">
          <Button type="button" variant="outline" onClick={handleClose}>
            Отмена
          </Button>
          <Button type="submit" disabled={submitting}>
            {submitting ? "Создаём..." : "Создать задачу"}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
