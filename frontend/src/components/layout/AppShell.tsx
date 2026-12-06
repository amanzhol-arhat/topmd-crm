import {
  AlertTriangle,
  BarChart3,
  Bell,
  BookOpen,
  CheckCheck,
  CheckSquare,
  ChevronDown,
  FileText,
  FolderKanban,
  Inbox,
  KeyRound,
  LogOut,
  MessageSquare,
  Search,
  Shield,
  Sparkles,
  UserCog,
  Users,
  X,
} from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { TopmdEmblem } from "@/components/ui/TopmdLogo";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { formatRoleLabel, getInitials } from "@/lib/format";
import type { NotificationCategory } from "@/lib/notificationReadState";
import { cn } from "@/lib/utils";
import type {
  NavBadges,
  NavSectionId,
  SystemNotification,
  UserProfile,
} from "@/types/crm";

export interface NavItemConfig {
  id: NavSectionId;
  label: string;
  phase: "v1" | "v2";
  icon: typeof Inbox;
  adminOnly?: boolean;
}

/** Sections that filter their own list directly by the header search query. */
const SECTION_SEARCH_PLACEHOLDERS: Record<NavSectionId, string> = {
  leads: "пациент, телефон, врач, заявка",
  dialogs: "пациент, телефон, сообщение, код заявки",
  contacts: "имя пациента, телефон, Instagram, филиал",
  projects: "название проекта, тег, шаг внедрения",
  tasks: "задача, проект, код заявки, исполнитель",
  staff: "имя сотрудника или email",
  analytics: "введите запрос и выберите раздел для поиска",
  automation: "введите запрос и выберите раздел для поиска",
  documents: "введите запрос и выберите раздел для поиска",
  kb: "введите запрос и выберите раздел для поиска",
};

const DIRECT_SEARCH_SECTIONS = new Set<NavSectionId>([
  "leads",
  "dialogs",
  "contacts",
  "projects",
  "tasks",
  "staff",
]);

function getRoleSearchSections(role: UserProfile["role"]): NavSectionId[] {
  switch (role) {
    case "topmd_team":
      return ["tasks", "projects"];
    case "topmd_support":
      return ["leads", "dialogs", "contacts"];
    case "clinic_admin":
      return ["leads", "dialogs", "contacts", "tasks", "projects", "staff"];
    case "clinic_operator":
    default:
      return ["leads", "dialogs", "contacts", "tasks", "projects"];
  }
}

export const NAV_ITEMS: readonly NavItemConfig[] = [
  { id: "leads", label: "Заявки", phase: "v1", icon: Inbox },
  { id: "dialogs", label: "Диалоги", phase: "v1", icon: MessageSquare },
  { id: "contacts", label: "Контакты", phase: "v1", icon: Users },
  { id: "projects", label: "Проекты", phase: "v1", icon: FolderKanban },
  { id: "tasks", label: "Задачи", phase: "v1", icon: CheckSquare },
  { id: "analytics", label: "Аналитика", phase: "v1", icon: BarChart3 },
  {
    id: "staff",
    label: "Сотрудники",
    phase: "v1",
    icon: UserCog,
    adminOnly: true,
  },
  { id: "automation", label: "Автоматизация", phase: "v2", icon: Sparkles },
  { id: "documents", label: "Документы", phase: "v2", icon: FileText },
  { id: "kb", label: "База знаний", phase: "v2", icon: BookOpen },
] as const;

interface AppShellProps {
  user: UserProfile;
  activeSection: NavSectionId;
  onSelectSection: (section: NavSectionId) => void;
  unreadBadges: NavBadges;
  unreadSystemNotifications?: SystemNotification[];
  onMarkCategoryRead?: (category: NotificationCategory) => void;
  onMarkSystemRead?: (id: string) => void;
  onMarkAllRead?: () => void;
  searchQuery: string;
  onSearchChange: (value: string) => void;
  isDemoSource: boolean;
  onOpenChangePassword?: () => void;
  onLogout: () => void;
  children: ReactNode;
}

