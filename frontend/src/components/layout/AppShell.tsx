import {
  AlertTriangle,
  BarChart3,
  Bell,
  BookOpen,
  CheckSquare,
  FileText,
  FolderKanban,
  Inbox,
  LogOut,
  MessageSquare,
  Search,
  Shield,
  Sparkles,
  Users,
  X,
} from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { formatRoleLabel, getInitials } from "@/lib/format";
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
}

export const NAV_ITEMS: readonly NavItemConfig[] = [
  { id: "leads", label: "Заявки", phase: "v1", icon: Inbox },
  { id: "dialogs", label: "Диалоги", phase: "v1", icon: MessageSquare },
  { id: "contacts", label: "Контакты", phase: "v1", icon: Users },
  { id: "projects", label: "Проекты", phase: "v1", icon: FolderKanban },
  { id: "tasks", label: "Задачи", phase: "v1", icon: CheckSquare },
  { id: "analytics", label: "Аналитика", phase: "v1", icon: BarChart3 },
  { id: "automation", label: "Автоматизация", phase: "v2", icon: Sparkles },
  { id: "documents", label: "Документы", phase: "v2", icon: FileText },
  { id: "kb", label: "База знаний", phase: "v2", icon: BookOpen },
] as const;

interface AppShellProps {
  user: UserProfile;
  activeSection: NavSectionId;
  onSelectSection: (section: NavSectionId) => void;
  badges: NavBadges;
  systemNotifications?: SystemNotification[];
  searchQuery: string;
  onSearchChange: (value: string) => void;
  isDemoSource: boolean;
  onLogout: () => void;
  children: ReactNode;
}

