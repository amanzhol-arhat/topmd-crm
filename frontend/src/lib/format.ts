import type { UserRole } from "@/types/crm";

/**
 * Formats an integer amount in Kazakhstani tenge: `84 500 ₸`.
 * Empty/null values return `—`. When `zeroAsDash` is true, 0 returns `—`.
 */
export function formatKZT(
  amount: number | null | undefined,
  options?: { zeroAsDash?: boolean },
): string {
  if (amount === null || amount === undefined || Number.isNaN(amount)) {
    return "—";
  }
  if (options?.zeroAsDash && amount === 0) {
    return "—";
  }
  const rounded = Math.round(amount);
  const sign = rounded < 0 ? "-" : "";
  const digits = Math.abs(rounded).toString();
  const spaced = digits.replace(/\B(?=(\d{3})+(?!\d))/g, " ");
  return `${sign}${spaced} ₸`;
}

/**
 * Returns a trimmed string or `—` when blank/nullish.
 */
export function displayOrDash(value: string | null | undefined): string {
  if (!value) return "—";
  const trimmed = value.trim();
  return trimmed.length > 0 ? trimmed : "—";
}

/**
 * Formats an ISO timestamp in `Asia/Almaty` timezone (`05.12, 20:48`).
 */
export function formatDateTime(iso: string | null | undefined): string {
  if (!iso) return "—";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return "—";

  try {
    const parts = new Intl.DateTimeFormat("ru-RU", {
      timeZone: "Asia/Almaty",
      day: "2-digit",
      month: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
      hour12: false,
    }).formatToParts(date);

    const get = (type: string) =>
      parts.find((p) => p.type === type)?.value ?? "";
    return `${get("day")}.${get("month")}, ${get("hour")}:${get("minute")}`;
  } catch {
    return date.toISOString().slice(0, 16).replace("T", " ");
  }
}

/**
 * Formats a compact timestamp for dialog list rows (`HH:mm` today in Asia/Almaty, otherwise `DD.MM, HH:mm`).
 */
export function formatShortTime(iso: string | null | undefined): string {
  if (!iso) return "—";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return "—";

  try {
    const fmt = new Intl.DateTimeFormat("ru-RU", {
      timeZone: "Asia/Almaty",
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
      hour12: false,
    });
    const parts = fmt.formatToParts(date);
    const nowParts = fmt.formatToParts(new Date());
    const get = (list: Intl.DateTimeFormatPart[], type: string) =>
      list.find((p) => p.type === type)?.value ?? "";
    const sameDay =
      get(parts, "year") === get(nowParts, "year") &&
      get(parts, "month") === get(nowParts, "month") &&
      get(parts, "day") === get(nowParts, "day");
    if (sameDay) {
      return `${get(parts, "hour")}:${get(parts, "minute")}`;
    }
    return `${get(parts, "day")}.${get(parts, "month")}, ${get(parts, "hour")}:${get(parts, "minute")}`;
  } catch {
    return date.toISOString().slice(11, 16);
  }
}

/**
 * Returns today's date in `Asia/Almaty` (`YYYY-MM-DD`), optionally offset by `offsetDays`.
 */
export function getAlmatyDateString(offsetDays = 0): string {
  const base = new Date(Date.now() + offsetDays * 24 * 60 * 60 * 1000);
  try {
    const parts = new Intl.DateTimeFormat("en-CA", {
      timeZone: "Asia/Almaty",
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
    }).formatToParts(base);
    const get = (type: string) =>
      parts.find((p) => p.type === type)?.value ?? "";
    return `${get("year")}-${get("month")}-${get("day")}`;
  } catch {
    return base.toISOString().slice(0, 10);
  }
}

export function formatRoleLabel(role: UserRole): string {
  switch (role) {
    case "clinic_operator":
      return "Оператор клиники";
    case "clinic_admin":
      return "Администратор клиники";
    case "topmd_team":
      return "Команда TopMD";
    case "topmd_support":
      return "Поддержка TopMD";
  }
}

export function getInitials(fullName: string): string {
  const cleaned = fullName.replace(/[()]/g, " ").trim();
  if (!cleaned) return "TM";
  const words = cleaned.split(/\s+/).filter(Boolean);
  if (words.length === 1) {
    return words[0].slice(0, 2).toUpperCase();
  }
  return (words[0][0] + words[words.length - 1][0]).toUpperCase();
}
