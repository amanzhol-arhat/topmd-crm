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
      <div className="overflow-hidden rounded-lg border border-[#DCE3EA] bg-white">
        <table className="w-full border-collapse text-left text-sm">
          <thead>
            <tr className="border-b border-[#E6EBF0] bg-[#F8FAFC] text-[11px] font-semibold tracking-wide text-[#5A6876] uppercase">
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
          <tbody className="divide-y divide-[#E6EBF0]">
            {leads.length === 0 ? (
              <tr>
                <td
                  colSpan={8}
                  className="px-4 py-10 text-center text-sm text-[#5A6876]"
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
                        ? "bg-[#E3EEFB]/55"
                        : "hover:bg-[#F8FAFC]",
                    )}
                  >
                    <td className="whitespace-nowrap px-4 py-3">
                      <div className="font-semibold text-[#1B2733]">
                        {lead.code}
                      </div>
                      <div className="text-[11px] text-[#5A6876]">
                        {displayOrDash(lead.lead_type)}
                      </div>
                    </td>
                    <td className="px-4 py-3">
                      <div className="font-medium text-[#1B2733]">
                        {displayOrDash(lead.contact.display_name)}
                      </div>
                      <div className="text-xs text-[#5A6876]">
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
                      <div className="line-clamp-2 text-xs text-[#33414E]">
                        {displayOrDash(lead.need)}
                      </div>
                      {lead.external_ref && (
                        <span className="mt-1 inline-flex items-center gap-1 rounded bg-[#E2F4EA] px-1.5 py-0.5 text-[10px] font-semibold text-[#156B3B]">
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
                    <td className="whitespace-nowrap px-4 py-3 text-xs text-[#33414E]">
                      {displayOrDash(lead.assignee_label)}
                    </td>
                    <td className="whitespace-nowrap px-4 py-3 text-right font-semibold text-[#1B2733]">
                      {formatKZT(lead.amount_kzt, { zeroAsDash: true })}
                    </td>
                    <td className="whitespace-nowrap px-4 py-3 text-right text-xs text-[#5A6876]">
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
