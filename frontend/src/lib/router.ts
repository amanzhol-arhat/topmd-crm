import { useCallback, useEffect, useState } from "react";
import type { NavSectionId } from "@/types/crm";

export type AppRoute = "/login" | `/${NavSectionId}`;

const SECTION_SET = new Set<string>([
  "leads",
  "dialogs",
  "contacts",
  "projects",
  "tasks",
  "analytics",
  "automation",
  "documents",
  "kb",
]);

export function parseRoute(pathname: string): {
  isLogin: boolean;
  section: NavSectionId;
} {
  const normalized = pathname.replace(/\/+$/, "") || "/";
  if (normalized === "/login") {
    return { isLogin: true, section: "leads" };
  }
  const segment = normalized.replace(/^\//, "").split("/")[0];
  if (SECTION_SET.has(segment)) {
    return { isLogin: false, section: segment as NavSectionId };
  }
  return { isLogin: false, section: "leads" };
}

export function useAppRouter() {
  const [pathname, setPathname] = useState<string>(
    () => window.location.pathname || "/leads",
  );

  useEffect(() => {
    const onPopState = () => {
      setPathname(window.location.pathname || "/leads");
    };
    window.addEventListener("popstate", onPopState);
    return () => window.removeEventListener("popstate", onPopState);
  }, []);

  const navigate = useCallback((to: AppRoute, options?: { replace?: boolean }) => {
    if (window.location.pathname === to) {
      setPathname(to);
      return;
    }
    if (options?.replace) {
      window.history.replaceState(null, "", to);
    } else {
      window.history.pushState(null, "", to);
    }
    setPathname(to);
  }, []);

  const parsed = parseRoute(pathname);
  return {
    pathname,
    isLogin: parsed.isLogin,
    section: parsed.section,
    navigate,
  };
}
