import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "@/App";
import { DialogsPage } from "@/components/dialogs/DialogsPage";
import { LeadsPage } from "@/components/leads/LeadsPage";
import { PlaceholderSection } from "@/components/sections/PlaceholderSection";
import { localizeApiErrorMessage } from "@/lib/api";
import { clearRevealedContacts } from "@/lib/piiRevealCache";
import type {
  DialogDTO,
  LeadDTO,
  LeadListResponse,
  UserProfile,
} from "@/types/crm";

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

const OPERATOR: UserProfile = {
  id: "00000000-0000-4000-8000-000000000101",
  organization_id: "rakhat",
  organization_name: "Клиника «Рахат»",
  email: "operator@rakhat.kz",
  full_name: "Оператор 1 (Айгерим)",
  role: "clinic_operator",
  pii_masked: false,
};

const TEAM_USER: UserProfile = {
  id: "00000000-0000-4000-8000-000000000301",
  organization_id: "topmd_internal",
  organization_name: "TopMD",
  email: "team@topmd.kz",
  full_name: "Инженер внедрения",
  role: "topmd_team",
  pii_masked: false,
};

const SUPPORT_USER: UserProfile = {
  id: "00000000-0000-4000-8000-000000000302",
  organization_id: "topmd_internal",
  organization_name: "TopMD Support",
  email: "support@topmd.kz",
  full_name: "Поддержка TopMD",
  role: "topmd_support",
  pii_masked: true,
  accessible_organizations: [
    { id: "rakhat", name: "Клиника «Рахат»" },
    { id: "ndda", name: "NDDA" },
  ],
};

function makeLead(code: string, idSuffix: string): LeadDTO {
  return {
    id: `00000000-0000-4000-8000-${idSuffix}`,
    code,
    organization_id: "rakhat",
    contact_id: "contact-1041",
    channel: "voice",
    lead_type: "Запись",
    status: "new",
    need: `Консультация кардиолога (${code})`,
    ai_summary: "Запрос на приём",
    amount_kzt: 15000,
    assignee_label: "Бот",
    contact: {
      id: "contact-1041",
      organization_id: "rakhat",
      display_name: "Пациент …0134",
      phone: "+7 ••• ••• 0134",
      ig_username: null,
      language: "ru",
      last_filial: "Жетысу",
      pii_masked: true,
      created_at: "2026-12-06T08:00:00Z",
    },
    created_at: "2026-12-06T08:00:00Z",
    updated_at: "2026-12-06T08:00:00Z",
  };
}