export function AppShell({
  user,
  activeSection,
  onSelectSection,
  badges,
  systemNotifications = [],
  searchQuery,
  onSearchChange,
  isDemoSource,
  onLogout,
  children,
}: AppShellProps) {
  const [notifOpen, setNotifOpen] = useState(false);
  const notifRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!notifOpen) return;
    const handleOutside = (e: MouseEvent) => {
      if (notifRef.current && !notifRef.current.contains(e.target as Node)) {
        setNotifOpen(false);
      }
    };
    document.addEventListener("mousedown", handleOutside);
    return () => document.removeEventListener("mousedown", handleOutside);
  }, [notifOpen]);

  const v1Items = NAV_ITEMS.filter((item) => item.phase === "v1");
  const v2Items = NAV_ITEMS.filter((item) => item.phase === "v2");

  const getBadgeCount = (id: NavSectionId): number => {
    switch (id) {
      case "leads":
        return badges.newLeads;
      case "dialogs":
        return badges.needOperatorDialogs;
      case "tasks":
        return badges.overdueTasks;
      default:
        return 0;
    }
  };

  const isSupport = user.role === "topmd_support";
  const clinicNotificationsCount = isSupport
    ? 0
    : badges.newLeads + badges.needOperatorDialogs + badges.overdueTasks;
  const totalNotifications =
    systemNotifications.length + clinicNotificationsCount;

  return (
    <div className="flex h-screen overflow-hidden bg-[#EEF2F6] text-[#1B2733]">
      {/* Left Sidebar (#0E2A3E) */}
      <aside
        aria-label="Основная навигация"
        className="flex w-[228px] shrink-0 flex-col bg-[#0E2A3E] text-[#C9D6E2]"
      >
        <div className="border-b border-white/10 px-4 py-4">
          <div className="flex items-center gap-2.5">
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-[#1769C2] text-xs font-bold text-white">
              TM
            </div>
            <div className="min-w-0">
              <div className="truncate text-[15px] font-semibold leading-tight text-white">
                TopMD CRM
              </div>
              <div className="truncate text-[11px] text-[#C9D6E2]/75">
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
                    onClick={() => onSelectSection(item.id)}
                    aria-current={isActive ? "page" : undefined}
                    className={cn(
                      "flex w-full items-center justify-between rounded-md px-3 py-2 text-left text-[13.5px] transition-colors cursor-pointer",
                      isActive
                        ? "bg-[#1B4361] font-medium text-white"
                        : "text-[#C9D6E2] hover:bg-white/6 hover:text-white",
                    )}
                  >
                    <span className="flex items-center gap-2.5 truncate">
                      <Icon className="h-4 w-4 shrink-0 opacity-85" />
                      <span className="truncate">{item.label}</span>
                    </span>
                    {count > 0 && (
                      <span
                        data-testid={`nav-badge-${item.id}`}
                        className="ml-2 inline-flex min-w-[20px] items-center justify-center rounded-full bg-[#D93636] px-1.5 py-0.5 text-[11px] font-semibold leading-none text-white"
                      >
                        {count}
                      </span>
                    )}
                  </button>
                </li>
              );
            })}
          </ul>

          <div className="mt-5 mb-1.5 px-3 text-[10px] font-semibold tracking-wider text-[#C9D6E2]/55 uppercase">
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
                    onClick={() => onSelectSection(item.id)}
                    aria-current={isActive ? "page" : undefined}
                    className={cn(
                      "flex w-full items-center justify-between rounded-md px-3 py-2 text-left text-[13.5px] transition-colors cursor-pointer",
                      isActive
                        ? "bg-[#1B4361] font-medium text-white"
                        : "text-[#C9D6E2]/80 hover:bg-white/6 hover:text-white",
                    )}
                  >
                    <span className="flex items-center gap-2.5 truncate">
                      <Icon className="h-4 w-4 shrink-0 opacity-75" />
                      <span className="truncate">{item.label}</span>
                    </span>
                    <span className="rounded bg-white/10 px-1.5 py-0.5 text-[10px] font-medium text-[#C9D6E2]/80">
                      v2
                    </span>
                  </button>
                </li>
              );
            })}
          </ul>
        </nav>

        <div className="border-t border-white/10 px-3 py-3 text-[11px] text-[#C9D6E2]/70">
          <div className="flex items-center justify-between">
            <span>Часовой пояс</span>
            <span className="font-medium text-[#C9D6E2]">Asia/Almaty</span>
          </div>
        </div>
      </aside>

      {/* Main Column */}
      <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
        {/* Top Header */}
        <header className="flex h-14 shrink-0 items-center justify-between gap-4 border-b border-[#DCE3EA] bg-white px-5">
          {/* Global Search */}
          <div className="relative w-full max-w-md">
            <Search className="pointer-events-none absolute top-2.5 left-3 h-4 w-4 text-[#5A6876]" />
            <input
              type="search"
              value={searchQuery}
              onChange={(e) => {
                onSearchChange(e.target.value);
                if (activeSection !== "leads" && e.target.value.trim()) {
                  onSelectSection("leads");
                }
              }}
              placeholder="пациент, телефон, врач, заявка"
              aria-label="Глобальный поиск"
              className="h-9 w-full rounded-md border border-[#DCE3EA] bg-[#F8FAFC] pr-8 pl-9 text-sm text-[#1B2733] placeholder:text-[#5A6876]/80 transition-colors focus:border-[#1769C2] focus:bg-white focus:outline-none focus:ring-2 focus:ring-[#1769C2]/25"
            />
            {searchQuery && (
              <button
                type="button"
                onClick={() => onSearchChange("")}
                aria-label="Очистить поиск"
                className="absolute top-2 right-2 rounded p-0.5 text-[#5A6876] hover:bg-[#EEF2F6] hover:text-[#1B2733] cursor-pointer"
              >
                <X className="h-3.5 w-3.5" />
              </button>
            )}
          </div>

          {/* Right Controls */}
          <div className="flex shrink-0 items-center gap-3">
            {isDemoSource && (
              <Badge
                variant="warning"
                className="border border-[#F59E0B]/30 px-2.5 py-1 text-xs font-medium"
              >
                Демо-данные
              </Badge>
            )}

            {user.pii_masked && (
              <Badge
                variant="default"
                className="gap-1 px-2.5 py-1 text-xs font-medium"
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
                className="relative flex h-9 w-9 items-center justify-center rounded-md border border-[#DCE3EA] bg-white text-[#33414E] transition-colors hover:bg-[#EEF2F6] cursor-pointer"
              >
                <Bell className="h-4 w-4" />
                {totalNotifications > 0 && (
                  <span
                    data-testid="notifications-bell-badge"
                    className="absolute -top-1 -right-1 flex h-4 min-w-[16px] items-center justify-center rounded-full bg-[#D93636] px-1 text-[10px] font-semibold text-white"
                  >
                    {totalNotifications}
                  </span>
                )}
              </button>

              {notifOpen && (
                <div
                  data-testid="notifications-popover"
                  className="absolute right-0 z-40 mt-2 w-72 rounded-lg border border-[#DCE3EA] bg-white p-3 shadow-lg"
                >
                  <div className="mb-2 flex items-center justify-between border-b border-[#E6EBF0] pb-2">
                    <span className="text-xs font-semibold text-[#1B2733]">
                      {isSupport ? "Системные уведомления" : "Уведомления"}
                    </span>
                    <span className="text-[11px] text-[#5A6876]">
                      Всего: {totalNotifications}
                    </span>
                  </div>
                  {totalNotifications === 0 ? (
                    <div className="py-3 text-center text-xs text-[#5A6876]">
                      <div>
                        {isSupport
                          ? "Системных уведомлений нет"
                          : "Срочных уведомлений нет"}
                      </div>
                      {isSupport && (
                        <div className="mt-1 text-[11px] text-[#5A6876]/80">
                          Клиентские заявки и сообщения скрыты для роли поддержки
                        </div>
                      )}
                    </div>
                  ) : (
                    <div className="space-y-1.5">
                      {systemNotifications.map((item) => (
                        <div
                          key={item.id}
                          data-testid="system-notification-item"
                          className="flex items-start gap-2 rounded-md border border-[#F5C2C2] bg-[#FEECEC] px-2.5 py-2 text-left text-xs"
                        >
                          <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-[#B42323]" />
                          <div className="min-w-0 flex-1">
                            <div className="font-medium text-[#B42323]">
                              {item.title}
                            </div>
                            {item.detail && (
                              <div className="mt-0.5 text-[11px] text-[#5A6876]">
                                {item.detail}
                              </div>
                            )}
                          </div>
                        </div>
                      ))}
                      {!isSupport && badges.newLeads > 0 && (
                        <button
                          type="button"
                          onClick={() => {
                            onSelectSection("leads");
                            setNotifOpen(false);
                          }}
                          className="flex w-full items-center justify-between rounded-md bg-[#F8FAFC] px-2.5 py-2 text-left text-xs hover:bg-[#EEF2F6] cursor-pointer"
                        >
                          <span className="text-[#1B2733]">Новые заявки</span>
                          <span className="rounded-full bg-[#D93636] px-2 py-0.5 text-[11px] font-semibold text-white">
                            {badges.newLeads}
                          </span>
                        </button>
                      )}
                      {!isSupport && badges.needOperatorDialogs > 0 && (
                        <button
                          type="button"
                          onClick={() => {
                            onSelectSection("dialogs");
                            setNotifOpen(false);
                          }}
                          className="flex w-full items-center justify-between rounded-md bg-[#F8FAFC] px-2.5 py-2 text-left text-xs hover:bg-[#EEF2F6] cursor-pointer"
                        >
                          <span className="text-[#1B2733]">
                            Диалоги: нужен оператор
                          </span>
                          <span className="rounded-full bg-[#D93636] px-2 py-0.5 text-[11px] font-semibold text-white">
                            {badges.needOperatorDialogs}
                          </span>
                        </button>
                      )}
                      {!isSupport && badges.overdueTasks > 0 && (
                        <button
                          type="button"
                          onClick={() => {
                            onSelectSection("tasks");
                            setNotifOpen(false);
                          }}
                          className="flex w-full items-center justify-between rounded-md bg-[#F8FAFC] px-2.5 py-2 text-left text-xs hover:bg-[#EEF2F6] cursor-pointer"
                        >
                          <span className="text-[#1B2733]">
                            Просроченные задачи
                          </span>
                          <span className="rounded-full bg-[#D93636] px-2 py-0.5 text-[11px] font-semibold text-white">
                            {badges.overdueTasks}
                          </span>
                        </button>
                      )}
                    </div>
                  )}
                </div>
              )}
            </div>

            <div className="h-6 w-px bg-[#E6EBF0]" />

            {/* User Profile + Logout */}
            <div className="flex items-center gap-2.5">
              <div className="flex h-8 w-8 items-center justify-center rounded-full bg-[#0E2A3E] text-xs font-semibold text-white">
                {getInitials(user.full_name)}
              </div>
              <div className="hidden text-left leading-tight sm:block">
                <div className="max-w-[160px] truncate text-xs font-semibold text-[#1B2733]">
                  {user.full_name}
                </div>
                <div className="text-[11px] text-[#5A6876]">
                  {formatRoleLabel(user.role)}
                </div>
              </div>
              <Button
                variant="outline"
                size="sm"
                onClick={onLogout}
                title="Выйти из аккаунта"
                aria-label="Выйти"
                className="ml-1"
              >
                <LogOut className="h-3.5 w-3.5" />
                <span className="hidden md:inline">Выйти</span>
              </Button>
            </div>
          </div>
        </header>

        {/* Page Content */}
        <main className="flex min-h-0 flex-1 flex-col overflow-hidden">
          {children}
        </main>
      </div>
    </div>
  );
}
