import { CalendarCheck2 } from "lucide-react";
import { displayOrDash, formatDateTime, formatKZT } from "@/lib/format";
import { cn } from "@/lib/utils";
import { CHANNELS, STAGE_BY_ID, type LeadDTO } from "@/types/crm";

interface LeadsTableProps {
  leads: LeadDTO[];
  selectedLeadId: string | null;
  onSelectLead: (leadId: string) => void;
  onScrollTable?: () => void;
}

export function LeadsTable({
  leads,
  selectedLeadId,
  onSelectLead,
  onScrollTable,
}: LeadsTableProps) {
  return (
    <div
      data-testid="leads-table"
      onScroll={onScrollTable}
      className="min-h-0 flex-1 overflow-auto px-5 pb-5"
    >
      <div className="overflow-hidden rounded-2xl border border-primary/20 bg-surface shadow-sm">
        <table className="w-full border-collapse text-left text-sm">
          <thead>
            <tr className="border-b border-divider bg-surface-subtle text-[10.5px] font-semibold tracking-widest text-muted uppercase">
              <th className="px-4 py-2.5">Код</th>
              <th className="px-4 py-2.5">Пациент</th>
              <th className="px-4 py-2.5">Канал</th>
              <th className="px-4 py-2.5">Запрос</th>
              <th className="px-4 py-2.5">Этап</th>
              <th className="px-4 py-2.5">Ответственный</th>
              <th className="px-4 py-2.5 text-right">Сумма</th>
              <th className="px-4 py-2.5 text-right">Обновлена</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-divider">
            {leads.length === 0 ? (
              <tr>
                <td
                  colSpan={8}
                  className="px-4 py-10 text-center text-sm text-muted"
                >
                  По выбранным фильтрам заявок не найдено
                </td>
              </tr>
            ) : (
              leads.map((lead) => {
                const ch = CHANNELS[lead.channel] ?? CHANNELS.voice;
                const stage = STAGE_BY_ID[lead.status] ?? STAGE_BY_ID.new;
                const isSelected = selectedLeadId === lead.id;
                const contactHandle =
                  lead.contact.phone || lead.contact.ig_username || "—";

                return (
                  <tr
                    key={lead.id}
                    data-testid={`lead-row-${lead.code}`}
                    onClick={() => onSelectLead(lead.id)}
                    className={cn(
                      "transition-colors cursor-pointer",
                      isSelected
                        ? "bg-primary-soft/55"
                        : "hover:bg-surface-subtle",
                    )}
                  >
                    <td className="whitespace-nowrap px-4 py-3">
                      <div className="font-mono font-semibold text-ink tabular-nums">
                        {lead.code}
                      </div>
                      <div className="text-[11px] text-muted">
                        {displayOrDash(lead.lead_type)}
                      </div>
                    </td>
                    <td className="px-4 py-3">
                      <div className="font-medium text-ink">
                        {displayOrDash(lead.contact.display_name)}
                      </div>
                      <div className="text-xs text-muted">
                        {contactHandle}
                      </div>
                    </td>
                    <td className="whitespace-nowrap px-4 py-3">
                      <span
                        className="inline-flex rounded-full px-2.5 py-0.5 text-xs font-medium"
                        style={{ backgroundColor: ch.bg, color: ch.fg }}
                      >
                        {ch.label}
                      </span>
                    </td>
                    <td className="max-w-[280px] px-4 py-3">
                      <div className="line-clamp-2 text-xs text-body">
                        {displayOrDash(lead.need)}
                      </div>
                      {lead.external_ref && (
                        <span className="mt-1 inline-flex items-center gap-1 rounded-full bg-success-bg px-2 py-0.5 font-mono text-[10px] font-semibold text-success-strong">
                          <CalendarCheck2 className="h-3 w-3" />
                          1С: {lead.external_ref}
                        </span>
                      )}
                    </td>
                    <td className="whitespace-nowrap px-4 py-3">
                      <span
                        className="inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs font-medium"
                        style={{
                          backgroundColor: stage.softBg,
                          color: stage.color,
                        }}
                      >
                        <span
                          className="h-1.5 w-1.5 rounded-full"
                          style={{ backgroundColor: stage.color }}
                        />
                        {stage.label}
                      </span>
                    </td>
                    <td className="whitespace-nowrap px-4 py-3 text-xs text-body">
                      {displayOrDash(lead.assignee_label)}
                    </td>
                    <td className="whitespace-nowrap px-4 py-3 text-right font-mono font-semibold text-ink tabular-nums">
                      {formatKZT(lead.amount_kzt, { zeroAsDash: true })}
                    </td>
                    <td className="whitespace-nowrap px-4 py-3 text-right font-mono text-xs text-muted tabular-nums">
                      {formatDateTime(lead.updated_at)}
                    </td>
                  </tr>
                );
              })
            )}
          </tbody>
        </table>
      </div>
    </div>
  );
}
