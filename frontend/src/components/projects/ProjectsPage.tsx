import { AlertCircle, Loader2, Lock } from "lucide-react";
import { useCallback, useEffect, useMemo, useState } from "react";
import { ApiError, listProjects } from "@/lib/api";
import { displayOrDash } from "@/lib/format";
import { PROJECT_STATES, type ProjectDTO, type UserProfile } from "@/types/crm";

interface ProjectsPageProps {
  user: UserProfile;
  searchQuery?: string;
  realtimeTick?: number;
}

export function ProjectsPage({ user, searchQuery = "", realtimeTick = 0 }: ProjectsPageProps) {
  const canAccess = user.role !== "topmd_support";
  const [projects, setProjects] = useState<ProjectDTO[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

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

  if (!canAccess) {
    return (
      <div className="flex flex-1 items-center justify-center p-6">
        <div className="flex max-w-md items-start gap-3 rounded-lg border border-[#DCE3EA] bg-white p-5 text-sm">
          <Lock className="mt-0.5 h-5 w-5 shrink-0 text-[#5A6876]" />
          <div>
            <div className="font-semibold text-[#1B2733]">Раздел недоступен</div>
            <p className="mt-1 text-[#5A6876]">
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
        <div>
          <h1 className="text-lg font-semibold text-[#1B2733]">Проекты</h1>
          <p className="text-xs text-[#5A6876]">
            {user.role === "topmd_team"
              ? "Проекты внедрения по всем клиникам и платформе TopMD"
              : `Проекты внедрения: ${user.organization_name}`}
          </p>
        </div>

        {error && (
          <div
            role="alert"
            className="flex items-start gap-2 rounded-md border border-[#F8C6C6] bg-[#FDE8E8] px-3 py-2 text-xs text-[#B42323]"
          >
            <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
            <span>{error}</span>
          </div>
        )}

        {loading ? (
          <div className="flex items-center justify-center gap-2 p-8 text-sm text-[#5A6876]">
            <Loader2 className="h-4 w-4 animate-spin text-[#1769C2]" />
            Загружаем проекты...
          </div>
        ) : visible.length === 0 ? (
          <div className="rounded-[10px] border border-[#DCE3EA] bg-white p-8 text-center text-sm text-[#5A6876]">
            Проектов не найдено
          </div>
        ) : (
          <div className="grid gap-3 [grid-template-columns:repeat(auto-fill,minmax(300px,1fr))]">
            {visible.map((p) => {
              const state = PROJECT_STATES[p.state] ?? PROJECT_STATES.dev;
              return (
                <article
                  key={p.id}
                  data-testid="project-card"
                  aria-label={`${p.organization_name}: ${p.name}`}
                  className="flex flex-col gap-2.5 rounded-[10px] border border-[#DCE3EA] bg-white p-4"
                >
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0">
                      <div className="text-xs text-[#5A6876]">{p.organization_name}</div>
                      <h2 className="text-[15px] font-semibold leading-snug text-[#1B2733]">
                        {p.name}
                      </h2>
                    </div>
                    <span
                      className="shrink-0 whitespace-nowrap rounded-full px-2 py-0.5 text-xs font-semibold"
                      style={{ backgroundColor: state.bg, color: state.fg }}
                    >
                      {state.label}
                    </span>
                  </div>

                  {p.tags.length > 0 && (
                    <div className="flex flex-wrap gap-1.5">
                      {p.tags.map((tag) => (
                        <span
                          key={tag}
                          className="rounded-md bg-[#F0F3F7] px-2 py-0.5 text-xs text-[#33414E]"
                        >
                          {tag}
                        </span>
                      ))}
                    </div>
                  )}

                  <div className="text-[13px] text-[#33414E]">
                    <span className="text-[#5A6876]">Сейчас: </span>
                    {displayOrDash(p.current_status)}
                  </div>
                  <div className="text-[13px] text-[#33414E]">
                    <span className="text-[#5A6876]">Следующий шаг: </span>
                    {displayOrDash(p.next_step)}
                  </div>

                  <div className="mt-auto flex justify-between border-t border-[#E6EBF0] pt-2.5 text-xs text-[#5A6876]">
                    <span>
                      Заявок: <b className="text-[#1B2733]">{p.leads_count}</b>
                      {p.active_leads_count > 0 && ` (в работе ${p.active_leads_count})`}
                    </span>
                    <span>
                      Задач открыто: <b className="text-[#1B2733]">{p.open_tasks_count}</b>
                    </span>
                  </div>
                </article>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}
