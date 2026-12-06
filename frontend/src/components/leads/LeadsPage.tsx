import {
  AlertCircle,
  Columns3,
  List,
  Loader2,
  Plus,
  RefreshCw,
  Shield,
} from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ConfirmLeaveDoneDialog } from "@/components/leads/ConfirmLeaveDoneDialog";
import { CreateLeadModal } from "@/components/leads/CreateLeadModal";
import { LeadDrawer } from "@/components/leads/LeadDrawer";
import {
  LeadFiltersBar,
  parseLeadSort,
  parseLeadStage,
  sortLeads,
  type LeadSort,
} from "@/components/leads/LeadFiltersBar";
import { useStaffOptions } from "@/components/leads/useStaffOptions";
import { LeadsKanban } from "@/components/leads/LeadsKanban";
import { LeadsTable } from "@/components/leads/LeadsTable";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { ApiError, cancelLeadBooking, listLeads, updateLead } from "@/lib/api";
import { formatKZT } from "@/lib/format";
import { getSupportOrganizations } from "@/lib/piiRevealCache";
import { buildPath, useAppRouter } from "@/lib/router";
import { cn } from "@/lib/utils";
import {
  CHANNEL_FILTERS,
  CHANNELS,
  type ChannelFilter,
  type CreateLeadResult,
  type LeadAggregates,
  type LeadDTO,
  type LeadDetailDTO,
  type LeadStageId,
  type PageMeta,
  type UserProfile,
} from "@/types/crm";

type ViewMode = "kanban" | "list";

interface LeadsPageProps {
  user: UserProfile;
  searchQuery: string;
  onBadgesSync: (newLeadsCount: number) => void;
  onInteract?: () => void;
  realtimeTick?: number;
  lastUpdatedLeadId?: string | null;
}

