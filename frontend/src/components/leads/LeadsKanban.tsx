import { CalendarCheck2, Phone, User } from "lucide-react";
import { useState, type DragEvent } from "react";
import { displayOrDash, formatKZT } from "@/lib/format";
import { cn } from "@/lib/utils";
import {
  CHANNELS,
  STAGES,
  type LeadAggregates,
  type LeadDTO,
  type LeadStageId,
} from "@/types/crm";

interface LeadsKanbanProps {
  leads: LeadDTO[];
  aggregates: LeadAggregates | null;
  selectedLeadId: string | null;
  canEdit: boolean;
  movingLeadId: string | null;
  onSelectLead: (leadId: string) => void;
  onMoveLead: (leadId: string, targetStage: LeadStageId) => void;
  onScrollBoard?: () => void;
}

export function LeadsKanban({
  leads,
  aggregates,
  selectedLeadId,
  canEdit,
  movingLeadId,
  onSelectLead,
  onMoveLead,
  onScrollBoard,
}: LeadsKanbanProps) {
  const [draggingId, setDraggingId] = useState<string | null>(null);
  const [dragOverStage, setDragOverStage] = useState<LeadStageId | null>(null);

  const leadsByStage: Record<LeadStageId, LeadDTO[]> = {
    new: [],
    work: [],
    cb: [],
    done: [],
    nocall: [],
    ref: [],
  };

  for (const lead of leads) {
    if (leadsByStage[lead.status]) {
      leadsByStage[lead.status].push(lead);
    }
  }

  const handleDragStart = (e: DragEvent<HTMLDivElement>, lead: LeadDTO) => {
    if (!canEdit) return;
    setDraggingId(lead.id);
    e.dataTransfer.setData("text/plain", lead.id);
    e.dataTransfer.effectAllowed = "move";
  };

  const handleDragEnd = () => {
    setDraggingId(null);
    setDragOverStage(null);
  };

  const handleDragOver = (e: DragEvent<HTMLElement>, stageId: LeadStageId) => {
    if (!canEdit) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = "move";
    if (dragOverStage !== stageId) {
      setDragOverStage(stageId);
    }
  };

  const handleDrop = (e: DragEvent<HTMLElement>, stageId: LeadStageId) => {
    if (!canEdit) return;
    e.preventDefault();
    const leadId = e.dataTransfer.getData("text/plain") || draggingId;
    setDraggingId(null);
    setDragOverStage(null);
    if (!leadId) return;

    const existing = leads.find((item) => item.id === leadId);
    if (!existing || existing.status === stageId) return;
    onMoveLead(leadId, stageId);
  };

  return (
    <div
      data-testid="leads-kanban"
      onScroll={onScrollBoard}
      className="flex min-h-0 flex-1 gap-3.5 overflow-x-auto px-5 pb-5"
    >
      {STAGES.map((stage) => {
        const columnLeads = leadsByStage[stage.id];
        const stageAgg = aggregates?.by_status?.[stage.id];
        const count = stageAgg ? stageAgg.count : columnLeads.length;
        const sumKzt = stageAgg
          ? stageAgg.amount_kzt
          : columnLeads.reduce((acc, item) => acc + (item.amount_kzt || 0), 0);
        const isOver = dragOverStage === stage.id;

        return (
          <section
            key={stage.id}
            data-testid={`kanban-col-${stage.id}`}
            aria-label={`Колонка ${stage.label}`}
            onDragOver={(e) => handleDragOver(e, stage.id)}
            onDragLeave={(e) => {
              if (!e.currentTarget.contains(e.relatedTarget as Node)) {
                setDragOverStage((prev) => (prev === stage.id ? null : prev));
              }
            }}
            onDrop={(e) => handleDrop(e, stage.id)}
            className={cn(
              "flex min-h-0 w-[272px] shrink-0 flex-col overflow-hidden rounded-2xl border bg-surface-column shadow-2xs transition-colors",
              isOver
                ? "border-primary ring-2 ring-primary/25"
                : "border-primary/15",
            )}
          >
            {/* Top colored accent bar */}
            <div
              className="h-[3px] w-full shrink-0"
              style={{ backgroundColor: stage.color }}
            />

            {/* Column Header */}
            <div className="shrink-0 border-b border-divider bg-surface px-3.5 py-2.5">
              <div className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-2 min-w-0">
                  <span
                    className="h-2 w-2 shrink-0 rounded-full"
                    style={{ backgroundColor: stage.color }}
                  />
                  <h2 className="truncate text-[13px] font-semibold text-ink">
                    {stage.label}
                  </h2>
                </div>
                <span
                  data-testid={`kanban-count-${stage.id}`}
                  className="rounded-full bg-surface-subtle px-2 py-0.5 font-mono text-[11px] font-semibold text-body tabular-nums"
                >
                  {count}
                </span>
              </div>
              <div
                data-testid={`kanban-sum-${stage.id}`}
                className="mt-1 font-mono text-xs font-medium text-muted tabular-nums"
              >
                {formatKZT(sumKzt)}
              </div>
            </div>

            {/* Cards Stack */}
            <div
              onScroll={onScrollBoard}
              className="flex-1 space-y-2.5 overflow-y-auto p-2.5"
            >
              {columnLeads.length === 0 ? (
                <div className="rounded-xl border border-dashed border-default bg-surface/70 px-3 py-6 text-center text-xs text-muted">
                  Нет заявок
                </div>
              ) : (
                columnLeads.map((lead) => {
                  const ch = CHANNELS[lead.channel] ?? CHANNELS.voice;
                  const isSelected = selectedLeadId === lead.id;
                  const isMoving =
                    movingLeadId === lead.id || draggingId === lead.id;
                  const contactHandle =
                    lead.contact.phone || lead.contact.ig_username || "—";

                  return (
                    <div
                      key={lead.id}
                      data-testid={`lead-card-${lead.code}`}
                      role="button"
                      tabIndex={0}
                      draggable={canEdit}
                      onDragStart={(e) => handleDragStart(e, lead)}
                      onDragEnd={handleDragEnd}
                      onClick={() => onSelectLead(lead.id)}
                      onKeyDown={(e) => {
                        if (e.key === "Enter" || e.key === " ") {
                          e.preventDefault();
                          onSelectLead(lead.id);
                        }
                      }}
                      className={cn(
                        "group rounded-xl border bg-surface p-3.5 text-left shadow-card transition-all cursor-pointer",
                        isSelected
                          ? "border-primary ring-2 ring-primary/20"
                          : "border-primary/15 hover:border-primary/45 hover:shadow-sm",
                        isMoving && "opacity-60",
                      )}
                    >
                      {/* Top row: Code + Channel */}
                      <div className="flex items-center justify-between gap-2">
                        <div className="flex items-center gap-1.5 min-w-0">
                          <span className="font-mono text-xs font-semibold text-ink tabular-nums">
                            {lead.code}
                          </span>
                          {lead.lead_type && (
                            <span className="truncate text-[11px] text-muted">
                              · {lead.lead_type}
                            </span>
                          )}
                        </div>
                        <span
                          className="shrink-0 rounded-full px-2.5 py-0.5 text-[11px] font-medium"
                          style={{ backgroundColor: ch.bg, color: ch.fg }}
                        >
                          {ch.label}
                        </span>
                      </div>

                      {/* Patient */}
                      <div className="mt-2 font-medium text-ink leading-snug">
                        {displayOrDash(lead.contact.display_name)}
                      </div>
                      <div className="mt-0.5 flex items-center gap-1.5 text-xs text-muted">
                        <Phone className="h-3 w-3 shrink-0 opacity-75" />
                        <span className="truncate">{contactHandle}</span>
                      </div>

                      {/* Need */}
                      <p className="mt-2 line-clamp-2 text-xs leading-relaxed text-body">
                        {displayOrDash(lead.need)}
                      </p>

                      {/* Footer */}
                      <div className="mt-2.5 flex items-center justify-between gap-2 border-t border-divider pt-2">
                        <span className="flex items-center gap-1 truncate text-[11px] text-muted">
                          <User className="h-3 w-3 shrink-0" />
                          <span className="truncate">
                            {displayOrDash(lead.assignee_label)}
                          </span>
                        </span>

                        <div className="flex shrink-0 items-center gap-1.5">
                          {lead.external_ref && (
                            <span
                              title={`Запись в 1С: ${lead.external_ref}`}
                              className="inline-flex items-center gap-0.5 rounded-full bg-success-bg px-2 py-0.5 font-mono text-[10px] font-semibold text-success-strong"
                            >
                              <CalendarCheck2 className="h-2.5 w-2.5" />
                              1С
                            </span>
                          )}
                          <span className="font-mono text-xs font-semibold text-ink tabular-nums">
                            {formatKZT(lead.amount_kzt, { zeroAsDash: true })}
                          </span>
                        </div>
                      </div>
                    </div>
                  );
                })
              )}
            </div>
          </section>
        );
      })}
    </div>
  );
}
