import { render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AnalyticsPage, buildKpiCards } from "./AnalyticsPage";
import type { AnalyticsSummary, UserProfile } from "@/types/crm";

const OPERATOR: UserProfile = {
  id: "00000000-0000-4000-8000-000000000101",
  organization_id: "rakhat",
  organization_name: "Клиника «Рахат»",
  email: "operator@rakhat.kz",
  full_name: "Оператор 1 (Айгерим)",
  role: "clinic_operator",
  pii_masked: false,
};

function summary(overrides: Partial<AnalyticsSummary> = {}): AnalyticsSummary {
  return {
    organization_ids: ["rakhat"],
    total_leads: 12,
    done_count: 3,
    done_percent: 25,
    night_callbacks: 4,
    night_callbacks_waiting: 2,
    in_work_count: 6,
    in_work_amount_kzt: 84500,
    by_status: [
      { key: "new", label: "Новая", count: 3, amount_kzt: 30000 },
      { key: "work", label: "В работе", count: 2, amount_kzt: 39500 },
      { key: "cb", label: "Перезвон", count: 1, amount_kzt: 15000 },
      { key: "done", label: "Записан", count: 3, amount_kzt: 45000 },
      { key: "nocall", label: "Не дозвонились", count: 2, amount_kzt: 0 },
      { key: "ref", label: "Отказ", count: 1, amount_kzt: 0 },
    ],
    by_channel: [
      { key: "voice", label: "Голос", count: 6, amount_kzt: 0 },
      { key: "wa", label: "WhatsApp", count: 4, amount_kzt: 0 },
      { key: "ig", label: "Instagram", count: 2, amount_kzt: 0 },
    ],
    generated_at: "2026-12-06T04:00:00Z",
    ...overrides,
  };
}

function jsonResponse(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
    text: async () => JSON.stringify(body),
  } as Response;
}

describe("AnalyticsPage", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("builds the 4 KPI cards from the prototype formulas", () => {
    const cards = buildKpiCards(summary());
    expect(cards.map((c) => [c.label, c.value, c.note])).toEqual([
      ["Заявок всего", "12", "голос, WhatsApp, Instagram"],
      ["Записаны", "25%", "3 из 12 заявок"],
      ["Ночные перезвоны", "4", "ждут звонка: 2"],
      ["В работе на сумму", "84 500 ₸", "новые, в работе, перезвонить"],
    ]);
  });

  it("renders KPIs + histograms and recalculates on realtime tick", async () => {
    let current = summary();
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      if (String(input) === "/api/analytics/summary") return jsonResponse(current);
      return jsonResponse({}, 404);
    });
    vi.stubGlobal("fetch", fetchMock);

    const { rerender } = render(<AnalyticsPage user={OPERATOR} realtimeTick={0} />);

    expect(await screen.findByTestId("kpi-done")).toHaveTextContent("25%");
    expect(screen.getByTestId("kpi-in_work")).toHaveTextContent("84 500 ₸");
    const stages = screen.getByTestId("stage-bars");
    expect(within(stages).getByText("Заявки по этапам")).toBeInTheDocument();
    // Подписи этапов совпадают с канбаном (STAGES), а не с серверными.
    expect(within(stages).getByText("Перезвонить")).toBeInTheDocument();
    expect(screen.getByTestId("stage-bars-done")).toHaveAccessibleName("Записан: 3 заявки · 45 000 ₸");
    expect(screen.getByTestId("channel-bars-voice")).toHaveAccessibleName("Голос: 6 заявок");

    // Заявка переведена в «Записан» -> SSE tick -> пересчёт.
    current = summary({ done_count: 4, done_percent: 33, in_work_amount_kzt: 69500 });
    rerender(<AnalyticsPage user={OPERATOR} realtimeTick={1} />);

    await waitFor(() => expect(screen.getByTestId("kpi-done")).toHaveTextContent("33%"));
    expect(screen.getByTestId("kpi-done")).toHaveTextContent("4 из 12 заявок");
    expect(screen.getByTestId("kpi-in_work")).toHaveTextContent("69 500 ₸");
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it("shows an error when the summary cannot be loaded", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => jsonResponse({ error: "forbidden" }, 403)));
    render(<AnalyticsPage user={OPERATOR} />);
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Недостаточно прав для выполнения действия",
    );
  });
});
