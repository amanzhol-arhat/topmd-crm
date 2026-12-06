import { Bell, Loader2, X } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ChangePasswordModal } from "@/components/auth/ChangePasswordModal";
import { LoginPage } from "@/components/auth/LoginPage";
import { SetPasswordPage } from "@/components/auth/SetPasswordPage";
import { DialogsPage } from "@/components/dialogs/DialogsPage";
import { AppShell } from "@/components/layout/AppShell";
import { AnalyticsPage } from "@/components/analytics/AnalyticsPage";
import { ContactsPage } from "@/components/contacts/ContactsPage";
import { LeadsPage } from "@/components/leads/LeadsPage";
import { ProjectsPage } from "@/components/projects/ProjectsPage";
import { StaffPage } from "@/components/staff/StaffPage";
import { TasksPage } from "@/components/tasks/TasksPage";
import { PlaceholderSection } from "@/components/sections/PlaceholderSection";
import {
  fetchHealth,
  fetchMe,
  fetchNeedOperatorDialogsCount,
  listLeads,
  listTasksPage,
  logout,
  setUnauthorizedHandler,
} from "@/lib/api";
import { countOverdueTasks } from "@/components/tasks/taskUtils";
import { useNotificationReadState } from "@/lib/notificationReadState";
import { clearRevealedContacts } from "@/lib/piiRevealCache";
import { subscribeRealtimeEvents } from "@/lib/realtime";
import { buildPath, isSafeInternalPath, useAppRouter } from "@/lib/router";
import {
  CHANNELS,
  type HealthReport,
  type NavBadges,
  type NavSectionId,
  type RealtimeEvent,
  type SystemNotification,
  type UserProfile,
} from "@/types/crm";

/** Where to land after login: the deep link the user opened, or the role's home section. */
function postLoginPath(user: UserProfile): string {
  const next = new URLSearchParams(window.location.search).get("next");
  if (isSafeInternalPath(next)) return next;
  return user.role === "topmd_team" ? "/tasks" : "/leads";
}

interface LiveToast {
  id: string;
  title: string;
  body: string;
}

const EMPTY_BADGES: NavBadges = {
  newLeads: 0,
  needOperatorDialogs: 0,
  overdueTasks: 0,
};

