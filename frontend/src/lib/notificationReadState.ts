import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type {
  NavBadges,
  NavSectionId,
  SystemNotification,
} from "@/types/crm";

export type NotificationCategory =
  | "newLeads"
  | "needOperatorDialogs"
  | "overdueTasks";

export interface NotificationReadState {
  newLeads: number;
  needOperatorDialogs: number;
  overdueTasks: number;
  readSystemIds: string[];
}

const EMPTY_READ_STATE: NotificationReadState = {
  newLeads: 0,
  needOperatorDialogs: 0,
  overdueTasks: 0,
  readSystemIds: [],
};

function readStorageKey(userId: string): string {
  return `topmd_notif_read:${userId}`;
}

function getBrowserStorage(): Storage | null {
  try {
    const s = window.localStorage;
    if (
      s &&
      typeof s.getItem === "function" &&
      typeof s.setItem === "function"
    ) {
      return s;
    }
  } catch {
    // Restricted storage mode.
  }
  return null;
}

function loadNotificationReadState(userId: string | null): NotificationReadState {
  if (!userId) return EMPTY_READ_STATE;
  try {
    const storage = getBrowserStorage();
    if (!storage) return EMPTY_READ_STATE;
    const raw = storage.getItem(readStorageKey(userId));
    if (!raw) return EMPTY_READ_STATE;
    const parsed = JSON.parse(raw) as Partial<NotificationReadState>;
    return {
      newLeads:
        typeof parsed.newLeads === "number" && parsed.newLeads >= 0
          ? parsed.newLeads
          : 0,
      needOperatorDialogs:
        typeof parsed.needOperatorDialogs === "number" &&
        parsed.needOperatorDialogs >= 0
          ? parsed.needOperatorDialogs
          : 0,
      overdueTasks:
        typeof parsed.overdueTasks === "number" && parsed.overdueTasks >= 0
          ? parsed.overdueTasks
          : 0,
      readSystemIds: Array.isArray(parsed.readSystemIds)
        ? parsed.readSystemIds.filter((v): v is string => typeof v === "string")
        : [],
    };
  } catch {
    return EMPTY_READ_STATE;
  }
}

function saveNotificationReadState(
  userId: string | null,
  state: NotificationReadState,
): void {
  if (!userId) return;
  try {
    const storage = getBrowserStorage();
    storage?.setItem(readStorageKey(userId), JSON.stringify(state));
  } catch {
    // Ignore storage quota or restricted mode errors.
  }
}

export function sectionToCategory(
  section: NavSectionId,
): NotificationCategory | null {
  switch (section) {
    case "leads":
      return "newLeads";
    case "dialogs":
      return "needOperatorDialogs";
    case "tasks":
      return "overdueTasks";
    default:
      return null;
  }
}

interface UseNotificationReadStateParams {
  userId: string | null;
  isSupport: boolean;
  badges: NavBadges;
  badgesLoaded: boolean;
  systemNotifications: SystemNotification[];
}

