import type { TaskDTO } from "@/types/crm";

/** Казахстан (Asia/Almaty) с 2024 года живёт в едином поясе UTC+5. */
export const ALMATY_OFFSET = "+05:00";

export function isTaskOverdue(task: TaskDTO, nowMs: number = Date.now()): boolean {
  if (task.is_done || !task.due_at) return false;
  const due = new Date(task.due_at).getTime();
  return !Number.isNaN(due) && due < nowMs;
}

export function countOverdueTasks(tasks: TaskDTO[], nowMs: number = Date.now()): number {
  return tasks.filter((t) => isTaskOverdue(t, nowMs)).length;
}

function almatyParts(date: Date): Record<string, string> {
  const parts = new Intl.DateTimeFormat("ru-RU", {
    timeZone: "Asia/Almaty",
    year: "numeric",
    day: "2-digit",
    month: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  }).formatToParts(date);
  const out: Record<string, string> = {};
  for (const p of parts) out[p.type] = p.value;
  return out;
}

/**
 * Человекочитаемый дедлайн в `Asia/Almaty`: «Сегодня 10:00», «Завтра 09:00», «05.12, 18:30».
 */
export function formatDueLabel(iso: string | null | undefined, nowMs: number = Date.now()): string {
  if (!iso) return "Без срока";
  const due = new Date(iso);
  if (Number.isNaN(due.getTime())) return "Без срока";

  const d = almatyParts(due);
  const today = almatyParts(new Date(nowMs));
  const tomorrow = almatyParts(new Date(nowMs + 24 * 60 * 60 * 1000));
  const yesterday = almatyParts(new Date(nowMs - 24 * 60 * 60 * 1000));
  const sameDay = (a: Record<string, string>, b: Record<string, string>) =>
    a.year === b.year && a.month === b.month && a.day === b.day;
  const time = `${d.hour}:${d.minute}`;

  if (sameDay(d, today)) return `Сегодня ${time}`;
  if (sameDay(d, tomorrow)) return `Завтра ${time}`;
  if (sameDay(d, yesterday)) return `Вчера ${time}`;
  return `${d.day}.${d.month}, ${time}`;
}

/** `2026-12-07T09:00` (input type=datetime-local, время Алматы) -> RFC 3339 `2026-12-07T09:00:00+05:00`. */
export function almatyLocalInputToRFC3339(value: string): string | undefined {
  const trimmed = value.trim();
  if (!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/.test(trimmed)) return undefined;
  return `${trimmed}:00${ALMATY_OFFSET}`;
}