export function AppShell({
  user,
  activeSection,
  onSelectSection,
  unreadBadges,
  unreadSystemNotifications = [],
  onMarkCategoryRead,
  onMarkSystemRead,
  onMarkAllRead,
  searchQuery,
  onSearchChange,
  isDemoSource,
  onOpenChangePassword,
  onLogout,
  children,
}: AppShellProps) {
  const [notifOpen, setNotifOpen] = useState(false);
  const [profileOpen, setProfileOpen] = useState(false);
  const [searchFocused, setSearchFocused] = useState(false);
  const notifRef = useRef<HTMLDivElement>(null);
  const profileRef = useRef<HTMLDivElement>(null);
  const searchRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!notifOpen && !profileOpen && !searchFocused) return;
    const handleOutside = (e: MouseEvent) => {
      if (notifRef.current && !notifRef.current.contains(e.target as Node)) {
        setNotifOpen(false);
      }
      if (
        profileRef.current &&
        !profileRef.current.contains(e.target as Node)
      ) {
        setProfileOpen(false);
      }
      if (searchRef.current && !searchRef.current.contains(e.target as Node)) {
        setSearchFocused(false);
      }
    };
    document.addEventListener("mousedown", handleOutside);
    return () => document.removeEventListener("mousedown", handleOutside);
  }, [notifOpen, profileOpen, searchFocused]);

  const v1Items = NAV_ITEMS.filter(
    (item) =>
      item.phase === "v1" &&
      (!item.adminOnly || user.role === "clinic_admin"),
  );
  const v2Items = NAV_ITEMS.filter((item) => item.phase === "v2");

  const isSupport = user.role === "topmd_support";
  const unreadNewLeads = isSupport ? 0 : unreadBadges.newLeads;
  const unreadDialogs = isSupport ? 0 : unreadBadges.needOperatorDialogs;
  const unreadOverdueTasks = isSupport ? 0 : unreadBadges.overdueTasks;

  const getBadgeCount = (id: NavSectionId): number => {
    switch (id) {
      case "leads":
        return unreadNewLeads;
      case "dialogs":
        return unreadDialogs;
      case "tasks":
        return unreadOverdueTasks;
      default:
        return 0;
    }
  };

  const clinicNotificationsCount =
    unreadNewLeads + unreadDialogs + unreadOverdueTasks;
  const totalNotifications =
    unreadSystemNotifications.length + clinicNotificationsCount;

  const handleSelectNavSection = (id: NavSectionId) => {
    if (!isSupport) {
      if (id === "leads") onMarkCategoryRead?.("newLeads");
      else if (id === "dialogs") onMarkCategoryRead?.("needOperatorDialogs");
      else if (id === "tasks") onMarkCategoryRead?.("overdueTasks");
    }
    onSelectSection(id);
  };

  return (
    <div className="flex h-screen overflow-hidden bg-page text-ink">
      {/* Left Sidebar */}
      <aside
        aria-label="Основная навигация"
        className="flex w-[228px] shrink-0 flex-col bg-sidebar text-sidebar-text"
      >
        <div className="border-b border-white/10 px-4 py-4">
          <div className="flex items-center gap-2.5">
            <div className="flex h-9 w-11 shrink-0 items-center justify-center rounded-xl bg-accent-green/20 px-1.5 text-white ring-1 ring-accent-mint/30">
              <TopmdEmblem className="h-4 w-auto" />
            </div>
            <div className="min-w-0">
              <div className="truncate text-[15px] font-semibold leading-tight text-sidebar-active-text">
                TopMD CRM
              </div>
              <div className="truncate text-[11px] text-sidebar-text/80">
                {user.organization_name}
              </div>
            </div>
          </div>
        </div>

        <nav className="flex-1 overflow-y-auto px-2.5 py-3">
          <ul className="space-y-0.5">
            {v1Items.map((item) => {
              const Icon = item.icon;
              const isActive = activeSection === item.id;
              const count = getBadgeCount(item.id);

              return (
                <li key={item.id}>
                  <button
                    type="button"
                    onClick={() => handleSelectNavSection(item.id)}
                    aria-current={isActive ? "page" : undefined}
                    className={cn(
                      "flex w-full items-center justify-between rounded-xl px-3 py-2 text-left text-[13.5px] transition-colors cursor-pointer",
                      isActive
                        ? "bg-sidebar-active font-medium text-sidebar-active-text ring-1 ring-accent-mint/20"
                        : "text-sidebar-text hover:bg-white/6 hover:text-sidebar-active-text",
                    )}
                  >
                    <span className="flex items-center gap-2.5 truncate">
                      <Icon className="h-4 w-4 shrink-0 opacity-85" />
                      <span className="truncate">{item.label}</span>
                    </span>
                    {count > 0 && (
                      <span
                        data-testid={`nav-badge-${item.id}`}
                        className="ml-2 inline-flex min-w-[20px] items-center justify-center rounded-full bg-danger px-1.5 py-0.5 font-mono text-[11px] font-semibold leading-none text-white tabular-nums"
                      >
                        {count}
                      </span>
                    )}
                  </button>
                </li>
              );
            })}
          </ul>

          <div className="mt-5 mb-1.5 px-3 text-[10px] font-semibold tracking-widest text-sidebar-text/60 uppercase">
            Следующий этап
          </div>
          <ul className="space-y-0.5">
            {v2Items.map((item) => {
              const Icon = item.icon;
              const isActive = activeSection === item.id;

              return (
                <li key={item.id}>
                  <button
                    type="button"
                    onClick={() => handleSelectNavSection(item.id)}
                    aria-current={isActive ? "page" : undefined}
                    className={cn(
                      "flex w-full items-center justify-between rounded-xl px-3 py-2 text-left text-[13.5px] transition-colors cursor-pointer",
                      isActive
                        ? "bg-sidebar-active font-medium text-sidebar-active-text ring-1 ring-accent-mint/20"
                        : "text-sidebar-text/80 hover:bg-white/6 hover:text-sidebar-active-text",
                    )}
                  >
                    <span className="flex items-center gap-2.5 truncate">
                      <Icon className="h-4 w-4 shrink-0 opacity-75" />
                      <span className="truncate">{item.label}</span>
                    </span>
                    <span className="rounded-full bg-white/10 px-2 py-0.5 font-mono text-[10px] font-medium text-accent-mint/90">
                      v2
                    </span>
                  </button>
                </li>
              );
            })}
          </ul>
        </nav>

        <div className="border-t border-white/10 px-3 py-3 text-[11px] text-sidebar-text/75">
          <div className="flex items-center justify-between">
            <span>Часовой пояс</span>
            <span className="font-mono text-[11px] font-medium text-accent-mint">Asia/Almaty</span>
          </div>
        </div>
      </aside>

      {/* Main Column */}
      <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
        {/* Top Header */}
        <header className="flex h-14 shrink-0 items-center justify-between gap-4 border-b border-default bg-surface px-5">
          {/* Section-scoped Search + Cross-section Jump */}
          <div ref={searchRef} className="relative w-full max-w-md">
            <Search className="pointer-events-none absolute top-2.5 left-3.5 h-4 w-4 text-muted" />
            <input
              type="search"
              value={searchQuery}
              onFocus={() => setSearchFocused(true)}
              onChange={(e) => {
                onSearchChange(e.target.value);
              }}
              onKeyDown={(e) => {
                if (
                  e.key === "Enter" &&
                  searchQuery.trim() &&
                  !DIRECT_SEARCH_SECTIONS.has(activeSection)
                ) {
                  const fallback = getRoleSearchSections(user.role)[0];
                  if (fallback) {
                    handleSelectNavSection(fallback);
                    setSearchFocused(false);
                  }
                } else if (e.key === "Escape") {
                  setSearchFocused(false);
                }
              }}
              placeholder={
                SECTION_SEARCH_PLACEHOLDERS[activeSection] ??
                "пациент, телефон, врач, заявка"
              }
              aria-label="Поиск в разделе"
              className="h-9 w-full rounded-full border border-default bg-page pr-8 pl-9 text-sm text-ink placeholder:text-muted/80 transition-colors focus:border-primary focus:bg-surface focus:outline-none focus:ring-2 focus:ring-primary/25"
            />
            {searchQuery && (
              <button
                type="button"
                onClick={() => onSearchChange("")}
                aria-label="Очистить поиск"
                className="absolute top-2 right-2.5 rounded-full p-0.5 text-muted hover:bg-surface-subtle hover:text-ink cursor-pointer"
              >
                <X className="h-3.5 w-3.5" />
              </button>
            )}

            {searchFocused && searchQuery.trim() !== "" && (
              <div
                data-testid="search-section-switcher"
                className="absolute top-11 left-0 z-40 w-full rounded-2xl border border-primary/20 bg-surface p-2.5 shadow-md"
              >
                <div className="mb-1.5 px-1.5 text-[11px] font-semibold tracking-widest text-muted uppercase">
                  {DIRECT_SEARCH_SECTIONS.has(activeSection)
                    ? "Искать этот запрос в другом разделе"
                    : "Выберите раздел для поиска"}
                </div>
                <div className="flex flex-wrap gap-1.5">
                  {getRoleSearchSections(user.role)
                    .filter((secId) => secId !== activeSection)
                    .map((secId) => {
                      const cfg = NAV_ITEMS.find((n) => n.id === secId);
                      if (!cfg) return null;
                      const Icon = cfg.icon;
                      return (
                        <button
                          key={secId}
                          type="button"
                          onClick={() => {
                            handleSelectNavSection(secId);
                            setSearchFocused(false);
                          }}
                          className="inline-flex items-center gap-1.5 rounded-full border border-primary/20 bg-surface-subtle px-3 py-1 text-xs font-medium text-ink transition-colors hover:border-primary hover:bg-primary-soft cursor-pointer"
                        >
                          <Icon className="h-3.5 w-3.5 text-primary" />
                          <span>{cfg.label}</span>
                        </button>
                      );
                    })}
                </div>
              </div>
            )}
          </div>

          {/* Right Controls */}
          <div className="flex shrink-0 items-center gap-3">
            {isDemoSource && (
              <Badge
                variant="warning"
                className="border border-accent-gold/40 px-2.5 py-1 text-xs font-medium"
              >
                Демо-данные
              </Badge>
            )}

            {user.pii_masked && (
              <Badge
                variant="default"
                className="gap-1 border border-primary/20 px-2.5 py-1 text-xs font-medium"
              >
                <Shield className="h-3 w-3" />
                PII Masking
              </Badge>
            )}

            {/* Notifications Bell */}
            <div className="relative" ref={notifRef}>
              <button
                type="button"
                data-testid="notifications-bell"
                onClick={() => setNotifOpen((prev) => !prev)}
                aria-label="Уведомления"
                className="relative flex h-9 w-9 items-center justify-center rounded-full border border-primary/20 bg-surface text-body transition-colors hover:bg-surface-subtle cursor-pointer"
              >
                <Bell className="h-4 w-4" />
                {totalNotifications > 0 && (
                  <span
                    data-testid="notifications-bell-badge"
                    className="absolute -top-1 -right-1 flex h-4 min-w-[16px] items-center justify-center rounded-full bg-danger px-1 font-mono text-[10px] font-semibold text-white tabular-nums"
                  >
                    {totalNotifications}
                  </span>
                )}
              </button>

              {notifOpen && (
                <div
                  data-testid="notifications-popover"
                  className="absolute right-0 z-40 mt-2 w-72 rounded-2xl border border-primary/20 bg-surface p-3 shadow-lg"
                >
                  <div className="mb-2 flex items-center justify-between gap-2 border-b border-divider pb-2">
                    <span className="text-[11px] font-semibold tracking-widest text-ink uppercase">
                      {isSupport ? "Системные уведомления" : "Уведомления"}
                    </span>
                    {totalNotifications > 0 ? (
                      <button
                        type="button"
                        onClick={() => onMarkAllRead?.()}
                        className="inline-flex items-center gap-1 text-[11px] font-medium text-primary hover:underline cursor-pointer"
                      >
                        <CheckCheck className="h-3 w-3" />
                        Прочитать все
                      </button>
                    ) : (
                      <span className="font-mono text-[11px] text-muted tabular-nums">
                        Всего: 0
                      </span>
                    )}
                  </div>
                  {totalNotifications === 0 ? (
                    <div className="py-3 text-center text-xs text-muted">
                      <div>
                        {isSupport
                          ? "Системных уведомлений нет"
                          : "Новых уведомлений нет"}
                      </div>
                      {isSupport && (
                        <div className="mt-1 text-[11px] text-muted/80">
                          Клиентские заявки и сообщения скрыты для роли поддержки
                        </div>
                      )}
                    </div>
                  ) : (
                    <div className="space-y-1.5">
                      {unreadSystemNotifications.map((item) => (
                        <button
                          key={item.id}
                          type="button"
                          data-testid="system-notification-item"
                          onClick={() => onMarkSystemRead?.(item.id)}
                          title="Отметить как прочитанное"
                          className="flex w-full items-start gap-2 rounded-xl border border-danger-border-strong bg-danger-subtle px-2.5 py-2 text-left text-xs transition-colors hover:bg-danger-hover cursor-pointer"
                        >
                          <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-danger-strong" />
                          <div className="min-w-0 flex-1">
                            <div className="font-medium text-danger-strong">
                              {item.title}
                            </div>
                            {item.detail && (
                              <div className="mt-0.5 text-[11px] text-muted">
                                {item.detail}
                              </div>
                            )}
                          </div>
                        </button>
                      ))}
                      {!isSupport && unreadNewLeads > 0 && (
                        <button
                          type="button"
                          onClick={() => {
                            onMarkCategoryRead?.("newLeads");
                            onSelectSection("leads");
                            setNotifOpen(false);
                          }}
                          className="flex w-full items-center justify-between rounded-xl bg-page px-2.5 py-2 text-left text-xs hover:bg-surface-subtle cursor-pointer"
                        >
                          <span className="flex items-center gap-2 text-ink">
                            <span
                              aria-hidden="true"
                              className="h-1.5 w-1.5 shrink-0 rounded-full bg-accent-green"
                            />
                            Новые заявки
                          </span>
                          <span className="rounded-full bg-danger px-2 py-0.5 font-mono text-[11px] font-semibold text-white tabular-nums">
                            {unreadNewLeads}
                          </span>
                        </button>
                      )}
                      {!isSupport && unreadDialogs > 0 && (
                        <button
                          type="button"
                          onClick={() => {
                            onMarkCategoryRead?.("needOperatorDialogs");
                            onSelectSection("dialogs");
                            setNotifOpen(false);
                          }}
                          className="flex w-full items-center justify-between rounded-xl bg-page px-2.5 py-2 text-left text-xs hover:bg-surface-subtle cursor-pointer"
                        >
                          <span className="flex items-center gap-2 text-ink">
                            <span
                              aria-hidden="true"
                              className="h-1.5 w-1.5 shrink-0 rounded-full bg-accent-green"
                            />
                            Диалоги: нужен оператор
                          </span>
                          <span className="rounded-full bg-danger px-2 py-0.5 font-mono text-[11px] font-semibold text-white tabular-nums">
                            {unreadDialogs}
                          </span>
                        </button>
                      )}
                      {!isSupport && unreadOverdueTasks > 0 && (
                        <button
                          type="button"
                          onClick={() => {
                            onMarkCategoryRead?.("overdueTasks");
                            onSelectSection("tasks");
                            setNotifOpen(false);
                          }}
                          className="flex w-full items-center justify-between rounded-xl bg-page px-2.5 py-2 text-left text-xs hover:bg-surface-subtle cursor-pointer"
                        >
                          <span className="flex items-center gap-2 text-ink">
                            <span
                              aria-hidden="true"
                              className="h-1.5 w-1.5 shrink-0 rounded-full bg-accent-green"
                            />
                            Просроченные задачи
                          </span>
                          <span className="rounded-full bg-danger px-2 py-0.5 font-mono text-[11px] font-semibold text-white tabular-nums">
                            {unreadOverdueTasks}
                          </span>
                        </button>
                      )}
                    </div>
                  )}
                </div>
              )}
            </div>

            <div className="h-6 w-px bg-divider" />

            {/* User Profile Menu + Logout */}
            <div className="flex items-center gap-2">
              <div className="relative" ref={profileRef}>
                <button
                  type="button"
                  data-testid="profile-menu-trigger"
                  aria-label="Меню профиля"
                  aria-expanded={profileOpen}
                  onClick={() => setProfileOpen((prev) => !prev)}
                  className="flex items-center gap-2 rounded-full py-1 pr-2.5 pl-1 transition-colors hover:bg-surface-subtle cursor-pointer"
                >
                  <div className="flex h-8 w-8 items-center justify-center rounded-full bg-sidebar text-xs font-semibold text-white">
                    {getInitials(user.full_name)}
                  </div>
                  <div className="hidden text-left leading-tight sm:block">
                    <div className="max-w-[160px] truncate text-xs font-semibold text-ink">
                      {user.full_name}
                    </div>
                    <div className="text-[11px] text-muted">
                      {formatRoleLabel(user.role)}
                    </div>
                  </div>
                  <ChevronDown className="h-3.5 w-3.5 text-muted" />
                </button>

                {profileOpen && (
                  <div
                    data-testid="profile-menu-popover"
                    className="absolute right-0 z-40 mt-2 w-64 rounded-2xl border border-primary/20 bg-surface p-2 shadow-lg"
                  >
                    <div className="border-b border-divider px-2.5 py-2">
                      <div className="truncate text-xs font-semibold text-ink">
                        {user.full_name}
                      </div>
                      <div className="truncate font-mono text-[11px] text-muted">
                        {user.email}
                      </div>
                      <div className="mt-1 text-[11px] text-muted">
                        {user.organization_name} · {formatRoleLabel(user.role)}
                      </div>
                    </div>
                    <div className="mt-1.5 space-y-1">
                      <button
                        type="button"
                        data-testid="profile-change-password-btn"
                        onClick={() => {
                          setProfileOpen(false);
                          onOpenChangePassword?.();
                        }}
                        className="flex w-full items-center gap-2 rounded-xl px-2.5 py-2 text-left text-xs font-medium text-ink transition-colors hover:bg-surface-subtle cursor-pointer"
                      >
                        <KeyRound className="h-3.5 w-3.5 text-primary" />
                        Сменить пароль
                      </button>
                      {user.role === "clinic_admin" && (
                        <button
                          type="button"
                          onClick={() => {
                            setProfileOpen(false);
                            handleSelectNavSection("staff");
                          }}
                          className="flex w-full items-center gap-2 rounded-xl px-2.5 py-2 text-left text-xs font-medium text-ink transition-colors hover:bg-surface-subtle cursor-pointer"
                        >
                          <UserCog className="h-3.5 w-3.5 text-primary" />
                          Сотрудники клиники
                        </button>
                      )}
                    </div>
                  </div>
                )}
              </div>

              <Button
                variant="outline"
                size="sm"
                onClick={onLogout}
                title="Выйти из аккаунта"
                aria-label="Выйти"
              >
                <LogOut className="h-3.5 w-3.5" />
                <span className="hidden md:inline">Выйти</span>
              </Button>
            </div>
          </div>
        </header>

        {user.must_change_password && (
          <div
            data-testid="temp-password-banner"
            className="flex flex-wrap items-center justify-between gap-2 border-b border-warning-border bg-warning-bg px-5 py-2 text-xs text-warning-strong"
          >
            <span className="flex items-center gap-2">
              <KeyRound className="h-3.5 w-3.5 shrink-0" />
              Вы вошли по временному паролю — задайте собственный пароль для
              безопасности аккаунта.
            </span>
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => onOpenChangePassword?.()}
            >
              Сменить пароль
            </Button>
          </div>
        )}

        {/* Page Content */}
        <main className="flex min-h-0 flex-1 flex-col overflow-hidden">
          {children}
        </main>
      </div>
    </div>
  );
}
