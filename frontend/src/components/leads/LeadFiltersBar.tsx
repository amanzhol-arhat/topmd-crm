import { RotateCcw } from "lucide-react";
import type { StaffOption } from "@/components/leads/useStaffOptions";
import { STAGES, type LeadDTO, type LeadStageId } from "@/types/crm";

export type LeadSort = "new" | "old" | "updated" | "amount" | "callback";

export const LEAD_SORTS: readonly { id: LeadSort; label: string }[] = [
  { id: "new", label: "Сначала новые" },
  { id: "old", label: "Сначала старые" },
  { id: "updated", label: "Недавно изменённые" },
  { id: "amount", label: "По сумме" },
  { id: "callback", label: "По времени перезвона" },
];

export function parseLeadSort(raw: string | null): LeadSort {
  return LEAD_SORTS.find((item) => item.id === raw)?.id ?? "new";
}

export function parseLeadStage(raw: string | null): LeadStageId | "" {
  return STAGES.find((stage) => stage.id === raw)?.id ?? "";
}

const time = (iso?: string | null) => (iso ? new Date(iso).getTime() : NaN);

/** Client-side ordering of the (unpaginated) lead list. */
export function sortLeads(leads: LeadDTO[], sort: LeadSort): LeadDTO[] {
  const out = [...leads];
  switch (sort) {
    case "old":
      return out.sort((a, b) => time(a.created_at) - time(b.created_at));
    case "updated":
      return out.sort((a, b) => time(b.updated_at) - time(a.updated_at));
    case "amount":
      return out.sort((a, b) => b.amount_kzt - a.amount_kzt);
    case "callback":
      // Nearest callback first; leads without a callback go last, newest first.
      return out.sort((a, b) => {
        const ca = time(a.callback_at);
        const cb = time(b.callback_at);
        if (Number.isNaN(ca) && Number.isNaN(cb)) {
          return time(b.created_at) - time(a.created_at);
        }
        if (Number.isNaN(ca)) return 1;
        if (Number.isNaN(cb)) return -1;
        return ca - cb;
      });
    case "new":
    default:
      return out.sort((a, b) => time(b.created_at) - time(a.created_at));
  }
}

interface LeadFiltersBarProps {
  stage: LeadStageId | "";
  assignee: string;
  sort: LeadSort;
  /** Assignee filter only makes sense for clinic staff. */
  showAssignee: boolean;
  staff: StaffOption[];
  hasActiveFilters: boolean;
  onStageChange: (stage: LeadStageId | "") => void;
  onAssigneeChange: (assignee: string) => void;
  onSortChange: (sort: LeadSort) => void;
  onReset: () => void;
}

const selectClass =
  "h-8 rounded-full border border-primary/20 bg-surface px-3 text-xs text-ink focus:border-primary focus:outline-none cursor-pointer";

export function LeadFiltersBar({
  stage,
  assignee,
  sort,
  showAssignee,
  staff,
  hasActiveFilters,
  onStageChange,
  onAssigneeChange,
  onSortChange,
  onReset,
}: LeadFiltersBarProps) {
  return (
    <div
      role="group"
      aria-label="Фильтры заявок"
      className="flex flex-wrap items-center gap-2"
    >
      {showAssignee && (
        <button
          type="button"
          aria-pressed={assignee === "me"}
          data-testid="filter-my-leads"
          onClick={() => onAssigneeChange(assignee === "me" ? "" : "me")}
          className={
            assignee === "me"
              ? "h-8 rounded-full border border-primary bg-primary px-3 text-xs font-medium text-white cursor-pointer"
              : "h-8 rounded-full border border-default bg-surface px-3 text-xs font-medium text-body hover:bg-surface-subtle cursor-pointer"
          }
        >
          Мои
        </button>
      )}

      <select
        aria-label="Фильтр по этапу"
        value={stage}
        onChange={(e) => onStageChange(parseLeadStage(e.target.value))}
        className={selectClass}
      >
        <option value="">Все этапы</option>
        {STAGES.map((item) => (
          <option key={item.id} value={item.id}>
            {item.label}
          </option>
        ))}
      </select>

      {showAssignee && (
        <select
          aria-label="Фильтр по ответственному"
          value={assignee}
          onChange={(e) => onAssigneeChange(e.target.value)}
          className={selectClass}
        >
          <option value="">Все ответственные</option>
          <option value="me">Мои заявки</option>
          <option value="none">Без ответственного</option>
          {staff.map((member) => (
            <option key={member.id} value={member.id}>
              {member.name}
            </option>
          ))}
        </select>
      )}

      <select
        aria-label="Сортировка"
        value={sort}
        onChange={(e) => onSortChange(parseLeadSort(e.target.value))}
        className={selectClass}
      >
        {LEAD_SORTS.map((item) => (
          <option key={item.id} value={item.id}>
            {item.label}
          </option>
        ))}
      </select>

      {hasActiveFilters && (
        <button
          type="button"
          onClick={onReset}
          className="inline-flex h-8 items-center gap-1 rounded-full px-2.5 text-xs font-medium text-primary hover:underline cursor-pointer"
        >
          <RotateCcw className="h-3 w-3" />
          Сбросить фильтры
        </button>
      )}
    </div>
  );
}