describe("CRM-23: поиск в разделе, пагинация, русские ошибки и полировка", () => {
  beforeEach(() => {
    clearRevealedContacts();
    window.history.replaceState(null, "", "/leads");
  });

  afterEach(() => {
    clearRevealedContacts();
    vi.unstubAllGlobals();
  });

  it("translates raw English server errors into Russian while preserving domain Russian texts", () => {
    expect(localizeApiErrorMessage(403, { error: "forbidden" })).toBe(
      "Недостаточно прав для выполнения действия",
    );
    expect(localizeApiErrorMessage(404, { error: "not found" })).toBe(
      "Запись не найдена или недоступна",
    );
    expect(localizeApiErrorMessage(400, { error: "bad request" })).toBe(
      "Некорректные данные запроса",
    );
    expect(
      localizeApiErrorMessage(403, {
        error: "support access is disabled for this organization",
      }),
    ).toBe("Доступ поддержки для этой клиники отключён");
    expect(
      localizeApiErrorMessage(409, {
        error: "Пациент с таким телефоном уже есть в базе клиники",
        code: "contact_conflict",
      }),
    ).toBe("Пациент с таким телефоном уже есть в базе клиники");
  });

  it("keeps topmd_team in «Задачи» when typing in header search (never jumps to «Заявки»)", async () => {
    window.history.replaceState(null, "", "/tasks");
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        if (url === "/healthz") {
          return jsonResponse({ status: "ok", source: "fixtures", timestamp: "", dependencies: {} });
        }
        if (url === "/api/auth/me") {
          return jsonResponse({ user: TEAM_USER });
        }
        if (url.startsWith("/api/tasks")) {
          return jsonResponse({
            items: [
              {
                id: "t-int-1",
                organization_id: "rakhat",
                scope: "internal",
                title: "Настроить шлюз Binotel",
                assignee_label: "Инженер внедрения",
                is_done: false,
                created_at: "2026-12-06T09:00:00Z",
              },
              {
                id: "t-int-2",
                organization_id: "ndda",
                scope: "internal",
                title: "Подключить WhatsApp NDDA",
                assignee_label: "Инженер внедрения",
                is_done: false,
                created_at: "2026-12-06T09:00:00Z",
              },
            ],
          });
        }
        if (url === "/api/projects") return jsonResponse({ items: [] });
        if (url === "/api/users") return jsonResponse({ items: [] });
        if (url.startsWith("/api/dialogs")) return jsonResponse({ items: [] });
        return jsonResponse({ error: "not found" }, 404);
      }),
    );

    render(<App />);
    expect(await screen.findByText("Настроить шлюз Binotel")).toBeInTheDocument();

    const searchInput = screen.getByRole("searchbox", { name: "Поиск в разделе" });
    fireEvent.focus(searchInput);
    fireEvent.change(searchInput, { target: { value: "Binotel" } });

    // Stays on /tasks, filters tasks in place, never shows «недоступен для роли».
    expect(window.location.pathname).toBe("/tasks");
    expect(screen.queryByText(/недоступен для роли/i)).not.toBeInTheDocument();
    expect(screen.getByText("Настроить шлюз Binotel")).toBeInTheDocument();
    expect(screen.queryByText("Подключить WhatsApp NDDA")).not.toBeInTheDocument();

    // Cross-section switcher for topmd_team offers «Проекты», never «Заявки».
    const switcher = screen.getByTestId("search-section-switcher");
    expect(switcher).toHaveTextContent("Проекты");
    expect(switcher).not.toHaveTextContent("Заявки");
  });

  it("paginates a 5000-lead list via «Показать ещё» and renders dynamic clinics + 15-min PII cache for support", async () => {
    window.history.replaceState(null, "", "/leads?view=list");
    let revealCalls = 0;
    const lead1 = makeLead("L-5000", "000000005000");
    const lead2 = makeLead("L-4999", "000000004999");

    const buildAgg = () => ({
      total_count: 5000,
      in_work_count: 5000,
      in_work_amount_kzt: 75_000_000,
      by_status: {
        new: { count: 5000, amount_kzt: 75_000_000 },
        work: { count: 0, amount_kzt: 0 },
        cb: { count: 0, amount_kzt: 0 },
        done: { count: 0, amount_kzt: 0 },
        nocall: { count: 0, amount_kzt: 0 },
        ref: { count: 0, amount_kzt: 0 },
      },
    });

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = String(input);
        const method = init?.method ?? "GET";
        if (url.startsWith("/api/leads") && !url.startsWith("/api/leads/L-")) {
          const parsed = new URL(url, "http://localhost");
          const offset = Number(parsed.searchParams.get("offset") ?? "0");
          const body: LeadListResponse =
            offset === 0
              ? {
                  items: [lead1],
                  aggregates: buildAgg(),
                  page: { limit: 1, offset: 0, total: 5000, has_more: true },
                }
              : {
                  items: [lead2],
                  aggregates: buildAgg(),
                  page: { limit: 1, offset: 1, total: 5000, has_more: true },
                };
          return jsonResponse(body);
        }
        if (url.startsWith("/api/leads/L-5000")) {
          return jsonResponse({ ...lead1, timeline: [] });
        }
        if (url === "/api/contacts/contact-1041/reveal" && method === "POST") {
          revealCalls++;
          return jsonResponse({
            contact: {
              ...lead1.contact,
              display_name: "Айгуль Нурланова",
              phone: "+77015550134",
              pii_masked: false,
            },
            audit_log: {
              id: "aud-1",
              organization_id: "rakhat",
              user_id: SUPPORT_USER.id,
              action: "pii.reveal_phone",
              entity_type: "contact",
              entity_id: "contact-1041",
              created_at: "2026-12-06T12:00:00Z",
            },
            reason: "Проверка обращения",
          });
        }
        return jsonResponse({ error: "not found" }, 404);
      }),
    );

    render(
      <LeadsPage
        user={SUPPORT_USER}
        searchQuery=""
        onBadgesSync={() => undefined}
      />,
    );

    expect(await screen.findByText("L-5000")).toBeInTheDocument();
    expect(screen.getByTestId("leads-summary")).toHaveTextContent("5000");

    // Clinic filter includes both Rakhat and NDDA from /auth/me accessible_organizations.
    const orgSelect = screen.getByLabelText("Клиника для просмотра") as HTMLSelectElement;
    const optionValues = Array.from(orgSelect.options).map((o) => o.value);
    expect(optionValues).toEqual(["", "rakhat", "ndda"]);

    // Click «Показать ещё» -> appends L-4999 without losing L-5000.
    fireEvent.click(screen.getByTestId("leads-load-more"));
    expect(await screen.findByText("L-4999")).toBeInTheDocument();
    expect(screen.getByText("L-5000")).toBeInTheDocument();

    // Open L-5000, reveal PII, close drawer, reopen L-5000 -> phone stays revealed with timer and 0 extra POSTs.
    fireEvent.click(screen.getByTestId("lead-row-L-5000"));
    fireEvent.click(await screen.findByRole("button", { name: "Раскрыть PII" }));
    fireEvent.change(screen.getByLabelText(/Причина раскрытия/), {
      target: { value: "Проверка обращения" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Подтвердить раскрытие" }));

    expect(await screen.findByText("+77015550134")).toBeInTheDocument();
    expect(screen.getByTestId("pii-reveal-timer")).toHaveTextContent(/Скроется через/);
    expect(revealCalls).toBe(1);

    // Close and reopen drawer -> still revealed without re-entering reason!
    fireEvent.click(screen.getByRole("button", { name: "Закрыть карточку" }));
    fireEvent.click(screen.getByTestId("lead-row-L-5000"));
    expect(await screen.findByText("+77015550134")).toBeInTheDocument();
    expect(screen.getByTestId("pii-reveal-timer")).toBeInTheDocument();
    expect(revealCalls).toBe(1);
  });

  it("shows «Открыть снова» on closed dialogs and inserts quick reply templates", async () => {
    const closedDlg: DialogDTO = {
      id: "dlg-closed-1",
      organization_id: "rakhat",
      contact_id: "c-1",
      channel: "wa",
      external_chat_id: "wa-77015550134",
      state: "closed",
      last_message: "До свидания",
      last_message_at: "2026-12-06T10:00:00Z",
      contact: {
        id: "c-1",
        organization_id: "rakhat",
        display_name: "Марат Сериков",
        phone: "+77015550134",
        ig_username: null,
        language: "ru",
        last_filial: "Жетысу",
        pii_masked: false,
        created_at: "2026-12-06T09:00:00Z",
      },
    };
    let currentState: DialogDTO["state"] = "closed";

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = String(input);
        const method = init?.method ?? "GET";
        if (url.startsWith("/api/dialogs") && !url.includes("/dlg-closed-1")) {
          return jsonResponse({
            items: [{ ...closedDlg, state: currentState }],
            counts: {
              total: 1,
              bot: 0,
              need_operator: currentState === "need_operator" ? 1 : 0,
              night_callback: 0,
              closed_by_bot: 0,
              closed: currentState === "closed" ? 1 : 0,
            },
            need_operator_count: currentState === "need_operator" ? 1 : 0,
            page: { limit: 50, offset: 0, total: 1, has_more: false },
          });
        }
        if (url === "/api/dialogs/dlg-closed-1/messages" && method === "GET") {
          return jsonResponse({
            dialog: { ...closedDlg, state: currentState },
            messages: [],
          });
        }
        if (url === "/api/dialogs/dlg-closed-1/takeover" && method === "POST") {
          currentState = "need_operator";
          return jsonResponse({
            dialog: { ...closedDlg, state: "need_operator" },
            previous_state: "closed",
            bot_paused: true,
            paused_at: "2026-12-06T10:05:00Z",
          });
        }
        return jsonResponse({ error: "not found" }, 404);
      }),
    );

    render(
      <DialogsPage
        user={OPERATOR}
        searchQuery=""
        onBadgesSync={() => undefined}
      />,
    );

    expect(await screen.findByTestId("btn-reopen-dialog")).toHaveTextContent(
      "Открыть снова",
    );
    expect(screen.queryByText(/Взять диалог у бота/)).not.toBeInTheDocument();

    fireEvent.click(screen.getByTestId("btn-reopen-dialog"));
    expect(
      await screen.findByText(/Диалог снова открыт/),
    ).toBeInTheDocument();

    // Quick reply template inserts Russian phrase into textarea.
    fireEvent.click(screen.getByTestId("quick-reply-hello"));
    expect(screen.getByTestId("dialog-message-input")).toHaveValue(
      "Здравствуйте! Чем можем вам помочь?",
    );
  });

  it("renders human-friendly «Скоро» copy without ticket codes or DB table names on placeholders", () => {
    const { container } = render(<PlaceholderSection section="automation" />);
    expect(screen.getByText("Скоро")).toBeInTheDocument();
    expect(container.textContent).not.toMatch(/CRM-8|automation_rules|kb_items|audit_logs|scope =/);
  });
});
