import { AlertCircle } from "lucide-react";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Input, Textarea } from "@/components/ui/input";
import { ApiError, createProject, updateProject } from "@/lib/api";
import {
  PROJECT_CHANNELS,
  PROJECT_STATES,
  PROJECT_STATE_ORDER,
  type ProjectChannelId,
  type ProjectDTO,
  type ProjectStateId,
} from "@/types/crm";
import { TagInput } from "./TagInput";

export interface OrganizationOption {
  id: string;
  name: string;
}

interface ProjectModalProps {
  open: boolean;
  project: ProjectDTO | null;
  organizations: OrganizationOption[];
  defaultOrganizationId: string;
  existingTags: string[];
  onClose: () => void;
  onSaved: (project: ProjectDTO, mode: "create" | "edit") => void;
}

const SELECT_CLASS =
  "h-9 w-full rounded-md border border-[#DCE3EA] bg-white px-3 text-sm text-[#1B2733] focus:border-[#1769C2] focus:outline-none focus:ring-2 focus:ring-[#1769C2]/20 disabled:cursor-not-allowed disabled:bg-[#EEF2F6] disabled:opacity-70";

export function ProjectModal({
  open,
  project,
  organizations,
  defaultOrganizationId,
  existingTags,
  onClose,
  onSaved,
}: ProjectModalProps) {
  const isEdit = project !== null;
  const [organizationId, setOrganizationId] = useState(defaultOrganizationId);
  const [name, setName] = useState("");
  const [channel, setChannel] = useState<ProjectChannelId>("voice");
  const [state, setState] = useState<ProjectStateId>("dev");
  const [tags, setTags] = useState<string[]>([]);
  const [currentStatus, setCurrentStatus] = useState("");
  const [nextStep, setNextStep] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const initialOrgRef = useRef(organizations[0]?.id ?? defaultOrganizationId);
  initialOrgRef.current = organizations[0]?.id ?? defaultOrganizationId;

  const projectRef = useRef(project);
  projectRef.current = project;
  const projectKey = project?.id ?? null;

  useEffect(() => {
    if (!open) return;
    const current = projectRef.current;
    if (current) {
      setOrganizationId(current.organization_id);
      setName(current.name);
      setChannel(current.channel);
      setState(current.state);
      setTags([...current.tags]);
      setCurrentStatus(current.current_status);
      setNextStep(current.next_step);
    } else {
      setOrganizationId(initialOrgRef.current);
      setName("");
      setChannel("voice");
      setState("dev");
      setTags([]);
      setCurrentStatus("");
      setNextStep("");
    }
    setError(null);
  }, [open, projectKey]);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);

    const trimmedName = name.trim();
    if (!trimmedName) {
      setError("Укажите название проекта");
      return;
    }

    setSubmitting(true);
    try {
      if (project) {
        const updated = await updateProject(project.id, {
          name: trimmedName,
          channel,
          state,
          tags,
          current_status: currentStatus.trim(),
          next_step: nextStep.trim(),
        });
        onSaved(updated, "edit");
      } else {
        const created = await createProject({
          organization_id: organizationId || defaultOrganizationId,
          name: trimmedName,
          channel,
          state,
          tags,
          current_status: currentStatus.trim(),
          next_step: nextStep.trim(),
        });
        onSaved(created, "create");
      }
    } catch (err) {
      setError(
        err instanceof ApiError
          ? err.message
          : isEdit
            ? "Не удалось сохранить проект"
            : "Не удалось создать проект",
      );
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={isEdit ? "Редактировать проект" : "Новый проект"}
      subtitle={
        isEdit
          ? `Организация: ${project.organization_name}`
          : "Добавьте проект внедрения для клиники или внутренней платформы TopMD."
      }
      className="max-h-[90vh] overflow-y-auto"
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

        {!isEdit && (
          <div className="space-y-1">
            <label
              htmlFor="project-org"
              className="block text-xs font-medium text-[#33414E]"
            >
              Организация *
            </label>
            <select
              id="project-org"
              value={organizationId}
              onChange={(e) => setOrganizationId(e.target.value)}
              className={SELECT_CLASS}
            >
              {organizations.map((org) => (
                <option key={org.id} value={org.id}>
                  {org.name}
                </option>
              ))}
            </select>
          </div>
        )}

        <div className="space-y-1">
          <label
            htmlFor="project-name"
            className="block text-xs font-medium text-[#33414E]"
          >
            Название проекта *
          </label>
          <Input
            id="project-name"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="Голосовой агент (входящие)"
            maxLength={200}
          />
        </div>

        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div className="space-y-1">
            <label
              htmlFor="project-channel"
              className="block text-xs font-medium text-[#33414E]"
            >
              Канал *
            </label>
            <select
              id="project-channel"
              value={channel}
              onChange={(e) => setChannel(e.target.value as ProjectChannelId)}
              className={SELECT_CLASS}
            >
              {PROJECT_CHANNELS.map((ch) => (
                <option key={ch.id} value={ch.id}>
                  {ch.label}
                </option>
              ))}
            </select>
          </div>

          <div className="space-y-1">
            <label
              htmlFor="project-state"
              className="block text-xs font-medium text-[#33414E]"
            >
              Статус
            </label>
            <select
              id="project-state"
              value={state}
              onChange={(e) => setState(e.target.value as ProjectStateId)}
              className={SELECT_CLASS}
            >
              {PROJECT_STATE_ORDER.map((id) => (
                <option key={id} value={id}>
                  {PROJECT_STATES[id].label}
                </option>
              ))}
            </select>
          </div>
        </div>

        <div className="space-y-1">
          <label
            htmlFor="project-tags"
            className="block text-xs font-medium text-[#33414E]"
          >
            Теги
          </label>
          <TagInput
            key={open ? (project?.id ?? "new") : "closed"}
            id="project-tags"
            value={tags}
            onChange={setTags}
            suggestions={existingTags}
            disabled={submitting}
          />
        </div>

        <div className="space-y-1">
          <label
            htmlFor="project-current-status"
            className="block text-xs font-medium text-[#33414E]"
          >
            Сейчас
          </label>
          <Textarea
            id="project-current-status"
            value={currentStatus}
            onChange={(e) => setCurrentStatus(e.target.value)}
            placeholder="Что уже работает и какой текущий статус внедрения"
            maxLength={1000}
            className="min-h-[64px]"
          />
        </div>

        <div className="space-y-1">
          <label
            htmlFor="project-next-step"
            className="block text-xs font-medium text-[#33414E]"
          >
            Следующий шаг
          </label>
          <Textarea
            id="project-next-step"
            value={nextStep}
            onChange={(e) => setNextStep(e.target.value)}
            placeholder="Ближайшее действие по запуску или улучшению"
            maxLength={1000}
            className="min-h-[64px]"
          />
        </div>

        <div className="flex items-center justify-end gap-2 border-t border-[#E6EBF0] pt-3">
          <Button type="button" variant="outline" onClick={onClose}>
            Отмена
          </Button>
          <Button type="submit" disabled={submitting}>
            {submitting
              ? isEdit
                ? "Сохраняем..."
                : "Создаём..."
              : isEdit
                ? "Сохранить"
                : "Создать проект"}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
