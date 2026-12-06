import {
  AlertCircle,
  Bot,
  CheckCircle2,
  ExternalLink,
  Hand,
  Loader2,
  MessageSquare,
  Plus,
  RefreshCw,
  RotateCcw,
  Send,
  Shield,
  User,
  XCircle,
} from "lucide-react";
import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type FormEvent,
  type KeyboardEvent,
} from "react";
import { LeadDrawer } from "@/components/leads/LeadDrawer";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Textarea } from "@/components/ui/input";
import {
  ApiError,
  createLeadFromDialog,
  getDialogMessages,
  listDialogs,
  releaseDialog,
  sendDialogMessage,
  takeoverDialog,
} from "@/lib/api";
import { displayOrDash, formatDateTime, formatShortTime } from "@/lib/format";
import { getSupportOrganizations } from "@/lib/piiRevealCache";
import { cn } from "@/lib/utils";
import {
  CHANNEL_FILTERS,
  CHANNELS,
  DIALOG_STATE_BY_ID,
  STAGE_BY_ID,
  type ChannelFilter,
  type DialogCounts,
  type DialogDTO,
  type DialogMessageDTO,
  type DialogStateFilter,
  type LeadStageId,
  type PageMeta,
  type UserProfile,
} from "@/types/crm";

interface DialogsPageProps {
  user: UserProfile;
  searchQuery: string;
  onBadgesSync: (needOperatorCount: number) => void;
  onInteract?: () => void;
  realtimeTick?: number;
  lastUpdatedDialogId?: string | null;
}

const STATE_FILTERS: readonly { id: DialogStateFilter; label: string }[] = [
  { id: "all", label: "Все" },
  { id: "need_operator", label: "Нужен оператор" },
  { id: "night_callback", label: "Ночной перезвон" },
  { id: "bot", label: "Бот" },
  { id: "closed_by_bot", label: "Закрыт ботом" },
  { id: "closed", label: "Закрытые" },
] as const;

const QUICK_REPLY_TEMPLATES: readonly { id: string; label: string; text: string }[] = [
  {
    id: "hello",
    label: "Приветствие",
    text: "Здравствуйте! Чем можем вам помочь?",
  },
  {
    id: "slot",
    label: "Время записи",
    text: "Уточните, пожалуйста, удобную дату и время для записи к врачу.",
  },
  {
    id: "branch",
    label: "Уточнить филиал",
    text: "Подскажите, пожалуйста, в какой филиал клиники вам удобнее подойти?",
  },
  {
    id: "confirm",
    label: "Ждём на приём",
    text: "Спасибо за обращение! Ждём вас в клинике.",
  },
] as const;