export function useNotificationReadState({
  userId,
  isSupport,
  badges,
  badgesLoaded,
  systemNotifications,
}: UseNotificationReadStateParams) {
  const [readState, setReadState] = useState<NotificationReadState>(() =>
    loadNotificationReadState(userId),
  );
  // Remember categories acknowledged while initial badge counts are still loading.
  const pendingAckRef = useRef<Set<NotificationCategory>>(new Set());

  useEffect(() => {
    pendingAckRef.current.clear();
    setReadState(loadNotificationReadState(userId));
  }, [userId]);

  useEffect(() => {
    if (!userId || !badgesLoaded) return;
    setReadState((prev) => {
      const activeSysIds = new Set(systemNotifications.map((s) => s.id));
      const pending = pendingAckRef.current;

      const ackedNewLeads = pending.has("newLeads")
        ? badges.newLeads
        : Math.min(prev.newLeads, badges.newLeads);
      const ackedDialogs = pending.has("needOperatorDialogs")
        ? badges.needOperatorDialogs
        : Math.min(prev.needOperatorDialogs, badges.needOperatorDialogs);
      const ackedTasks = pending.has("overdueTasks")
        ? badges.overdueTasks
        : Math.min(prev.overdueTasks, badges.overdueTasks);
      const nextSysIds = prev.readSystemIds.filter((id) =>
        activeSysIds.has(id),
      );

      pending.clear();

      if (
        ackedNewLeads === prev.newLeads &&
        ackedDialogs === prev.needOperatorDialogs &&
        ackedTasks === prev.overdueTasks &&
        nextSysIds.length === prev.readSystemIds.length
      ) {
        return prev;
      }
      const next: NotificationReadState = {
        newLeads: ackedNewLeads,
        needOperatorDialogs: ackedDialogs,
        overdueTasks: ackedTasks,
        readSystemIds: nextSysIds,
      };
      saveNotificationReadState(userId, next);
      return next;
    });
  }, [
    userId,
    badgesLoaded,
    badges.newLeads,
    badges.needOperatorDialogs,
    badges.overdueTasks,
    systemNotifications,
  ]);

  const markCategoryRead = useCallback(
    (key: NotificationCategory) => {
      if (!userId || isSupport) return;
      if (!badgesLoaded) {
        pendingAckRef.current.add(key);
      }
      setReadState((prev) => {
        const nextVal = Math.max(prev[key], badges[key]);
        if (nextVal === prev[key]) return prev;
        const next: NotificationReadState = {
          ...prev,
          [key]: nextVal,
        };
        saveNotificationReadState(userId, next);
        return next;
      });
    },
    [userId, isSupport, badgesLoaded, badges],
  );

  const markSectionRead = useCallback(
    (section: NavSectionId) => {
      const cat = sectionToCategory(section);
      if (cat) {
        markCategoryRead(cat);
      }
    },
    [markCategoryRead],
  );

  const markSystemNotificationRead = useCallback(
    (id: string) => {
      if (!userId) return;
      setReadState((prev) => {
        if (prev.readSystemIds.includes(id)) return prev;
        const next: NotificationReadState = {
          ...prev,
          readSystemIds: [...prev.readSystemIds, id],
        };
        saveNotificationReadState(userId, next);
        return next;
      });
    },
    [userId],
  );

  const markAllNotificationsRead = useCallback(() => {
    if (!userId) return;
    if (!badgesLoaded && !isSupport) {
      pendingAckRef.current.add("newLeads");
      pendingAckRef.current.add("needOperatorDialogs");
      pendingAckRef.current.add("overdueTasks");
    }
    setReadState((prev) => {
      const next: NotificationReadState = {
        newLeads: isSupport ? prev.newLeads : Math.max(prev.newLeads, badges.newLeads),
        needOperatorDialogs: isSupport
          ? prev.needOperatorDialogs
          : Math.max(prev.needOperatorDialogs, badges.needOperatorDialogs),
        overdueTasks: isSupport
          ? prev.overdueTasks
          : Math.max(prev.overdueTasks, badges.overdueTasks),
        readSystemIds: Array.from(
          new Set([
            ...prev.readSystemIds,
            ...systemNotifications.map((s) => s.id),
          ]),
        ),
      };
      saveNotificationReadState(userId, next);
      return next;
    });
  }, [userId, isSupport, badgesLoaded, badges, systemNotifications]);

  const unreadBadges = useMemo<NavBadges>(
    () => ({
      newLeads: isSupport ? 0 : Math.max(0, badges.newLeads - readState.newLeads),
      needOperatorDialogs: isSupport
        ? 0
        : Math.max(0, badges.needOperatorDialogs - readState.needOperatorDialogs),
      overdueTasks: isSupport
        ? 0
        : Math.max(0, badges.overdueTasks - readState.overdueTasks),
    }),
    [isSupport, badges, readState],
  );

  const unreadSystemNotifications = useMemo(() => {
    const readSet = new Set(readState.readSystemIds);
    return systemNotifications.filter((item) => !readSet.has(item.id));
  }, [systemNotifications, readState.readSystemIds]);

  return {
    unreadBadges,
    unreadSystemNotifications,
    markCategoryRead,
    markSectionRead,
    markSystemNotificationRead,
    markAllNotificationsRead,
  };
}
