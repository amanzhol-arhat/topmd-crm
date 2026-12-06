import { AlertCircle, Loader2 } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { ApiError, fetchAnalyticsSummary } from "@/lib/api";
import { formatDateTime, formatKZT } from "@/lib/format";
import {
  CHANNELS,
  STAGE_BY_ID,
  type AnalyticsBucket,
  type AnalyticsSummary,
  type LeadChannelId,
  type LeadStageId,
  type UserProfile,
} from "@/types/crm";

interface AnalyticsPageProps {
  user: UserProfile;
  /** Увеличивается на каждое SSE-событие по заявкам — KPI пересчитываются без перезагрузки. */
  realtimeTick?: number;
}

interface KpiCard {
  id: string;
  label: string;
  value: string;
  note: string;
}

function pluralLeads(n: number): string {
  const mod10 = n % 10;
  const mod100 = n % 100;
  if (mod10 === 1 && mod100 !== 11) return "заявка";
  if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) return "заявки";
  return "заявок";
}

export function buildKpiCards(s: AnalyticsSummary): KpiCard[] {
  return [
    {
      id: "total",
      label: "Заявок всего",
      value: String(s.total_leads),
      note: "голос, WhatsApp, Instagram",
    },
    {
      id: "done",
      label: "Записаны",
      value: `${s.done_percent}%`,
      note: `${s.done_count} из ${s.total_leads} заявок`,
    },
    {
      id: "night",
      label: "Ночные перезвоны",
      value: String(s.night_callbacks),
      note: `ждут звонка: ${s.night_callbacks_waiting}`,
    },
    {
      id: "in_work",
      label: "В работе на сумму",
      value: formatKZT(s.in_work_amount_kzt),
      note: "новые, в работе, перезвонить",
    },
  ];
}

interface BarChartProps {
  title: string;
  testId: string;
  buckets: AnalyticsBucket[];
  colorFor: (key: string) => string;
  showAmount?: boolean;
}

function HorizontalBars({ title, testId, buckets, colorFor, showAmount }: BarChartProps) {
  const max = Math.max(1, ...buckets.map((b) => b.count));
  return (
    <section
      data-testid={testId}
      className="flex flex-col gap-3 rounded-2xl border border-primary/20 bg-surface p-5 shadow-sm"
    >
      <h2 className="text-[15px] font-semibold text-ink">{title}</h2>
      <ul className="flex flex-col gap-2.5">
        {buckets.map((b) => {
          const widthPct = b.count === 0 ? 0 : Math.max(2, (b.count / max) * 100);
          const tooltip = `${b.label}: ${b.count} ${pluralLeads(b.count)}${
            showAmount ? ` · ${formatKZT(b.amount_kzt)}` : ""
          }`;
          return (
            <li
              key={b.key}
              tabIndex={0}
              aria-label={tooltip}
              data-testid={`${testId}-${b.key}`}
              className="group relative grid grid-cols-[120px_1fr_40px] items-center gap-2.5 rounded text-[13px] outline-none focus-visible:ring-2 focus-visible:ring-primary/30"
            >
              <span className="truncate text-body">{b.label}</span>
              <span className="h-3 overflow-hidden rounded-full bg-surface-subtle">
                <span
                  className="block h-full rounded-full transition-[width] duration-300 group-hover:brightness-90"
                  style={{ width: `${widthPct}%`, backgroundColor: colorFor(b.key) }}
                />
              </span>
              <b className="text-right font-mono text-ink tabular-nums">{b.count}</b>
              <span
                role="tooltip"
                className="pointer-events-none absolute -top-7 left-[130px] z-10 hidden whitespace-nowrap rounded-lg bg-sidebar px-2.5 py-1 font-mono text-[11px] text-white shadow group-hover:block group-focus-visible:block"
              >
                {tooltip}
              </span>
            </li>
          );
        })}
      </ul>
    </section>
  );
}

export function AnalyticsPage({ user, realtimeTick = 0 }: AnalyticsPageProps) {
  const [summary, setSummary] = useState<AnalyticsSummary | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      setSummary(await fetchAnalyticsSummary());
      setError(null);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Не удалось загрузить аналитику");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load, realtimeTick]);

  const scopeNote =
    user.role === "topmd_team"
      ? "Сводно по всем клиникам"
      : user.role === "topmd_support"
        ? "Сводно по клиникам с открытым доступом поддержки"
        : user.organization_name;

  return (
    <div className="flex-1 overflow-y-auto p-6">
      <div className="mx-auto flex max-w-6xl flex-col gap-4">
        <div className="flex flex-wrap items-end justify-between gap-2">
          <div>
            <h1 className="text-lg font-semibold text-ink">Аналитика</h1>
            <p className="text-xs text-muted">{scopeNote}</p>
          </div>
          {summary && (
            <span className="font-mono text-xs text-subtle tabular-nums">
              Обновлено {formatDateTime(summary.generated_at)}
            </span>
          )}
        </div>

        {error && (
          <div
            role="alert"
            className="flex items-start gap-2 rounded-md border border-danger-border bg-danger-bg px-3 py-2 text-xs text-danger-strong"
          >
            <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
            <span>{error}</span>
          </div>
        )}

        {loading && !summary ? (
          <div className="flex items-center justify-center gap-2 p-8 text-sm text-muted">
            <Loader2 className="h-4 w-4 animate-spin text-primary" />
            Считаем показатели...
          </div>
        ) : summary ? (
          <>
            <div className="grid gap-4 [grid-template-columns:repeat(auto-fit,minmax(200px,1fr))]">
              {buildKpiCards(summary).map((k) => (
                <div
                  key={k.id}
                  data-testid={`kpi-${k.id}`}
                  className="flex flex-col gap-1.5 rounded-2xl border border-primary/20 bg-surface p-5 shadow-sm"
                >
                  <span className="text-[11px] font-semibold tracking-widest text-muted uppercase">
                    {k.label}
                  </span>
                  <span className="font-mono text-2xl font-semibold text-ink tabular-nums">
                    {k.value}
                  </span>
                  <span className="text-xs text-muted">{k.note}</span>
                </div>
              ))}
            </div>

            <div className="grid gap-4 [grid-template-columns:repeat(auto-fit,minmax(320px,1fr))]">
              <HorizontalBars
                title="Заявки по этапам"
                testId="stage-bars"
                buckets={summary.by_status.map((b) => ({
                  ...b,
                  label: STAGE_BY_ID[b.key as LeadStageId]?.label ?? b.label,
                }))}
                colorFor={(key) =>
                  STAGE_BY_ID[key as LeadStageId]?.color ??
                  "var(--color-stage-nocall)"
                }
                showAmount
              />
              <HorizontalBars
                title="Откуда приходят заявки"
                testId="channel-bars"
                buckets={summary.by_channel}
                colorFor={(key) =>
                  CHANNELS[key as LeadChannelId]?.fg ??
                  "var(--color-stage-nocall)"
                }
              />
            </div>
          </>
        ) : null}
      </div>
    </div>
  );
}
