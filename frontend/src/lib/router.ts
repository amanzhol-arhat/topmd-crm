import { useMemo, useSyncExternalStore } from "react";
import type { NavSectionId } from "@/types/crm";

/**
 * Minimal history-API router (no third-party dependency).
 *
 * The location is a single shared store, so any component may call
 * `useAppRouter()` and every instance sees the same path/query: `navigate()`
 * notifies all subscribers, and the browser back/forward buttons arrive via
 * `popstate`.
 *
 * Paths are `/<section>/<param>/<param>...?query`, e.g. `/leads/L-1041?view=list`.
 * Nested segments (`params`) let sections add their own detail routes
 * (`/contacts/:id`, `/tasks/:id`) without touching the router.
 */

const SECTION_SET = new Set<string>([
  "leads",
  "dialogs",
  "contacts",
  "projects",
  "tasks",
  "analytics",
  "staff",
  "automation",
  "documents",
  "kb",
]);

export interface ParsedRoute {
  isLogin: boolean;
  section: NavSectionId;
  /** Decoded path segments after the section: `/leads/L-1041` → `["L-1041"]`. */
  params: string[];
}

function safeDecode(segment: string): string {
  try {
    return decodeURIComponent(segment);
  } catch {
    return segment;
  }
}

export function parseRoute(pathname: string): ParsedRoute {
  const normalized = pathname.replace(/\/+$/, "") || "/";
  if (normalized === "/login") {
    return { isLogin: true, section: "leads", params: [] };
  }
  const [segment = "", ...rest] = normalized
    .replace(/^\//, "")
    .split("/")
    .filter(Boolean);
  if (SECTION_SET.has(segment)) {
    return {
      isLogin: false,
      section: segment as NavSectionId,
      params: rest.map(safeDecode),
    };
  }
  return { isLogin: false, section: "leads", params: [] };
}

/** Builds `/section/param...?query`, skipping empty query values. */
export function buildPath(
  segments: readonly string[],
  query?: Record<string, string | null | undefined>,
): string {
  const path = "/" + segments.filter(Boolean).map(encodeURIComponent).join("/");
  const qs = new URLSearchParams();
  for (const [key, value] of Object.entries(query ?? {})) {
    if (value) qs.set(key, value);
  }
  const search = qs.toString();
  return search ? `${path}?${search}` : path;
}

/** A same-origin in-app path that is safe to redirect to after login. */
export function isSafeInternalPath(path: string | null | undefined): path is string {
  return (
    typeof path === "string" &&
    path.startsWith("/") &&
    !path.startsWith("//") &&
    !path.startsWith("/\\") &&
    !path.startsWith("/login") &&
    !path.startsWith("/set-password")
  );
}

const listeners = new Set<() => void>();

function currentLocation(): string {
  return `${window.location.pathname || "/"}${window.location.search}`;
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  window.addEventListener("popstate", listener);
  return () => {
    listeners.delete(listener);
    window.removeEventListener("popstate", listener);
  };
}

export interface NavigateOptions {
  /** Replace the current history entry instead of pushing a new one. */
  replace?: boolean;
}

export function navigate(to: string, options?: NavigateOptions): void {
  if (currentLocation() === to) return;
  if (options?.replace) {
    window.history.replaceState(null, "", to);
  } else {
    window.history.pushState(null, "", to);
  }
  for (const listener of [...listeners]) listener();
}

export function useAppRouter() {
  const location = useSyncExternalStore(subscribe, currentLocation, currentLocation);

  const { pathname, search } = useMemo(() => {
    const idx = location.indexOf("?");
    return idx === -1
      ? { pathname: location, search: "" }
      : { pathname: location.slice(0, idx), search: location.slice(idx) };
  }, [location]);

  const parsed = useMemo(() => parseRoute(pathname), [pathname]);
  const isSetPassword = useMemo(
    () => (pathname.replace(/\/+$/, "") || "/") === "/set-password",
    [pathname],
  );
  const query = useMemo(() => new URLSearchParams(search), [search]);

  return {
    pathname,
    search,
    query,
    isLogin: parsed.isLogin,
    isSetPassword,
    section: parsed.section,
    params: parsed.params,
    navigate,
  };
}