export function App() {
  const { search, isLogin, isSetPassword, section, navigate } = useAppRouter();
  const [health, setHealth] = useState<HealthReport | null>(null);
  const [user, setUser] = useState<UserProfile | null>(null);
  const [authLoading, setAuthLoading] = useState(true);
  const [loginNotice, setLoginNotice] = useState<string | null>(null);
  const [changePasswordOpen, setChangePasswordOpen] = useState(false);
  const [badges, setBadges] = useState<NavBadges>(EMPTY_BADGES);
  const [badgesLoaded, setBadgesLoaded] = useState(false);
  const [searchQuery, setSearchQuery] = useState("");
  const [realtimeTick, setRealtimeTick] = useState(0);
  const [lastUpdatedLeadId, setLastUpdatedLeadId] = useState<string | null>(
    null,
  );
  const [dialogRealtimeTick, setDialogRealtimeTick] = useState(0);
  const [lastUpdatedDialogId, setLastUpdatedDialogId] = useState<string | null>(
    null,
  );
  const [liveToasts, setLiveToasts] = useState<LiveToast[]>([]);

  const isDemoSource = health?.source === "fixtures";

  const systemNotifications = useMemo<SystemNotification[]>(() => {
    if (!health || health.status === "ok") {
      return [];
    }
    const alerts: SystemNotification[] = [];
    for (const [depName, dep] of Object.entries(health.dependencies ?? {})) {
      if (dep.status !== "ok") {
        alerts.push({
          id: `health-${depName}`,
          level: "error",
          title: `Сбой сервиса: ${depName}`,
          detail: dep.error || "Зависимость недоступна",
        });
      }
    }
    if (alerts.length === 0) {
      alerts.push({
        id: "health-degraded",
        level: "error",
        title: "Сбой системного сервиса",
        detail: `Статус сервера: ${health.status}`,
      });
    }
    return alerts;
  }, [health]);

  useEffect(() => {
    let active = true;

    const bootstrap = async () => {
      const [healthResult, meResult] = await Promise.allSettled([
        fetchHealth(),
        fetchMe(),
      ]);

      if (!active) return;

      if (healthResult.status === "fulfilled") {
        setHealth(healthResult.value);
      }

      if (meResult.status === "fulfilled") {
        const currentUser = meResult.value;
        setUser(currentUser);
        if (window.location.pathname === "/login" || window.location.pathname === "/") {
          navigate(postLoginPath(currentUser), { replace: true });
        }
      } else {
        setUser(null);
        const { pathname, search } = window.location;
        if (pathname !== "/login" && pathname !== "/set-password") {
          // Keep the deep link (/leads/L-1041?view=list) to return to it after login.
          const next = pathname === "/" ? null : `${pathname}${search}`;
          navigate(buildPath(["login"], { next }), { replace: true });
        }
      }

      setAuthLoading(false);
    };

    void bootstrap();
    return () => {
      active = false;
    };
  }, [navigate]);

  const loadBadges = useCallback(async (currentUser: UserProfile) => {
    const nowMs = Date.now();

    const [leadsRes, tasksRes, dialogsCount] = await Promise.allSettled([
      currentUser.role !== "topmd_team" ? listLeads() : Promise.resolve(null),
      currentUser.role !== "topmd_support"
        ? listTasksPage()
        : Promise.resolve(null),
      fetchNeedOperatorDialogsCount(),
    ]);

    const newLeads =
      leadsRes.status === "fulfilled" && leadsRes.value
        ? (leadsRes.value.aggregates?.by_status?.new?.count ?? 0)
        : 0;

    const overdueTasks =
      tasksRes.status === "fulfilled" && tasksRes.value
        ? (tasksRes.value.overdue_count ??
          tasksRes.value.counts?.overdue ??
          countOverdueTasks(tasksRes.value.items, nowMs))
        : 0;

    const needOperatorDialogs =
      dialogsCount.status === "fulfilled" ? dialogsCount.value : null;

    setBadges((prev) => ({
      newLeads,
      overdueTasks,
      needOperatorDialogs:
        needOperatorDialogs !== null
          ? needOperatorDialogs
          : prev.needOperatorDialogs,
    }));
    setBadgesLoaded(true);
  }, []);

  useEffect(() => {
    if (!user) {
      setBadges(EMPTY_BADGES);
      setBadgesLoaded(false);
      setLiveToasts([]);
      return;
    }
    setBadgesLoaded(false);
    if (user.role === "topmd_support") {
      setLiveToasts([]);
    }
    void loadBadges(user);
  }, [user, loadBadges]);

  const pushToast = useCallback((id: string, title: string, body: string) => {
    setLiveToasts((prev) => [{ id, title, body }, ...prev].slice(0, 3));
    window.setTimeout(() => {
      setLiveToasts((prev) => prev.filter((item) => item.id !== id));
    }, 6000);
  }, []);

  useEffect(() => {
    if (!user || user.role === "topmd_team") {
      return;
    }

    const isSupport = user.role === "topmd_support";

    const handleRealtimeEvent = (ev: RealtimeEvent) => {
      if (ev.type === "lead.created" || ev.type === "lead.updated") {
        setRealtimeTick((v) => v + 1);
        setLastUpdatedLeadId(ev.payload.lead_id);
        void loadBadges(user);

        // Routine clinic lead notifications are silenced for topmd_support.
        if (!isSupport && ev.type === "lead.created") {
          const chLabel = CHANNELS[ev.payload.channel]?.label ?? ev.payload.channel;
          const who = ev.payload.contact_name || "Новый пациент";
          pushToast(
            ev.id,
            `Новая заявка ${ev.payload.code} (${chLabel})`,
            `${who}${ev.payload.need ? ` — ${ev.payload.need}` : ""}`,
          );
        }
        return;
      }

      if (ev.type === "dialog.message") {
        setRealtimeTick((v) => v + 1);
        setDialogRealtimeTick((v) => v + 1);
        setLastUpdatedDialogId(ev.payload.dialog_id);
        if (ev.payload.lead_id) {
          setLastUpdatedLeadId(ev.payload.lead_id);
        }
        // Routine clinic message notifications are silenced for topmd_support.
        if (!isSupport && ev.payload.sender_type !== "operator") {
          const chLabel = CHANNELS[ev.payload.channel]?.label ?? ev.payload.channel;
          const who = ev.payload.contact_name || ev.payload.lead_code || "Диалог";
          pushToast(
            ev.id,
            `Новое сообщение (${chLabel}) — ${who}`,
            ev.payload.body,
          );
        }
        return;
      }

      if (ev.type === "dialog.state_changed") {
        setDialogRealtimeTick((v) => v + 1);
        setLastUpdatedDialogId(ev.payload.dialog_id);
        if (ev.payload.state === "need_operator") {
          setBadges((prev) => ({
            ...prev,
            needOperatorDialogs: prev.needOperatorDialogs + 1,
          }));
          if (!isSupport) {
            const who = ev.payload.contact_name || ev.payload.lead_code || "Диалог";
            pushToast(
              ev.id,
              "Нужен оператор",
              `${who} — диалог передан оператору`,
            );
          }
        }
        void loadBadges(user);
      }
    };

    return subscribeRealtimeEvents({ onEvent: handleRealtimeEvent });
  }, [user, loadBadges, pushToast]);

  useEffect(() => {
    setUnauthorizedHandler(() => {
      clearRevealedContacts();
      setUser(null);
      setBadges(EMPTY_BADGES);
      setBadgesLoaded(false);
      setChangePasswordOpen(false);
      setLoginNotice("Сессия завершена. Войдите заново.");
      navigate("/login", { replace: true });
    });
    return () => setUnauthorizedHandler(null);
  }, [navigate]);

  const handleLoginSuccess = (loggedInUser: UserProfile) => {
    setLoginNotice(null);
    setUser(loggedInUser);
    setSearchQuery("");
    navigate(postLoginPath(loggedInUser), { replace: true });
  };

  const handleLogout = async () => {
    try {
      await logout();
    } catch {
      // Clear local session state even if logout request fails.
    } finally {
      clearRevealedContacts();
      setUser(null);
      setBadges(EMPTY_BADGES);
      setBadgesLoaded(false);
      setSearchQuery("");
      navigate("/login", { replace: true });
    }
  };

  const {
    unreadBadges,
    unreadSystemNotifications,
    markCategoryRead,
    markSectionRead,
    markSystemNotificationRead,
    markAllNotificationsRead,
  } = useNotificationReadState({
    userId: user?.id ?? null,
    isSupport: user?.role === "topmd_support",
    badges,
    badgesLoaded,
    systemNotifications,
  });

  const prevSectionRef = useRef<NavSectionId>(section);
  useEffect(() => {
    if (prevSectionRef.current !== section) {
      prevSectionRef.current = section;
      if (user) {
        markSectionRead(section);
      }
    }
  }, [section, user, markSectionRead]);

  const handleSelectSection = useCallback(
    (nextSection: NavSectionId) => {
      markSectionRead(nextSection);
      navigate(`/${nextSection}`);
    },
    [markSectionRead, navigate],
  );

  const handleLeadsInteract = useCallback(() => {
    markCategoryRead("newLeads");
  }, [markCategoryRead]);

  const handleDialogsInteract = useCallback(() => {
    markCategoryRead("needOperatorDialogs");
  }, [markCategoryRead]);

  const handleTasksInteract = useCallback(() => {
    markCategoryRead("overdueTasks");
  }, [markCategoryRead]);

  const handleNewLeadsSync = useCallback((newLeadsCount: number) => {
    setBadges((prev) =>
      prev.newLeads === newLeadsCount
        ? prev
        : { ...prev, newLeads: newLeadsCount },
    );
  }, []);

  const handleOverdueTasksSync = useCallback((overdueCount: number) => {
    setBadges((prev) =>
      prev.overdueTasks === overdueCount
        ? prev
        : { ...prev, overdueTasks: overdueCount },
    );
  }, []);

  const handleNeedOperatorDialogsSync = useCallback(
    (needOperatorCount: number) => {
      setBadges((prev) =>
        prev.needOperatorDialogs === needOperatorCount
          ? prev
          : { ...prev, needOperatorDialogs: needOperatorCount },
      );
    },
    [],
  );

  if (isSetPassword) {
    const token = new URLSearchParams(search).get("token") ?? "";
    return (
      <SetPasswordPage
        token={token}
        onSuccess={handleLoginSuccess}
        onGoToLogin={() => navigate("/login", { replace: true })}
      />
    );
  }

  if (authLoading) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-page text-sm text-muted">
        <Loader2 className="mr-2 h-4 w-4 animate-spin text-primary" />
        Загружаем TopMD CRM...
      </div>
    );
  }

  if (!user || isLogin) {
    return (
      <LoginPage
        isDemoSource={isDemoSource}
        notice={loginNotice}
        onSuccess={handleLoginSuccess}
      />
    );
  }

  return (
    <AppShell
      user={user}
      activeSection={section}
      onSelectSection={handleSelectSection}
      unreadBadges={unreadBadges}
      unreadSystemNotifications={unreadSystemNotifications}
      onMarkCategoryRead={markCategoryRead}
      onMarkSystemRead={markSystemNotificationRead}
      onMarkAllRead={markAllNotificationsRead}
      searchQuery={searchQuery}
      onSearchChange={setSearchQuery}
      isDemoSource={isDemoSource}
      onOpenChangePassword={() => setChangePasswordOpen(true)}
      onLogout={() => void handleLogout()}
    >
      {section === "leads" ? (
        <LeadsPage
          user={user}
          searchQuery={searchQuery}
          onBadgesSync={handleNewLeadsSync}
          onInteract={handleLeadsInteract}
          realtimeTick={realtimeTick}
          lastUpdatedLeadId={lastUpdatedLeadId}
        />
      ) : section === "dialogs" ? (
        <DialogsPage
          user={user}
          searchQuery={searchQuery}
          onBadgesSync={handleNeedOperatorDialogsSync}
          onInteract={handleDialogsInteract}
          realtimeTick={dialogRealtimeTick}
          lastUpdatedDialogId={lastUpdatedDialogId}
        />
      ) : section === "tasks" ? (
        <TasksPage
          user={user}
          searchQuery={searchQuery}
          realtimeTick={realtimeTick}
          onOverdueSync={handleOverdueTasksSync}
          onInteract={handleTasksInteract}
        />
      ) : section === "projects" ? (
        <ProjectsPage
          user={user}
          searchQuery={searchQuery}
          realtimeTick={realtimeTick}
        />
      ) : section === "contacts" ? (
        <ContactsPage
          user={user}
          searchQuery={searchQuery}
          realtimeTick={realtimeTick}
        />
      ) : section === "analytics" ? (
        <AnalyticsPage user={user} realtimeTick={realtimeTick} />
      ) : section === "staff" ? (
        <StaffPage user={user} searchQuery={searchQuery} />
      ) : (
        <PlaceholderSection
          section={section}
          canViewLeads={user.role !== "topmd_team"}
          onBackToLeads={() => handleSelectSection("leads")}
        />
      )}

      <ChangePasswordModal
        open={changePasswordOpen}
        onClose={() => setChangePasswordOpen(false)}
        onSuccess={(updatedUser) => {
          setUser(updatedUser);
        }}
      />

      {liveToasts.length > 0 && (
        <div
          aria-live="polite"
          className="pointer-events-none fixed right-5 bottom-5 z-50 flex w-80 flex-col gap-2"
        >
          {liveToasts.map((toast) => (
            <div
              key={toast.id}
              role="status"
              data-testid="live-toast"
              className="pointer-events-auto flex items-start gap-2.5 rounded-2xl border border-primary/20 bg-surface px-4 py-3 shadow-md"
            >
              <Bell className="mt-0.5 h-4 w-4 shrink-0 text-primary" />
              <div className="min-w-0 flex-1">
                <div className="truncate text-xs font-semibold text-ink">
                  {toast.title}
                </div>
                {toast.body && (
                  <div className="mt-0.5 line-clamp-2 text-xs text-muted">
                    {toast.body}
                  </div>
                )}
              </div>
              <button
                type="button"
                aria-label="Скрыть уведомление"
                onClick={() =>
                  setLiveToasts((prev) =>
                    prev.filter((item) => item.id !== toast.id),
                  )
                }
                className="text-subtle hover:text-ink"
              >
                <X className="h-3.5 w-3.5" />
              </button>
            </div>
          ))}
        </div>
      )}
    </AppShell>
  );
}

export default App;