export function DialogsPage({
  user,
  searchQuery,
  onBadgesSync,
  onInteract,
  realtimeTick = 0,
  lastUpdatedDialogId = null,
}: DialogsPageProps) {
  const [channelFilter, setChannelFilter] = useState<ChannelFilter>("all");
  const [stateFilter, setStateFilter] = useState<DialogStateFilter>("all");
  const [supportOrgFilter, setSupportOrgFilter] = useState("");
  const [dialogs, setDialogs] = useState<DialogDTO[]>([]);
  const [counts, setCounts] = useState<DialogCounts | null>(null);
  const [page, setPage] = useState<PageMeta | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const [selectedDialogId, setSelectedDialogId] = useState<string | null>(null);
  const [activeDialog, setActiveDialog] = useState<DialogDTO | null>(null);
  const [messages, setMessages] = useState<DialogMessageDTO[]>([]);
  const [messagesLoading, setMessagesLoading] = useState(false);
  const [messagesError, setMessagesError] = useState<string | null>(null);

  const [draft, setDraft] = useState("");
  const [actionBusy, setActionBusy] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [drawerLeadId, setDrawerLeadId] = useState<string | null>(null);

  const canViewDialogs = user.role !== "topmd_team";
  const canMutate =
    user.role === "clinic_operator" || user.role === "clinic_admin";
  const isSupport = user.role === "topmd_support";

  const [debouncedQuery, setDebouncedQuery] = useState(searchQuery);
  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedQuery(searchQuery), 180);
    return () => window.clearTimeout(timer);
  }, [searchQuery]);

  const listReqSeq = useRef(0);
  const msgReqSeq = useRef(0);
  const messagesEndRef = useRef<HTMLDivElement>(null);
  const composerInputRef = useRef<HTMLTextAreaElement>(null);
  const loadedCountRef = useRef(0);
  loadedCountRef.current = dialogs.length;

  const fetchDialogsList = useCallback(
    async (options?: { preserveLoadedCount?: boolean }) => {
      if (!canViewDialogs) {
        setLoading(false);
        return;
      }

      const seq = ++listReqSeq.current;
      setLoading(true);
      setError(null);

      const refreshLimit =
        options?.preserveLoadedCount && loadedCountRef.current > 50
          ? Math.min(loadedCountRef.current, 200)
          : undefined;

      try {
        const data = await listDialogs({
          channel: channelFilter,
          status: stateFilter,
          q: debouncedQuery,
          organizationId: isSupport ? supportOrgFilter || undefined : undefined,
          limit: refreshLimit,
        });
        if (seq !== listReqSeq.current) return;

        const items = data.items ?? [];
        setDialogs(items);
        setCounts(data.counts);
        setPage(data.page ?? null);

        if (
          channelFilter === "all" &&
          stateFilter === "all" &&
          !debouncedQuery.trim() &&
          (!isSupport || !supportOrgFilter)
        ) {
          onBadgesSync(data.need_operator_count ?? data.counts?.need_operator ?? 0);
        }

        setSelectedDialogId((prev) => {
          if (prev && items.some((d) => d.id === prev)) {
            return prev;
          }
          return items[0]?.id ?? null;
        });
      } catch (err) {
        if (seq !== listReqSeq.current) return;
        setError(
          err instanceof ApiError
            ? err.message
            : "Не удалось загрузить список диалогов",
        );
      } finally {
        if (seq === listReqSeq.current) {
          setLoading(false);
        }
      }
    },
    [
      canViewDialogs,
      channelFilter,
      stateFilter,
      debouncedQuery,
      isSupport,
      supportOrgFilter,
      onBadgesSync,
    ],
  );

  const handleLoadMore = async () => {
    if (!canViewDialogs || loading || loadingMore || !page?.has_more) return;
    const seq = listReqSeq.current;
    setLoadingMore(true);
    setError(null);
    try {
      const data = await listDialogs({
        channel: channelFilter,
        status: stateFilter,
        q: debouncedQuery,
        organizationId: isSupport ? supportOrgFilter || undefined : undefined,
        limit: page.limit || 50,
        offset: dialogs.length,
      });
      if (seq !== listReqSeq.current) return;
      const incoming = data.items ?? [];
      setDialogs((prev) => {
        const seen = new Set(prev.map((d) => d.id));
        const next = [...prev];
        for (const d of incoming) {
          if (!seen.has(d.id)) {
            seen.add(d.id);
            next.push(d);
          }
        }
        return next;
      });
      setCounts(data.counts);
      setPage(data.page ?? null);
    } catch (err) {
      if (seq !== listReqSeq.current) return;
      setError(
        err instanceof ApiError
          ? err.message
          : "Не удалось загрузить следующие диалоги",
      );
    } finally {
      if (seq === listReqSeq.current) {
        setLoadingMore(false);
      }
    }
  };

  const fetchMessages = useCallback(
    async (dialogId: string) => {
      const seq = ++msgReqSeq.current;
      setMessagesLoading(true);
      setMessagesError(null);

      try {
        const res = await getDialogMessages(
          dialogId,
          isSupport ? supportOrgFilter || undefined : undefined,
        );
        if (seq !== msgReqSeq.current) return;
        setActiveDialog(res.dialog);
        setMessages(res.messages ?? []);
      } catch (err) {
        if (seq !== msgReqSeq.current) return;
        setMessagesError(
          err instanceof ApiError
            ? err.message
            : "Не удалось загрузить историю сообщений",
        );
      } finally {
        if (seq === msgReqSeq.current) {
          setMessagesLoading(false);
        }
      }
    },
    [isSupport, supportOrgFilter],
  );

  useEffect(() => {
    void fetchDialogsList();
  }, [fetchDialogsList]);

  useEffect(() => {
    if (!selectedDialogId) {
      setActiveDialog(null);
      setMessages([]);
      return;
    }
    setNotice(null);
    void fetchMessages(selectedDialogId);
  }, [selectedDialogId, fetchMessages]);

  // Refresh list & open thread on incoming SSE dialog events.
  useEffect(() => {
    if (realtimeTick <= 0) return;
    void fetchDialogsList({ preserveLoadedCount: true });
    if (
      selectedDialogId &&
      (!lastUpdatedDialogId || lastUpdatedDialogId === selectedDialogId)
    ) {
      void fetchMessages(selectedDialogId);
    }
  }, [
    realtimeTick,
    lastUpdatedDialogId,
    selectedDialogId,
    fetchDialogsList,
    fetchMessages,
  ]);

  useEffect(() => {
    messagesEndRef.current?.scrollIntoView?.({ behavior: "smooth" });
  }, [messages.length, selectedDialogId]);

  const syncNeedOperatorBadgeFromServer = useCallback(async () => {
    try {
      const all = await listDialogs();
      onBadgesSync(all.need_operator_count ?? all.counts?.need_operator ?? 0);
    } catch {
      // ignore background badge refresh errors
    }
  }, [onBadgesSync]);

  const handleTakeover = async () => {
    if (!activeDialog || !canMutate) return;
    setActionBusy("takeover");
    setMessagesError(null);
    setNotice(null);

    const wasClosed = activeDialog.state === "closed";
    try {
      const res = await takeoverDialog(
        activeDialog.id,
        wasClosed ? "Оператор открыл закрытый диалог из CRM" : undefined,
      );
      setActiveDialog(res.dialog);
      setDialogs((prev) =>
        prev.map((d) => (d.id === res.dialog.id ? res.dialog : d)),
      );
      setNotice(
        wasClosed
          ? "Диалог снова открыт — можно продолжать переписку с пациентом."
          : "Диалог перехвачен у AI-бота — бот на паузе, можно отвечать пациенту.",
      );
      await Promise.all([
        fetchDialogsList({ preserveLoadedCount: true }),
        syncNeedOperatorBadgeFromServer(),
      ]);
    } catch (err) {
      setMessagesError(
        err instanceof ApiError
          ? err.message
          : wasClosed
            ? "Не удалось открыть диалог снова"
            : "Не удалось перехватить диалог у бота",
      );
    } finally {
      setActionBusy(null);
    }
  };

  // CRM-19: «Создать заявку» for a dialog that has none.
  const handleCreateLead = async () => {
    if (!activeDialog || !canMutate || activeDialog.lead_id) return;
    setActionBusy("create-lead");
    setMessagesError(null);
    setNotice(null);

    try {
      const res = await createLeadFromDialog(activeDialog.id);
      const linked: DialogDTO = {
        ...activeDialog,
        lead_id: res.id,
        lead_code: res.code,
        lead_status: res.status,
        lead_need: res.need,
      };
      setActiveDialog(linked);
      setDialogs((prev) => prev.map((d) => (d.id === linked.id ? linked : d)));
      setNotice(
        res.deduplicated
          ? `Диалог привязан к активной заявке ${res.code} (обращение за последний час)`
          : `Создана заявка ${res.code}`,
      );
      void fetchDialogsList();
    } catch (err) {
      setMessagesError(
        err instanceof ApiError && err.status === 409
          ? "У диалога уже есть заявка — обновите список"
          : err instanceof ApiError
            ? err.message
            : "Не удалось создать заявку из диалога",
      );
    } finally {
      setActionBusy(null);
    }
  };

  const handleRelease = async (action: "bot" | "close") => {
    if (!activeDialog || !canMutate) return;
    setActionBusy(`release-${action}`);
    setMessagesError(null);
    setNotice(null);

    try {
      const res = await releaseDialog(activeDialog.id, action);
      setActiveDialog(res.dialog);
      setDialogs((prev) =>
        prev.map((d) => (d.id === res.dialog.id ? res.dialog : d)),
      );
      setNotice(
        action === "bot"
          ? "Диалог возвращён AI-боту."
          : "Диалог закрыт оператором.",
      );
      await Promise.all([
        fetchDialogsList(),
        syncNeedOperatorBadgeFromServer(),
      ]);
    } catch (err) {
      setMessagesError(
        err instanceof ApiError
          ? err.message
          : "Не удалось обновить статус диалога",
      );
    } finally {
      setActionBusy(null);
    }
  };

  const submitMessage = async () => {
    if (!activeDialog || !canMutate) return;
    const body = draft.trim();
    if (!body) return;

    setActionBusy("send");
    setMessagesError(null);
    setNotice(null);

    try {
      const res = await sendDialogMessage(activeDialog.id, body);
      setDraft("");
      setActiveDialog(res.dialog);
      setMessages((prev) =>
        prev.some((m) => m.id === res.message.id)
          ? prev
          : [...prev, res.message],
      );
      setDialogs((prev) => {
        const updated = prev.map((d) =>
          d.id === res.dialog.id ? res.dialog : d,
        );
        return updated.sort(
          (a, b) =>
            new Date(b.last_message_at).getTime() -
            new Date(a.last_message_at).getTime(),
        );
      });
    } catch (err) {
      setMessagesError(
        err instanceof ApiError ? err.message : "Не удалось отправить сообщение",
      );
    } finally {
      setActionBusy(null);
    }
  };

  const handleSendForm = (e: FormEvent) => {
    e.preventDefault();
    void submitMessage();
  };

  const handleTextareaKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      void submitMessage();
    }
  };

  if (!canViewDialogs) {
    return (
      <div className="flex-1 overflow-y-auto p-6">
        <Card className="mx-auto max-w-xl">
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base">
              <Shield className="h-4 w-4 text-primary" />
              Диалоги пациентов недоступны для роли «Команда TopMD»
            </CardTitle>
          </CardHeader>
          <CardContent className="text-sm text-muted">
            В соответствии с требованиями локальности и защиты персональных
            данных (РК) переписка с пациентами клиник изолирована от
            внутреннего контура TopMD.
          </CardContent>
        </Card>
      </div>
    );
  }

  const activeStateCfg = activeDialog
    ? DIALOG_STATE_BY_ID[activeDialog.state]
    : null;
  const activeChannelCfg = activeDialog
    ? CHANNELS[activeDialog.channel]
    : null;
  const activeLeadStageCfg =
    activeDialog?.lead_status &&
    activeDialog.lead_status in STAGE_BY_ID
      ? STAGE_BY_ID[activeDialog.lead_status as LeadStageId]
      : null;

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
      {/* Top Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-default bg-surface px-5 py-3">
        <div className="flex flex-wrap items-center gap-3">
          <div className="flex items-center gap-2">
            <h1 className="text-[16px] font-semibold text-ink">
              Диалоги — открытые линии
            </h1>
            {counts && (
              <span className="rounded-full bg-surface-subtle px-2.5 py-0.5 font-mono text-xs font-medium text-muted tabular-nums">
                {counts.total}
              </span>
            )}
          </div>

          <div
            role="group"
            aria-label="Фильтр по каналам"
            className="flex items-center gap-1"
          >
            {CHANNEL_FILTERS.map((ch) => {
              const active = channelFilter === ch.id;
              return (
                <button
                  key={ch.id}
                  type="button"
                  onClick={() => setChannelFilter(ch.id)}
                  className={cn(
                    "cursor-pointer rounded-full px-3 py-1 text-xs font-medium transition-colors",
                    active
                      ? "bg-primary text-white"
                      : "bg-surface-subtle text-body hover:bg-primary/15",
                  )}
                >
                  {ch.label}
                </button>
              );
            })}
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
          {counts && counts.need_operator > 0 && (
            <span
              data-testid="dialogs-urgent-counter"
              className="inline-flex items-center gap-1.5 rounded-full border border-danger-border-strong bg-danger-subtle px-2.5 py-1 text-xs font-semibold text-danger-strong"
            >
              <span className="h-1.5 w-1.5 rounded-full bg-danger" />
              Нужен оператор: {counts.need_operator}
            </span>
          )}
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => void fetchDialogsList()}
            disabled={loading}
          >
            <RefreshCw className={cn("h-3.5 w-3.5", loading && "animate-spin")} />
            Обновить
          </Button>
        </div>
      </div>

      {/* Status filter strip */}
      <div className="flex flex-wrap items-center gap-1.5 border-b border-divider bg-surface-subtle px-5 py-2">
        {STATE_FILTERS.map((st) => {
          const active = stateFilter === st.id;
          return (
            <button
              key={st.id}
              type="button"
              onClick={() => setStateFilter(st.id)}
              className={cn(
                "cursor-pointer rounded-full px-3 py-1 text-xs font-medium transition-colors",
                active
                  ? "bg-sidebar text-white"
                  : "text-muted hover:bg-surface hover:text-ink",
              )}
            >
              {st.label}
            </button>
          );
        })}

        {isSupport && (
          <div className="ml-auto inline-flex items-center gap-1.5 rounded-full border border-warning-border-soft bg-warning-tint px-3 py-1 text-xs text-warning-strong">
            <Shield className="h-3.5 w-3.5" />
            Режим поддержки (PII Masking, только чтение)
          </div>
        )}
      </div>

      {error && (
        <div className="flex items-center gap-2 border-b border-danger-border-strong bg-danger-subtle px-5 py-2 text-xs text-danger-strong">
          <AlertCircle className="h-4 w-4 shrink-0" />
          <span>{error}</span>
        </div>
      )}

      {/* Two-pane main workspace */}
      <div className="flex min-h-0 flex-1 overflow-hidden">
        {/* Left: Dialog List */}
        <aside
          aria-label="Список диалогов"
          data-testid="dialogs-list"
          className="flex w-[360px] shrink-0 flex-col border-r border-default bg-surface"
        >
          <div
            onScroll={onInteract}
            className="flex-1 overflow-y-auto divide-y divide-divider"
          >
            {loading && dialogs.length === 0 ? (
              <div className="flex items-center justify-center py-12 text-xs text-muted">
                <Loader2 className="mr-2 h-4 w-4 animate-spin text-primary" />
                Загружаем диалоги...
              </div>
            ) : dialogs.length === 0 ? (
              <div className="px-5 py-12 text-center text-sm text-muted">
                <MessageSquare className="mx-auto mb-2 h-7 w-7 text-subtle" />
                Диалогов по текущим фильтрам нет
              </div>
            ) : (
              dialogs.map((dlg) => {
                const ch = CHANNELS[dlg.channel];
                const st = DIALOG_STATE_BY_ID[dlg.state];
                const isSelected = dlg.id === selectedDialogId;
                const contactHandle =
                  dlg.contact.ig_username || dlg.contact.phone || dlg.external_chat_id;

                return (
                  <button
                    key={dlg.id}
                    type="button"
                    data-testid={`dialog-item-${dlg.id}`}
                    data-dialog-state={dlg.state}
                    onClick={() => {
                      onInteract?.();
                      setSelectedDialogId(dlg.id);
                    }}
                    className={cn(
                      "w-full cursor-pointer border-l-[3px] px-4 py-3 text-left transition-colors",
                      isSelected
                        ? "border-l-primary bg-primary-subtle/70"
                        : st.hot
                          ? "border-l-danger bg-danger-tint/55 hover:bg-danger-subtle/70"
                          : "border-l-transparent bg-surface hover:bg-surface-subtle",
                    )}
                  >
                    <div className="flex items-start justify-between gap-2">
                      <div className="min-w-0">
                        <div className="truncate text-[13.5px] font-semibold text-ink">
                          {dlg.contact.display_name}
                        </div>
                        <div className="truncate text-[11.5px] text-muted">
                          {displayOrDash(contactHandle)}
                        </div>
                      </div>
                      <span className="shrink-0 font-mono text-[11px] text-muted tabular-nums">
                        {formatShortTime(dlg.last_message_at)}
                      </span>
                    </div>

                    <p className="mt-1.5 line-clamp-2 text-xs leading-snug text-body">
                      {displayOrDash(dlg.last_message)}
                    </p>

                    <div className="mt-2 flex flex-wrap items-center gap-1.5">
                      <span
                        className="inline-flex items-center rounded-full px-2 py-0.5 text-[11px] font-medium"
                        style={{ backgroundColor: ch.bg, color: ch.fg }}
                      >
                        {ch.label}
                      </span>
                      <span
                        className="inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] font-medium"
                        style={{
                          backgroundColor: st.bg,
                          color: st.fg,
                          borderColor: st.border,
                        }}
                      >
                        {st.hot && (
                          <span className="h-1.5 w-1.5 rounded-full bg-danger" />
                        )}
                        {st.label}
                      </span>
                      {dlg.lead_code && (
                        <span className="ml-auto rounded-full bg-surface-subtle px-2 py-0.5 font-mono text-[11px] font-medium text-body tabular-nums">
                          {dlg.lead_code}
                        </span>
                      )}
                    </div>
                  </button>
                );
              })
            )}
          </div>

          {page?.has_more && (
            <div className="flex shrink-0 items-center justify-between gap-2 border-t border-divider bg-surface-subtle px-3.5 py-2 text-xs text-muted">
              <span className="font-mono tabular-nums">
                {dialogs.length} из {counts?.total ?? page.total}
              </span>
              <Button
                type="button"
                variant="outline"
                size="sm"
                data-testid="dialogs-load-more"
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
        </aside>

        {/* Right: Active Chat Panel */}
        <section
          aria-label="Окно диалога"
          data-testid="dialog-chat-panel"
          className="flex min-w-0 flex-1 flex-col bg-page"
        >
          {!activeDialog ? (
            <div className="flex flex-1 flex-col items-center justify-center p-6 text-center text-sm text-muted">
              <MessageSquare className="mb-2 h-8 w-8 text-subtle" />
              Выберите диалог в списке слева, чтобы просмотреть переписку или
              перехватить чат у AI-бота.
            </div>
          ) : (
            <>
              {/* Chat Header */}
              <div className="flex flex-wrap items-center justify-between gap-3 border-b border-default bg-surface px-5 py-3">
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-2">
                    <h2 className="truncate text-[15px] font-semibold text-ink">
                      {activeDialog.contact.display_name}
                    </h2>
                    {activeChannelCfg && (
                      <span
                        className="inline-flex items-center rounded-full px-2.5 py-0.5 text-[11px] font-medium"
                        style={{
                          backgroundColor: activeChannelCfg.bg,
                          color: activeChannelCfg.fg,
                        }}
                      >
                        {activeChannelCfg.label}
                      </span>
                    )}
                    {activeStateCfg && (
                      <span
                        data-testid="active-dialog-state"
                        className="inline-flex items-center gap-1 rounded-full border px-2.5 py-0.5 text-[11px] font-semibold"
                        style={{
                          backgroundColor: activeStateCfg.bg,
                          color: activeStateCfg.fg,
                          borderColor: activeStateCfg.border,
                        }}
                      >
                        {activeStateCfg.hot && (
                          <span className="h-1.5 w-1.5 rounded-full bg-danger" />
                        )}
                        {activeStateCfg.label}
                      </span>
                    )}
                  </div>

                  <div className="mt-1 flex flex-wrap items-center gap-3 text-xs text-muted">
                    <span>
                      {displayOrDash(
                        activeDialog.contact.ig_username ||
                          activeDialog.contact.phone ||
                          activeDialog.external_chat_id,
                      )}
                    </span>
                    {activeDialog.contact.last_filial && (
                      <span>Филиал: {activeDialog.contact.last_filial}</span>
                    )}
                    {activeDialog.lead_id && activeDialog.lead_code && (
                      <button
                        type="button"
                        data-testid="open-linked-lead"
                        onClick={() => setDrawerLeadId(activeDialog.lead_id!)}
                        className="inline-flex cursor-pointer items-center gap-1 font-medium text-primary hover:underline"
                      >
                        <span>
                          Заявка{" "}
                          <span className="font-mono tabular-nums">
                            {activeDialog.lead_code}
                          </span>
                        </span>
                        {activeLeadStageCfg && (
                          <Badge
                            variant="neutral"
                            className="px-1.5 py-0 text-[10px]"
                          >
                            {activeLeadStageCfg.shortLabel}
                          </Badge>
                        )}
                        <ExternalLink className="h-3 w-3" />
                      </button>
                    )}
                    {!activeDialog.lead_id && canMutate && (
                      <button
                        type="button"
                        data-testid="create-lead-from-dialog"
                        disabled={actionBusy !== null}
                        onClick={() => void handleCreateLead()}
                        className="inline-flex cursor-pointer items-center gap-1 font-medium text-primary hover:underline disabled:cursor-default disabled:opacity-60"
                      >
                        {actionBusy === "create-lead" ? (
                          <Loader2 className="h-3 w-3 animate-spin" />
                        ) : (
                          <Plus className="h-3 w-3" />
                        )}
                        Создать заявку
                      </button>
                    )}
                  </div>
                </div>

                {/* Handoff Action Buttons */}
                {canMutate && (
                  <div className="flex flex-wrap items-center gap-2">
                    {activeDialog.state === "closed" ? (
                      <Button
                        type="button"
                        size="sm"
                        data-testid="btn-reopen-dialog"
                        onClick={() => void handleTakeover()}
                        disabled={actionBusy !== null}
                      >
                        {actionBusy === "takeover" ? (
                          <Loader2 className="h-3.5 w-3.5 animate-spin" />
                        ) : (
                          <RotateCcw className="h-3.5 w-3.5" />
                        )}
                        Открыть снова
                      </Button>
                    ) : (
                      activeDialog.state !== "need_operator" && (
                        <Button
                          type="button"
                          size="sm"
                          data-testid="btn-takeover-dialog"
                          onClick={() => void handleTakeover()}
                          disabled={actionBusy !== null}
                        >
                          {actionBusy === "takeover" ? (
                            <Loader2 className="h-3.5 w-3.5 animate-spin" />
                          ) : (
                            <Hand className="h-3.5 w-3.5" />
                          )}
                          Взять диалог у бота
                        </Button>
                      )
                    )}

                    {activeDialog.state === "need_operator" && (
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        data-testid="btn-release-bot"
                        onClick={() => void handleRelease("bot")}
                        disabled={actionBusy !== null}
                      >
                        {actionBusy === "release-bot" ? (
                          <Loader2 className="h-3.5 w-3.5 animate-spin" />
                        ) : (
                          <RotateCcw className="h-3.5 w-3.5" />
                        )}
                        Вернуть боту
                      </Button>
                    )}

                    {activeDialog.state !== "closed" && (
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        data-testid="btn-close-dialog"
                        onClick={() => void handleRelease("close")}
                        disabled={actionBusy !== null}
                      >
                        {actionBusy === "release-close" ? (
                          <Loader2 className="h-3.5 w-3.5 animate-spin" />
                        ) : (
                          <XCircle className="h-3.5 w-3.5" />
                        )}
                        Закрыть диалог
                      </Button>
                    )}
                  </div>
                )}
              </div>

              {/* Status banners */}
              {notice && (
                <div
                  role="status"
                  className="flex items-center gap-2 border-b border-success-border-soft bg-success-subtle px-5 py-2 text-xs text-success-strong"
                >
                  <CheckCircle2 className="h-4 w-4 shrink-0" />
                  <span>{notice}</span>
                </div>
              )}

              {messagesError && (
                <div className="flex items-center gap-2 border-b border-danger-border-strong bg-danger-subtle px-5 py-2 text-xs text-danger-strong">
                  <AlertCircle className="h-4 w-4 shrink-0" />
                  <span>{messagesError}</span>
                </div>
              )}

              {/* Message Feed */}
              <div
                data-testid="dialog-messages-feed"
                className="flex-1 space-y-3 overflow-y-auto px-5 py-4"
              >
                {messagesLoading && messages.length === 0 ? (
                  <div className="flex items-center justify-center py-10 text-xs text-muted">
                    <Loader2 className="mr-2 h-4 w-4 animate-spin text-primary" />
                    Загружаем сообщения...
                  </div>
                ) : messages.length === 0 ? (
                  <div className="py-10 text-center text-xs text-muted">
                    Сообщений в этом диалоге пока нет.
                  </div>
                ) : (
                  messages.map((msg) => {
                    const isOperator = msg.sender_type === "operator";
                    const isBot = msg.sender_type === "bot";

                    return (
                      <div
                        key={msg.id}
                        data-testid={`dialog-message-${msg.sender_type}`}
                        className={cn(
                          "flex flex-col",
                          isOperator || isBot ? "items-end" : "items-start",
                        )}
                      >
                        <div className="mb-1 flex items-center gap-1.5 text-[11px] text-muted">
                          {isBot && <Bot className="h-3 w-3 text-primary-strong" />}
                          {isOperator && (
                            <User className="h-3 w-3 text-primary" />
                          )}
                          <span className="font-medium">
                            {isOperator
                              ? msg.sender_name || "Оператор"
                              : isBot
                                ? "AI-бот"
                                : "Пациент"}
                          </span>
                          <span className="font-mono tabular-nums">
                            · {formatDateTime(msg.created_at)}
                          </span>
                        </div>

                        <div
                          className={cn(
                            "max-w-[78%] whitespace-pre-wrap rounded-2xl px-3.5 py-2.5 text-[13.5px] leading-relaxed shadow-2xs",
                            isOperator
                              ? "rounded-tr-xs bg-primary text-white"
                              : isBot
                                ? "rounded-tr-xs border border-primary/20 bg-surface-subtle text-ink"
                                : "rounded-tl-xs border border-primary/15 bg-surface text-ink",
                          )}
                        >
                          {msg.body}
                        </div>
                      </div>
                    );
                  })
                )}
                <div ref={messagesEndRef} />
              </div>

              {/* Composer */}
              {canMutate && (
                <div className="border-t border-default bg-surface px-5 py-3">
                  {activeDialog.state === "bot" && (
                    <div className="mb-2 flex items-center justify-between gap-2 rounded-xl border border-primary-border bg-primary-subtle px-3 py-1.5 text-xs text-primary-strong">
                      <span>
                        Сейчас диалог ведёт AI-бот. Нажмите «Взять диалог у
                        бота», чтобы поставить бота на паузу перед ответом.
                      </span>
                    </div>
                  )}

                  {activeDialog.state === "closed" ? (
                    <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-default bg-surface-subtle px-3 py-2 text-xs text-muted">
                      <span>
                        Диалог закрыт. Нажмите «Открыть снова», чтобы продолжить
                        переписку с пациентом.
                      </span>
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        onClick={() => void handleTakeover()}
                        disabled={actionBusy !== null}
                      >
                        {actionBusy === "takeover" ? (
                          <Loader2 className="h-3.5 w-3.5 animate-spin" />
                        ) : (
                          <RotateCcw className="h-3.5 w-3.5" />
                        )}
                        Открыть снова
                      </Button>
                    </div>
                  ) : (
                    <>
                      <div
                        data-testid="dialog-quick-replies"
                        className="mb-2 flex flex-wrap items-center gap-1.5"
                      >
                        <span className="mr-0.5 text-[11px] font-semibold tracking-widest text-muted uppercase">
                          Шаблоны:
                        </span>
                        {QUICK_REPLY_TEMPLATES.map((tpl) => (
                          <button
                            key={tpl.id}
                            type="button"
                            data-testid={`quick-reply-${tpl.id}`}
                            onClick={() => {
                              setDraft((prev) => {
                                const trimmed = prev.trim();
                                return trimmed ? `${trimmed} ${tpl.text}` : tpl.text;
                              });
                              composerInputRef.current?.focus();
                            }}
                            className="rounded-full border border-primary/20 bg-surface-subtle px-2.5 py-0.5 text-xs text-body transition-colors hover:border-primary hover:bg-primary-soft hover:text-ink cursor-pointer"
                          >
                            {tpl.label}
                          </button>
                        ))}
                      </div>
                      <form
                        onSubmit={handleSendForm}
                        className="flex items-end gap-2.5"
                      >
                        <Textarea
                          ref={composerInputRef}
                          aria-label="Ответ пациенту"
                          data-testid="dialog-message-input"
                          rows={2}
                          placeholder="Напишите ответ пациенту… (Enter — отправить, Shift+Enter — перенос)"
                          value={draft}
                          onChange={(e) => setDraft(e.target.value)}
                          onKeyDown={handleTextareaKeyDown}
                          disabled={actionBusy === "send"}
                          className="min-h-[44px] flex-1 resize-none"
                        />
                        <Button
                          type="submit"
                          data-testid="btn-send-message"
                          disabled={!draft.trim() || actionBusy !== null}
                        >
                          {actionBusy === "send" ? (
                            <Loader2 className="h-4 w-4 animate-spin" />
                          ) : (
                            <Send className="h-4 w-4" />
                          )}
                          Отправить
                        </Button>
                      </form>
                    </>
                  )}
                </div>
              )}
            </>
          )}
        </section>
      </div>

      {/* Linked Lead Drawer (reused from Leads module) */}
      <LeadDrawer
        leadId={drawerLeadId}
        organizationId={
          isSupport ? activeDialog?.organization_id : undefined
        }
        user={user}
        onClose={() => setDrawerLeadId(null)}
        onLeadUpdated={() => {
          void fetchDialogsList();
          if (selectedDialogId) {
            void fetchMessages(selectedDialogId);
          }
        }}
      />
    </div>
  );
}
