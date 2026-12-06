import { AlertCircle, Loader2, Lock, Pencil, Plus } from "lucide-react";
import { useCallback, useEffect, useMemo, useState } from "react";
import { Button } from "@/components/ui/button";
import { ApiError, listProjects } from "@/lib/api";
import { displayOrDash } from "@/lib/format";
import {
  PROJECT_STATES,
  type ProjectDTO,
  type ProjectStateId,
  type UserProfile,
} from "@/types/crm";
import { ProjectModal, type OrganizationOption } from "./ProjectModal";

interface ProjectsPageProps {
  user: UserProfile;
  searchQuery?: string;
  realtimeTick?: number;
}

const STATE_RANK: Record<ProjectStateId, number> = {
  prod: 0,
  test: 1,
  pilot: 2,
  dev: 3,
};

function sortProjects(items: ProjectDTO[]): ProjectDTO[] {
  return [...items].sort((a, b) => {
    const diff = (STATE_RANK[a.state] ?? 9) - (STATE_RANK[b.state] ?? 9);
    if (diff !== 0) return diff;
    return a.name.localeCompare(b.name, "ru");
  });
}

export function ProjectsPage({ user, searchQuery = "", realtimeTick = 0 }: ProjectsPageProps) {
  const canAccess = user.role !== "topmd_support";
  const canManage = user.role === "topmd_team";
  const [projects, setProjects] = useState<ProjectDTO[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [modalOpen, setModalOpen] = useState(false);
  const [editingProject, setEditingProject] = useState<ProjectDTO | null>(null);

  const load = useCallback(async () => {
    if (!canAccess) return;
    try {
      setProjects(await listProjects());
      setError(null);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Не удалось загрузить проекты");
    } finally {
      setLoading(false);
    }
  }, [canAccess]);

  useEffect(() => {
    void load();
  }, [load, realtimeTick]);

  const visible = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    if (!q) return projects;
    return projects.filter((p) =>
      `${p.organization_name} ${p.name} ${p.tags.join(" ")}`.toLowerCase().includes(q),
    );
  }, [projects, searchQuery]);

  const existingTags = useMemo(() => {
    const seen = new Set<string>();
    const out: string[] = [];
    for (const p of projects) {
      for (const raw of p.tags) {
        const tag = raw.trim();
        if (!tag) continue;
        const key = tag.toLowerCase();
        if (seen.has(key)) continue;
        seen.add(key);
        out.push(tag);
      }
    }
    return out;
  }, [projects]);

  const organizations = useMemo<OrganizationOption[]>(() => {
    const map = new Map<string, string>();
    for (const p of projects) {
      if (!map.has(p.organization_id)) {
        map.set(p.organization_id, p.organization_name);
      }
    }
    if (!map.has(user.organization_id)) {
      map.set(user.organization_id, user.organization_name);
    }
    return Array.from(map.entries()).map(([id, name]) => ({ id, name }));
  }, [projects, user.organization_id, user.organization_name]);

  const openCreate = () => {
    setEditingProject(null);
    setModalOpen(true);
  };

  const openEdit = (p: ProjectDTO) => {
    setEditingProject(p);
    setModalOpen(true);
  };

  const handleCloseModal = () => {
    setModalOpen(false);
    setEditingProject(null);
  };

  const handleSaved = (saved: ProjectDTO, mode: "create" | "edit") => {
    setProjects((prev) =>
      sortProjects(
        mode === "edit"
          ? prev.map((item) => (item.id === saved.id ? saved : item))
          : [...prev, saved],
      ),
    );
    handleCloseModal();
  };

  if (!canAccess) {
    return (
      <div className="flex flex-1 items-center justify-center p-6">
        <div className="flex max-w-md items-start gap-3 rounded-2xl border border-primary/20 bg-surface p-5 text-sm shadow-sm">
          <Lock className="mt-0.5 h-5 w-5 shrink-0 text-muted" />
          <div>
            <div className="font-semibold text-ink">Раздел недоступен</div>
            <p className="mt-1 text-muted">
              Проекты внедрения не показываются роли «Поддержка TopMD».
            </p>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className="flex-1 overflow-y-auto p-6">
      <div className="mx-auto flex max-w-6xl flex-col gap-4">
        <div className="flex flex-wrap items-center gap-3">
          <div>
            <h1 className="text-lg font-semibold text-ink">Проекты</h1>
            <p className="text-xs text-muted">
              {canManage
                ? "Проекты внедрения по всем клиникам и платформе TopMD"
                : `Проекты внедрения: ${user.organization_name}`}
            </p>
          </div>
          {canManage && (
            <div className="ml-auto">
              <Button size="sm" onClick={openCreate}>
                <Plus className="h-3.5 w-3.5" />
                Проект
              </Button>
            </div>
          )}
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

        {loading ? (
          <div className="flex items-center justify-center gap-2 p-8 text-sm text-muted">
            <Loader2 className="h-4 w-4 animate-spin text-primary" />
            Загружаем проекты...
          </div>
        ) : visible.length === 0 ? (
          <div className="rounded-2xl border border-primary/20 bg-surface p-8 text-center text-sm text-muted shadow-sm">
            Проектов не найдено
          </div>
        ) : (
          <div className="grid gap-4 [grid-template-columns:repeat(auto-fill,minmax(300px,1fr))]">
            {visible.map((p) => {
              const state = PROJECT_STATES[p.state] ?? PROJECT_STATES.dev;
              return (
                <article
                  key={p.id}
                  data-testid="project-card"
                  aria-label={`${p.organization_name}: ${p.name}`}
                  className="flex flex-col gap-2.5 rounded-2xl border border-primary/20 bg-surface p-5 shadow-sm transition-shadow hover:shadow-md"
                >
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0">
                      <div className="text-[11px] font-semibold tracking-wider text-muted uppercase">
                        {p.organization_name}
                      </div>
                      <h2 className="mt-0.5 text-[15px] font-semibold leading-snug text-ink">
                        {p.name}
                      </h2>
                    </div>
                    <div className="flex shrink-0 items-center gap-1.5">
                      <span
                        className="whitespace-nowrap rounded-full px-2.5 py-0.5 text-xs font-semibold"
                        style={{ backgroundColor: state.bg, color: state.fg }}
                      >
                        {state.label}
                      </span>
                      {canManage && (
                        <button
                          type="button"
                          onClick={() => openEdit(p)}
                          aria-label={`Редактировать проект «${p.name}»`}
                          title="Редактировать проект"
                          className="rounded-full p-1.5 text-muted transition-colors hover:bg-surface-subtle hover:text-ink cursor-pointer"
                        >
                          <Pencil className="h-3.5 w-3.5" />
                        </button>
                      )}
                    </div>
                  </div>

                  {p.tags.length > 0 && (
                    <div className="flex flex-wrap gap-1.5">
                      {p.tags.map((tag) => (
                        <span
                          key={tag}
                          className="rounded-full bg-surface-muted px-2.5 py-0.5 text-xs text-body"
                        >
                          {tag}
                        </span>
                      ))}
                    </div>
                  )}

                  <div className="text-[13px] text-body">
                    <span className="text-muted">Сейчас: </span>
                    {displayOrDash(p.current_status)}
                  </div>
                  <div className="text-[13px] text-body">
                    <span className="text-muted">Следующий шаг: </span>
                    {displayOrDash(p.next_step)}
                  </div>

                  <div className="mt-auto flex justify-between border-t border-divider pt-2.5 text-xs text-muted">
                    <span>
                      Заявок:{" "}
                      <b className="font-mono text-ink tabular-nums">
                        {p.leads_count}
                      </b>
                      {p.active_leads_count > 0 &&
                        ` (в работе ${p.active_leads_count})`}
                    </span>
                    <span>
                      Задач открыто:{" "}
                      <b className="font-mono text-ink tabular-nums">
                        {p.open_tasks_count}
                      </b>
                    </span>
                  </div>
                </article>
              );
            })}
          </div>
        )}
      </div>

      {canManage && (
        <ProjectModal
          open={modalOpen}
          project={editingProject}
          organizations={organizations}
          defaultOrganizationId={user.organization_id}
          existingTags={existingTags}
          onClose={handleCloseModal}
          onSaved={handleSaved}
        />
      )}
    </div>
  );
}
