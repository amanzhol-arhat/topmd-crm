import { AlertCircle } from "lucide-react";
import { useState, type FormEvent } from "react";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { ApiError, createTask } from "@/lib/api";
import type {
  CreateTaskPayload,
  ProjectDTO,
  TaskDTO,
  UserProfile,
} from "@/types/crm";
import { almatyLocalInputToRFC3339 } from "./taskUtils";

interface CreateTaskModalProps {
  open: boolean;
  user: UserProfile;
  projects: ProjectDTO[];
  onClose: () => void;
  onCreated: (task: TaskDTO) => void;
}

const SELECT_CLASS =
  "h-9 w-full rounded-md border border-[#DCE3EA] bg-white px-3 text-sm text-[#1B2733] focus:border-[#1769C2] focus:outline-none focus:ring-2 focus:ring-[#1769C2]/20";

export function CreateTaskModal({
  open,
  user,
  projects,
  onClose,
  onCreated,
}: CreateTaskModalProps) {
  const isTeam = user.role === "topmd_team";
  const [title, setTitle] = useState("");
  const [projectId, setProjectId] = useState("");
  const [assigneeLabel, setAssigneeLabel] = useState("");
  const [due, setDue] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const reset = () => {
    setTitle("");
    setProjectId("");
    setAssigneeLabel("");
    setDue("");
    setError(null);
  };

  const handleClose = () => {
    reset();
    onClose();
  };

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

    const payload: CreateTaskPayload = {
      title: title.trim(),
      project_id: project?.id,
      assignee_label: assigneeLabel.trim() || undefined,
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
        isTeam
          ? "Внутренняя задача TopMD: её видит только команда, операторы клиник — нет."
          : "Задача появится в чек-листе вашей клиники."
      }
    >
      <form onSubmit={handleSubmit} className="space-y-3.5">
        {error && (
          <div
            role="alert"
            className="flex items-start gap-2 rounded-md border border-[#F8C6C6] bg-[#FDE8E8] px-3 py-2 text-xs text-[#B42323]"
          >
            <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
            <span>{error}</span>
          </div>
        )}

        <div className="space-y-1">
          <label htmlFor="create-task-title" className="block text-xs font-medium text-[#33414E]">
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
          <label htmlFor="create-task-project" className="block text-xs font-medium text-[#33414E]">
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

        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div className="space-y-1">
            <label htmlFor="create-task-assignee" className="block text-xs font-medium text-[#33414E]">
              Ответственный
            </label>
            <Input
              id="create-task-assignee"
              value={assigneeLabel}
              onChange={(e) => setAssigneeLabel(e.target.value)}
              placeholder={user.full_name}
              maxLength={120}
            />
          </div>
          <div className="space-y-1">
            <label htmlFor="create-task-due" className="block text-xs font-medium text-[#33414E]">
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

        <div className="flex items-center justify-end gap-2 border-t border-[#E6EBF0] pt-3">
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
