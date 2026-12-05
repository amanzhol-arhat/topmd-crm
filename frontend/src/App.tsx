import { Loader2 } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { LoginPage } from "@/components/auth/LoginPage";
import { AppShell } from "@/components/layout/AppShell";
import { LeadsPage } from "@/components/leads/LeadsPage";
import { PlaceholderSection } from "@/components/sections/PlaceholderSection";
import {
  fetchHealth,
  fetchMe,
  fetchNeedOperatorDialogsCount,
  listLeads,
  listTasks,
  logout,
} from "@/lib/api";
import { useAppRouter } from "@/lib/router";
import type {
  HealthReport,
  NavBadges,
  NavSectionId,
  UserProfile,
} from "@/types/crm";

const EMPTY_BADGES: NavBadges = {
  newLeads: 0,
  needOperatorDialogs: 0,
  overdueTasks: 0,
};

export function App() {
  const { isLogin, section, navigate } = useAppRouter();
  const [health, setHealth] = useState<HealthReport | null>(null);
  const [user, setUser] = useState<UserProfile | null>(null);
  const [authLoading, setAuthLoading] = useState(true);
  const [badges, setBadges] = useState<NavBadges>(EMPTY_BADGES);
  const [searchQuery, setSearchQuery] = useState("");

  const isDemoSource = health?.source === "fixtures";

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
          navigate(currentUser.role === "topmd_team" ? "/tasks" : "/leads", {
            replace: true,
          });
        }
      } else {
        setUser(null);
        if (window.location.pathname !== "/login") {
          navigate("/login", { replace: true });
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
      currentUser.role !== "topmd_support" ? listTasks() : Promise.resolve([]),
      fetchNeedOperatorDialogsCount(),
    ]);

    const newLeads =
      leadsRes.status === "fulfilled" && leadsRes.value
        ? (leadsRes.value.aggregates?.by_status?.new?.count ?? 0)
        : 0;

    const overdueTasks =
      tasksRes.status === "fulfilled"
        ? tasksRes.value.filter(
            (t) =>
              !t.is_done &&
              Boolean(t.due_at) &&
              new Date(t.due_at as string).getTime() < nowMs,
          ).length
        : 0;

    const needOperatorDialogs =
      dialogsCount.status === "fulfilled" ? dialogsCount.value : 0;

    setBadges({ newLeads, overdueTasks, needOperatorDialogs });
  }, []);

  useEffect(() => {
    if (!user) {
      setBadges(EMPTY_BADGES);
      return;
    }
    void loadBadges(user);
  }, [user, loadBadges]);

  const handleLoginSuccess = (loggedInUser: UserProfile) => {
    setUser(loggedInUser);
    setSearchQuery("");
    navigate(loggedInUser.role === "topmd_team" ? "/tasks" : "/leads", {
      replace: true,
    });
  };

  const handleLogout = async () => {
    try {
      await logout();
    } catch {
      // Clear local session state even if logout request fails.
    } finally {
      setUser(null);
      setBadges(EMPTY_BADGES);
      setSearchQuery("");
      navigate("/login", { replace: true });
    }
  };

  const handleSelectSection = (nextSection: NavSectionId) => {
    navigate(`/${nextSection}`);
  };

  const handleNewLeadsSync = useCallback((newLeadsCount: number) => {
    setBadges((prev) =>
      prev.newLeads === newLeadsCount
        ? prev
        : { ...prev, newLeads: newLeadsCount },
    );
  }, []);

  if (authLoading) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-[#EEF2F6] text-sm text-[#5A6876]">
        <Loader2 className="mr-2 h-4 w-4 animate-spin text-[#1769C2]" />
        Загружаем TopMD CRM...
      </div>
    );
  }

  if (!user || isLogin) {
    return (
      <LoginPage isDemoSource={isDemoSource} onSuccess={handleLoginSuccess} />
    );
  }

  return (
    <AppShell
      user={user}
      activeSection={section}
      onSelectSection={handleSelectSection}
      badges={badges}
      searchQuery={searchQuery}
      onSearchChange={setSearchQuery}
      isDemoSource={isDemoSource}
      onLogout={() => void handleLogout()}
    >
      {section === "leads" ? (
        <LeadsPage
          user={user}
          searchQuery={searchQuery}
          onBadgesSync={handleNewLeadsSync}
        />
      ) : (
        <PlaceholderSection
          section={section}
          canViewLeads={user.role !== "topmd_team"}
          onBackToLeads={() => handleSelectSection("leads")}
        />
      )}
    </AppShell>
  );
}

export default App;