export function LeadsPage({
  user,
  searchQuery,
  onBadgesSync,
  onInteract,
  realtimeTick = 0,
  lastUpdatedLeadId = null,
}: LeadsPageProps) {
  const [leads, setLeads] = useState<LeadDTO[]>([]);
  const [aggregates, setAggregates] = useState<LeadAggregates | null>(null);
  const [page, setPage] = useState<PageMeta | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [banner, setBanner] = useState<string | null>(null);
  const [createModalOpen, setCreateModalOpen] = useState(false);
  const [movingLeadId, setMovingLeadId] = useState<string | null>(null);
  const [pendingLeaveDone, setPendingLeaveDone] = useState<{
    lead: LeadDTO;
    targetStage: Exclude<LeadStageId, "done">;
  } | null>(null);
  const [leaveDoneBusy, setLeaveDoneBusy] = useState(false);
  const [leaveDoneError, setLeaveDoneError] = useState<string | null>(null);

  const canViewLeads = user.role !== "topmd_team";
  const canEdit =
    user.role === "clinic_operator" || user.role === "clinic_admin";
  const isSupport = user.role === "topmd_support";

  // Screen state lives in the URL (/leads/L-1041?view=list&channel=wa&org=rakhat)
  // so that it survives reloads, can be shared as a link and follows back/forward.
  const { params, query, navigate } = useAppRouter();
  const selectedLeadCode = params[0] ?? null;
  const viewMode: ViewMode = query.get("view") === "list" ? "list" : "kanban";
  const channelParam = query.get("channel");
  const channelFilter: ChannelFilter =
    CHANNEL_FILTERS.find((item) => item.id === channelParam)?.id ?? "all";
  const supportOrgFilter = isSupport ? (query.get("org") ?? "") : "";
  // CRM-19: stage / responsible / sort filters, also kept in the URL.
  const stageFilter = parseLeadStage(query.get("stage"));
  const assigneeFilter = canEdit ? (query.get("assignee") ?? "") : "";
  const sortOrder: LeadSort = parseLeadSort(query.get("sort"));
  const staffOptions = useStaffOptions(user);

  const listQuery = useMemo(
    () => ({
      view: viewMode === "list" ? "list" : null,
      channel: channelFilter !== "all" ? channelFilter : null,
      org: supportOrgFilter || null,
      stage: stageFilter || null,
      assignee: assigneeFilter || null,
      sort: sortOrder !== "new" ? sortOrder : null,
    }),
    [viewMode, channelFilter, supportOrgFilter, stageFilter, assigneeFilter, sortOrder],
  );
  const hasActiveFilters =
    channelFilter !== "all" ||
    stageFilter !== "" ||
    assigneeFilter !== "" ||
    sortOrder !== "new";

  const goToLeads = useCallback(
    (
      leadCode: string | null,
      patch: Partial<Record<keyof typeof listQuery, string | null>> = {},
      options?: { replace?: boolean },
    ) => {
      navigate(
        buildPath(leadCode ? ["leads", leadCode] : ["leads"], {
          ...listQuery,
          ...patch,
        }),
        options,
      );
    },
    [navigate, listQuery],
  );

  const setViewMode = (mode: ViewMode) =>
    goToLeads(selectedLeadCode, { view: mode === "list" ? "list" : null }, { replace: true });
  const setChannelFilter = (channel: ChannelFilter) =>
    goToLeads(selectedLeadCode, { channel: channel !== "all" ? channel : null }, { replace: true });
  const setSupportOrgFilter = (org: string) =>
    goToLeads(selectedLeadCode, { org: org || null }, { replace: true });
  const setStageFilter = (stage: LeadStageId | "") =>
    goToLeads(selectedLeadCode, { stage: stage || null }, { replace: true });
  const setAssigneeFilter = (assignee: string) =>
    goToLeads(selectedLeadCode, { assignee: assignee || null }, { replace: true });
  const setSortOrder = (sort: LeadSort) =>
    goToLeads(selectedLeadCode, { sort: sort !== "new" ? sort : null }, { replace: true });
  const resetFilters = () =>
    goToLeads(
      selectedLeadCode,
      { channel: null, stage: null, assignee: null, sort: null },
      { replace: true },
    );

  const openLead = (leadId: string) => {
    const lead = leads.find((item) => item.id === leadId);
    if (lead) goToLeads(lead.code);
  };
  const closeLead = useCallback(() => goToLeads(null), [goToLeads]);

  const [debouncedQuery, setDebouncedQuery] = useState(searchQuery);
  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedQuery(searchQuery), 180);
    return () => window.clearTimeout(timer);
  }, [searchQuery]);

  const requestSeq = useRef(0);
  const loadedCountRef = useRef(0);
  loadedCountRef.current = leads.length;

  const fetchLeadsList = useCallback(
    async (options?: { preserveLoadedCount?: boolean }) => {
      if (!canViewLeads) {
        setLoading(false);
        return;
      }

      const seq = ++requestSeq.current;
      setLoading(true);
      setError(null);

      const refreshLimit =
        options?.preserveLoadedCount && loadedCountRef.current > 50
          ? Math.min(loadedCountRef.current, 200)
          : undefined;

      try {
        const data = await listLeads({
          channel: channelFilter,
          status: stageFilter,
          assignee: assigneeFilter,
          sort: sortOrder,
          q: debouncedQuery,
          organizationId: isSupport ? supportOrgFilter : undefined,
          limit: refreshLimit,
        });
        if (seq !== requestSeq.current) return;
        setLeads(data.items ?? []);
        setAggregates(data.aggregates);
        setPage(data.page ?? null);

        // Update global sidebar badge for new leads when unfiltered
        if (
          channelFilter === "all" &&
          !stageFilter &&
          !assigneeFilter &&
          !debouncedQuery.trim() &&
          (!isSupport || !supportOrgFilter)
        ) {
          onBadgesSync(data.aggregates?.by_status?.new?.count ?? 0);
        }
      } catch (err) {
        if (seq !== requestSeq.current) return;
        setError(
          err instanceof ApiError
            ? err.message
            : "Не удалось загрузить список заявок",
        );
      } finally {
        if (seq === requestSeq.current) {
          setLoading(false);
        }
      }
    },
    [
      canViewLeads,
      channelFilter,
      stageFilter,
      assigneeFilter,
      sortOrder,
      debouncedQuery,
      isSupport,
      supportOrgFilter,
      onBadgesSync,
    ],
  );

  const handleLoadMore = async () => {
    if (!canViewLeads || loading || loadingMore || !page?.has_more) return;
    const seq = requestSeq.current;
    setLoadingMore(true);
    setError(null);
    try {
      const data = await listLeads({
        channel: channelFilter,
        status: stageFilter,
        assignee: assigneeFilter,
        sort: sortOrder,
        q: debouncedQuery,
        organizationId: isSupport ? supportOrgFilter : undefined,
        limit: page.limit || 50,
        offset: leads.length,
      });
      if (seq !== requestSeq.current) return;
      const incoming = data.items ?? [];
      setLeads((prev) => {
        const seen = new Set(prev.map((item) => item.id));
        const next = [...prev];
        for (const item of incoming) {
          if (!seen.has(item.id)) {
            seen.add(item.id);
            next.push(item);
          }
        }
        return next;
      });
      setAggregates(data.aggregates);
      setPage(data.page ?? null);
    } catch (err) {
      if (seq !== requestSeq.current) return;
      setError(
        err instanceof ApiError
          ? err.message
          : "Не удалось загрузить следующие заявки",
      );
    } finally {
      if (seq === requestSeq.current) {
        setLoadingMore(false);
      }
    }
  };

  useEffect(() => {
    void fetchLeadsList();
  }, [fetchLeadsList]);

  useEffect(() => {
    if (realtimeTick > 0) {
      void fetchLeadsList({ preserveLoadedCount: true });
    }
  }, [realtimeTick, fetchLeadsList]);

  const executeMoveLead = async (leadId: string, targetStage: LeadStageId) => {
    setMovingLeadId(leadId);
    setError(null);
    setBanner(null);

    try {
      await updateLead(leadId, { status: targetStage });
      await fetchLeadsList();
    } catch (err) {
      setError(
        err instanceof ApiError
          ? err.message
          : "Не удалось переместить заявку на другой этап",
      );
    } finally {
      setMovingLeadId(null);
    }
  };

  const handleMoveLead = async (leadId: string, targetStage: LeadStageId) => {
    if (!canEdit) return;
    const existing = leads.find((item) => item.id === leadId);
    if (existing && existing.status === "done" && targetStage !== "done") {
      setLeaveDoneError(null);
      setPendingLeaveDone({ lead: existing, targetStage });
      return;
    }
    await executeMoveLead(leadId, targetStage);
  };

  const handleKanbanLeaveDoneStageOnly = async () => {
    if (!pendingLeaveDone) return;
    setLeaveDoneBusy(true);
    setLeaveDoneError(null);
    try {
      await updateLead(pendingLeaveDone.lead.id, {
        status: pendingLeaveDone.targetStage,
      });
      setPendingLeaveDone(null);
      await fetchLeadsList();
    } catch (err) {
      setLeaveDoneError(
        err instanceof ApiError
          ? err.message
          : "Не удалось переместить заявку на другой этап",
      );
    } finally {
      setLeaveDoneBusy(false);
    }
  };

  const handleKanbanLeaveDoneCancel1C = async (reason: string) => {
    if (!pendingLeaveDone) return;
    setLeaveDoneBusy(true);
    setLeaveDoneError(null);
    try {
      const res = await cancelLeadBooking(pendingLeaveDone.lead.id, {
        reason: reason || undefined,
        target_status: pendingLeaveDone.targetStage,
      });
      setPendingLeaveDone(null);
      setBanner(
        `Запись в 1С (${res.cancelled_external_ref}) отменена, заявка ${res.lead.code} переведена на новый этап`,
      );
      await fetchLeadsList();
    } catch (err) {
      setLeaveDoneError(
        err instanceof ApiError
          ? err.message
          : "Не удалось отменить запись в 1С",
      );
    } finally {
      setLeaveDoneBusy(false);
    }
  };

  const handleLeadUpdated = (_updated: LeadDetailDTO) => {
    void fetchLeadsList();
  };

  const handleLeadCreated = (result: CreateLeadResult) => {
    setCreateModalOpen(false);
    setBanner(
      result.deduplicated
        ? `Повторное обращение за 1 час склеено с активной заявкой ${result.code}`
        : `Создана заявка ${result.code}`,
    );
    goToLeads(result.code);
    void fetchLeadsList();
  };

  if (!canViewLeads) {
    return (
      <div className="flex-1 overflow-y-auto p-6">
        <Card className="mx-auto max-w-2xl">
          <CardHeader>
            <CardTitle>Раздел «Заявки» недоступен для роли Команда TopMD</CardTitle>
          </CardHeader>
          <CardContent className="text-sm text-body">
            По требованиям безопасности и защиты персональных данных пациентов
            команда внедрения TopMD работает с проектами клиник, внутренними
            задачами и сводной аналитикой.
          </CardContent>
        </Card>
      </div>
    );
  }

  const selectedLeadId = selectedLeadCode
    ? (leads.find(
        (item) => item.code.toUpperCase() === selectedLeadCode.toUpperCase(),
      )?.id ?? null)
    : null;

  const sortedLeads = sortLeads(leads, sortOrder);
  const totalCount = aggregates?.total_count ?? leads.length;
  const inWorkCount = aggregates?.in_work_count ?? 0;
  const inWorkAmount = aggregates?.in_work_amount_kzt ?? 0;

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
      {/* Page Toolbar */}
      <div className="shrink-0 space-y-3 px-5 pt-4 pb-3">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-3">
            <h1 className="text-lg font-semibold text-ink">Заявки</h1>

            {/* View Switcher */}
            <div
              role="group"
              aria-label="Переключатель вида заявок"
              className="inline-flex rounded-full border border-primary/20 bg-surface p-0.5 shadow-2xs"
            >
              <button
                type="button"
                onClick={() => setViewMode("kanban")}
                aria-pressed={viewMode === "kanban"}
                className={cn(
                  "inline-flex items-center gap-1.5 rounded-full px-3 py-1 text-xs font-medium transition-colors cursor-pointer",
                  viewMode === "kanban"
                    ? "bg-primary text-white"
                    : "text-muted hover:text-ink",
                )}
              >
                <Columns3 className="h-3.5 w-3.5" />
                Канбан
              </button>
              <button
                type="button"
                onClick={() => setViewMode("list")}
                aria-pressed={viewMode === "list"}
                className={cn(
                  "inline-flex items-center gap-1.5 rounded-full px-3 py-1 text-xs font-medium transition-colors cursor-pointer",
                  viewMode === "list"
                    ? "bg-primary text-white"
                    : "text-muted hover:text-ink",
                )}
              >
                <List className="h-3.5 w-3.5" />
                Список
              </button>
            </div>
          </div>

          <div className="flex items-center gap-2">
            {isSupport && (
              <select
                aria-label="Клиника для просмотра"
                value={supportOrgFilter}
                onChange={(e) => setSupportOrgFilter(e.target.value)}
                className="h-8 rounded-full border border-primary/20 bg-surface px-3 text-xs text-ink focus:border-primary focus:outline-none"
              >
                <option value="">Все доступные клиники</option>
                {getSupportOrganizations(user).map((org) => (
                  <option key={org.id} value={org.id}>
                    {org.name}
                  </option>
                ))}
              </select>
            )}

            <Button
              variant="outline"
              size="sm"
              onClick={() => void fetchLeadsList()}
              disabled={loading}
              aria-label="Обновить заявки"
            >
              <RefreshCw
                className={cn("h-3.5 w-3.5", loading && "animate-spin")}
              />
              Обновить
            </Button>

            {canEdit && (
              <Button size="sm" onClick={() => setCreateModalOpen(true)}>
                <Plus className="h-3.5 w-3.5" />
                Заявка
              </Button>
            )}
          </div>
        </div>

        {/* Filter Chips & Aggregates Row */}
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div
            role="group"
            aria-label="Фильтр по каналам"
            className="flex flex-wrap items-center gap-1.5"
          >
            {CHANNEL_FILTERS.map((item) => {
              const active = channelFilter === item.id;
              const ch = item.id !== "all" ? CHANNELS[item.id] : null;

              return (
                <button
                  key={item.id}
                  type="button"
                  aria-pressed={active}
                  onClick={() => setChannelFilter(item.id)}
                  style={
                    active && ch
                      ? {
                          backgroundColor: ch.bg,
                          color: ch.fg,
                          borderColor: ch.fg,
                        }
                      : undefined
                  }
                  className={cn(
                    "rounded-full border px-3 py-1 text-xs font-medium transition-colors cursor-pointer",
                    active && !ch
                      ? "border-primary bg-primary text-white"
                      : !active
                        ? "border-default bg-surface text-body hover:bg-surface-subtle"
                        : "",
                  )}
                >
                  {item.label}
                </button>
              );
            })}
          </div>

          <div
            data-testid="leads-summary"
            className="flex flex-wrap items-center gap-3 text-xs text-muted"
          >
            <span>
              Заявок:{" "}
              <strong className="font-mono font-semibold text-ink tabular-nums">
                {totalCount}
              </strong>
            </span>
            <span className="text-default">|</span>
            <span>
              В работе (<span className="font-mono tabular-nums">{inWorkCount}</span>):{" "}
              <strong
                data-testid="leads-in-work-amount"
                className="font-mono font-semibold text-ink tabular-nums"
              >
                {formatKZT(inWorkAmount)}
              </strong>
            </span>
          </div>
        </div>

        <LeadFiltersBar
          stage={stageFilter}
          assignee={assigneeFilter}
          sort={sortOrder}
          showAssignee={canEdit}
          staff={staffOptions}
          hasActiveFilters={hasActiveFilters}
          onStageChange={setStageFilter}
          onAssigneeChange={setAssigneeFilter}
          onSortChange={setSortOrder}
          onReset={resetFilters}
        />

        {!loading && leads.length === 0 && hasActiveFilters && (
          <div className="rounded-xl border border-dashed border-default px-3.5 py-3 text-center text-xs text-muted">
            По выбранным фильтрам заявок нет.{" "}
            <button
              type="button"
              onClick={resetFilters}
              className="font-medium text-primary hover:underline cursor-pointer"
            >
              Сбросить фильтры
            </button>
          </div>
        )}

        {isSupport && (
          <div className="flex items-center gap-2 rounded-xl border border-primary/20 bg-surface px-3.5 py-2 text-xs text-body shadow-2xs">
            <Shield className="h-3.5 w-3.5 text-primary" />
            <span>
              Режим поддержки TopMD: только чтение, персональные данные
              маскируются. Раскрытие номера доступно внутри карточки с указанием
              причины.
            </span>
          </div>
        )}

        {banner && (
          <div className="flex items-center justify-between rounded-xl border border-success-border bg-success-bg px-3.5 py-2 text-xs font-medium text-success-strong">
            <span>{banner}</span>
            <button
              type="button"
              onClick={() => setBanner(null)}
              className="ml-3 text-success-strong/80 hover:text-success-strong cursor-pointer"
            >
              Скрыть
            </button>
          </div>
        )}

        {error && (
          <div
            role="alert"
            className="flex items-center gap-2 rounded-xl border border-danger-border bg-danger-bg px-3.5 py-2 text-xs text-danger-strong"
          >
            <AlertCircle className="h-4 w-4 shrink-0" />
            <span>{error}</span>
          </div>
        )}
      </div>

      {/* Main Content */}
      {loading && leads.length === 0 ? (
        <div className="flex flex-1 items-center justify-center text-sm text-muted">
          Загружаем заявки...
        </div>
      ) : viewMode === "kanban" ? (
        <LeadsKanban
          leads={sortedLeads}
          aggregates={aggregates}
          selectedLeadId={selectedLeadId}
          canEdit={canEdit}
          movingLeadId={movingLeadId}
          onSelectLead={(leadId) => {
            onInteract?.();
            openLead(leadId);
          }}
          onMoveLead={(leadId, stage) => {
            onInteract?.();
            void handleMoveLead(leadId, stage);
          }}
          onScrollBoard={onInteract}
        />
      ) : (
        <LeadsTable
          leads={sortedLeads}
          selectedLeadId={selectedLeadId}
          onSelectLead={(leadId) => {
            onInteract?.();
            openLead(leadId);
          }}
          onScrollTable={onInteract}
        />
      )}

      {page?.has_more && (
        <div className="flex shrink-0 items-center justify-between gap-3 border-t border-divider bg-surface px-5 py-2.5 text-xs text-muted">
          <span>
            Показано{" "}
            <strong className="font-mono font-semibold text-ink tabular-nums">
              {leads.length}
            </strong>{" "}
            из{" "}
            <strong className="font-mono font-semibold text-ink tabular-nums">
              {totalCount}
            </strong>
          </span>
          <Button
            type="button"
            variant="outline"
            size="sm"
            data-testid="leads-load-more"
            onClick={() => void handleLoadMore()}
            disabled={loadingMore}
          >
            {loadingMore && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
            Показать ещё
          </Button>
        </div>
      )}

      {/* Create Lead Modal */}
      <CreateLeadModal
        open={createModalOpen}
        onClose={() => setCreateModalOpen(false)}
        onCreated={handleLeadCreated}
      />

      {/* Right Lead Drawer (600px), opened by /leads/:code */}
      <LeadDrawer
        leadId={selectedLeadCode}
        organizationId={isSupport ? supportOrgFilter || undefined : undefined}
        user={user}
        refreshTick={
          selectedLeadId && lastUpdatedLeadId === selectedLeadId
            ? realtimeTick
            : 0
        }
        onClose={closeLead}
        onLeadUpdated={handleLeadUpdated}
      />

      {/* Confirmation when dragging a "done" lead to another Kanban column */}
      <ConfirmLeaveDoneDialog
        open={pendingLeaveDone !== null}
        leadCode={pendingLeaveDone?.lead.code ?? ""}
        externalRef={pendingLeaveDone?.lead.external_ref}
        targetStage={pendingLeaveDone?.targetStage ?? null}
        busy={leaveDoneBusy}
        error={leaveDoneError}
        onClose={() => {
          setPendingLeaveDone(null);
          setLeaveDoneError(null);
        }}
        onChangeStageOnly={() => void handleKanbanLeaveDoneStageOnly()}
        onCancel1CAndChangeStage={(reason) =>
          void handleKanbanLeaveDoneCancel1C(reason)
        }
      />
    </div>
  );
}
