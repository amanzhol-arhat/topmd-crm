import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";

const DEMO_USER = {
  id: "00000000-0000-4000-8000-000000000101",
  organization_id: "rakhat",
  organization_name: "Клиника «Рахат»",
  email: "operator@rakhat.kz",
  full_name: "Оператор 1 (Айгерим)",
  role: "clinic_operator",
  pii_masked: false,
};

const DEMO_LEADS_RESPONSE = {
  items: [
    {
      id: "00000000-0000-4000-8000-000000000401",
      code: "L-1041",
      organization_id: "rakhat",
      contact_id: "00000000-0000-4000-8000-000000000301",
      channel: "voice",
      lead_type: "Ночной перезвон",
      status: "new",
      need: "Приём терапевта и ОАК утром (филиал Жетысу)",
      ai_summary: "Пациентка звонила в 22:40, просила перезвонить утром.",
      amount_kzt: 15000,
      assignee_label: "Бот",
      contact: {
        id: "00000000-0000-4000-8000-000000000301",
        organization_id: "rakhat",
        display_name: "Айгуль Нурланова",
        phone: "+77015550134",
        ig_username: null,
        language: "ru",
        last_filial: "Жетысу",
        pii_masked: false,
        created_at: "2026-12-05T10:00:00Z",
      },
      created_at: "2026-12-05T10:00:00Z",
      updated_at: "2026-12-05T10:00:00Z",
    },
  ],
  aggregates: {
    total_count: 1,
    in_work_count: 1,
    in_work_amount_kzt: 84500,
    by_status: {
      new: { count: 3, amount_kzt: 37500 },
      work: { count: 2, amount_kzt: 32000 },
      cb: { count: 2, amount_kzt: 15000 },
      done: { count: 1, amount_kzt: 22000 },
      nocall: { count: 1, amount_kzt: 8500 },
      ref: { count: 1, amount_kzt: 0 },
    },
  },
};

function jsonResponse(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
    text: async () => JSON.stringify(body),
  } as Response;
}

function createMemoryStorage(): Storage {
  const store = new Map<string, string>();
  return {
    get length() {
      return store.size;
    },
    clear() {
      store.clear();
    },
    getItem(key: string) {
      return store.has(key) ? (store.get(key) ?? null) : null;
    },
    key(index: number) {
      return Array.from(store.keys())[index] ?? null;
    },
    removeItem(key: string) {
      store.delete(key);
    },
    setItem(key: string, value: string) {
      store.set(key, String(value));
    },
  };
}

describe("App shell, login, navigation badges and v2 placeholders", () => {
  beforeEach(() => {
    window.history.replaceState(null, "", "/");
    Object.defineProperty(window, "localStorage", {
      value: createMemoryStorage(),
      configurable: true,
      writable: true,
    });
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("redirects unauthenticated user to /login and logs in into AppShell with live badges", async () => {
    let authed = false;

    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url === "/healthz") {
        return jsonResponse({
          status: "ok",
          source: "fixtures",
          timestamp: "2026-12-05T16:00:00Z",
          dependencies: {
            postgres: { status: "ok" },
            valkey: { status: "ok" },
          },
        });
      }
      if (url === "/api/auth/me") {
        return authed
          ? jsonResponse({ user: DEMO_USER })
          : jsonResponse({ error: "unauthorized" }, 401);
      }
      if (url === "/api/auth/login") {
        authed = true;
        return jsonResponse({ user: DEMO_USER });
      }
      if (url === "/api/auth/logout") {
        authed = false;
        return jsonResponse({ status: "ok" });
      }
      if (url.startsWith("/api/leads")) {
        return jsonResponse(DEMO_LEADS_RESPONSE);
      }
      if (url === "/api/tasks") {
        return jsonResponse({
          items: [
            {
              id: "t-1",
              organization_id: "rakhat",
              scope: "clinic",
              title: "Просроченный перезвон",
              assignee_label: "Оператор 1",
              due_at: "2020-01-01T10:00:00Z",
              is_done: false,
              created_at: "2020-01-01T09:00:00Z",
            },
            {
              id: "t-2",
              organization_id: "rakhat",
              scope: "clinic",
              title: "Выполненная задача",
              assignee_label: "Оператор 1",
              due_at: "2020-01-01T10:00:00Z",
              is_done: true,
              created_at: "2020-01-01T09:00:00Z",
            },
          ],
        });
      }
      if (url.startsWith("/api/dialogs")) {
        return jsonResponse({ items: [{ id: "d-1" }, { id: "d-2" }] });
      }
      return jsonResponse({}, 404);
    });

    vi.stubGlobal("fetch", fetchMock);

    render(<App />);

    // Unauthenticated redirects to /login
    await waitFor(() => {
      expect(screen.getByText("Вход в систему")).toBeInTheDocument();
    });
    expect(window.location.pathname).toBe("/login");
    expect(screen.getByText("Демо-данные")).toBeInTheDocument();

    // Submit login form
    fireEvent.click(screen.getByRole("button", { name: "Войти" }));

    await waitFor(() => {
      expect(screen.getByTestId("leads-kanban")).toBeInTheDocument();
    });

    // All 9 sidebar items are rendered
    for (const label of [
      "Заявки",
      "Диалоги",
      "Контакты",
      "Проекты",
      "Задачи",
      "Аналитика",
      "Автоматизация",
      "Документы",
      "База знаний",
    ]) {
      expect(screen.getByRole("button", { name: new RegExp(label) })).toBeInTheDocument();
    }

    // Live danger badges (bg-danger)
    await waitFor(() => {
      expect(screen.getByTestId("nav-badge-leads")).toHaveTextContent("3");
      expect(screen.getByTestId("nav-badge-tasks")).toHaveTextContent("1");
      expect(screen.getByTestId("nav-badge-dialogs")).toHaveTextContent("2");
    });

    // Header search + Demo badge + user
    expect(
      screen.getByPlaceholderText("пациент, телефон, врач, заявка"),
    ).toBeInTheDocument();
    expect(screen.getByText("Демо-данные")).toBeInTheDocument();
    expect(screen.getByText("Оператор 1 (Айгерим)")).toBeInTheDocument();

    // Navigate to v2 placeholder ("Автоматизация")
    fireEvent.click(screen.getByRole("button", { name: /Автоматизация/ }));
    expect(
      screen.getByText("Что войдёт в следующий этап (v2)"),
    ).toBeInTheDocument();
    expect(window.location.pathname).toBe("/automation");

    // Logout returns to /login
    fireEvent.click(screen.getByRole("button", { name: /Выйти/ }));
    await waitFor(() => {
      expect(screen.getByText("Вход в систему")).toBeInTheDocument();
    });
    expect(window.location.pathname).toBe("/login");
  });

  it("keeps a deep link /leads/L-1041 through login and opens that lead (CRM-25)", async () => {
    let authed = false;
    const leadDetailCalls: string[] = [];
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url === "/healthz") {
        // fixtures mode pre-fills the demo credentials in the login form
        return jsonResponse({ status: "ok", source: "fixtures", dependencies: {} });
      }
      if (url === "/api/auth/me") {
        return authed
          ? jsonResponse({ user: DEMO_USER })
          : jsonResponse({ error: "unauthorized" }, 401);
      }
      if (url === "/api/auth/login") {
        authed = true;
        return jsonResponse({ user: DEMO_USER });
      }
      if (url === "/api/leads/L-1041") {
        leadDetailCalls.push(url);
        return jsonResponse({ ...DEMO_LEADS_RESPONSE.items[0], timeline: [] });
      }
      if (url.startsWith("/api/leads")) {
        return jsonResponse(DEMO_LEADS_RESPONSE);
      }
      if (url === "/api/tasks") {
        return jsonResponse({ items: [] });
      }
      if (url.startsWith("/api/dialogs")) {
        return jsonResponse({ items: [] });
      }
      return jsonResponse({}, 404);
    });
    vi.stubGlobal("fetch", fetchMock);
    window.history.replaceState(null, "", "/leads/L-1041?view=list");

    render(<App />);

    await waitFor(() => {
      expect(screen.getByText("Вход в систему")).toBeInTheDocument();
    });
    expect(window.location.pathname).toBe("/login");
    expect(new URLSearchParams(window.location.search).get("next")).toBe(
      "/leads/L-1041?view=list",
    );

    fireEvent.click(screen.getByRole("button", { name: "Войти" }));

    expect(await screen.findByTestId("lead-drawer")).toBeInTheDocument();
    expect(`${window.location.pathname}${window.location.search}`).toBe(
      "/leads/L-1041?view=list",
    );
    expect(screen.getByTestId("leads-table")).toBeInTheDocument();
    expect(leadDetailCalls).toContain("/api/leads/L-1041");
  });

  it("ignores an external ?next= redirect after login", async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url === "/api/auth/me") return jsonResponse({ user: DEMO_USER });
      if (url.startsWith("/api/leads")) return jsonResponse(DEMO_LEADS_RESPONSE);
      if (url === "/api/tasks") return jsonResponse({ items: [] });
      if (url.startsWith("/api/dialogs")) return jsonResponse({ items: [] });
      return jsonResponse({}, 404);
    });
    vi.stubGlobal("fetch", fetchMock);
    window.history.replaceState(null, "", "/login?next=//evil.example/phish");

    render(<App />);

    await waitFor(() => {
      expect(window.location.pathname).toBe("/leads");
    });
    expect(window.location.search).toBe("");
  });

  it("updates leads list and displays live toast immediately on SSE lead.created and dialog.message", async () => {
    const listeners = new Map<string, Set<(e: Event) => void>>();

    class MockEventSource {
      static lastUrl = "";
      closed = false;

      constructor(url: string) {
        MockEventSource.lastUrl = url;
      }

      addEventListener(type: string, fn: (e: Event) => void) {
        if (!listeners.has(type)) {
          listeners.set(type, new Set());
        }
        listeners.get(type)?.add(fn);
      }

      removeEventListener(type: string, fn: (e: Event) => void) {
        listeners.get(type)?.delete(fn);
      }

      close() {
        this.closed = true;
      }
    }

    vi.stubGlobal("EventSource", MockEventSource);

    let leadsCallCount = 0;
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url === "/healthz") {
        return jsonResponse({
          status: "ok",
          source: "fixtures",
          timestamp: "2026-12-06T00:00:00Z",
          dependencies: {
            postgres: { status: "ok" },
            valkey: { status: "ok" },
          },
        });
      }
      if (url === "/api/auth/me") {
        return jsonResponse({ user: DEMO_USER });
      }
      if (url.startsWith("/api/leads")) {
        leadsCallCount++;
        if (leadsCallCount >= 3) {
          return jsonResponse({
            ...DEMO_LEADS_RESPONSE,
            items: [
              {
                ...DEMO_LEADS_RESPONSE.items[0],
                id: "00000000-0000-4000-8000-000000000499",
                code: "L-1042",
                channel: "wa",
                need: "Кардиолог из SSE",
                contact: {
                  ...DEMO_LEADS_RESPONSE.items[0].contact,
                  display_name: "Динара Сагынтаева",
                },
              },
              ...DEMO_LEADS_RESPONSE.items,
            ],
            aggregates: {
              ...DEMO_LEADS_RESPONSE.aggregates,
              by_status: {
                ...DEMO_LEADS_RESPONSE.aggregates.by_status,
                new: { count: 4, amount_kzt: 52000 },
              },
            },
          });
        }
        return jsonResponse(DEMO_LEADS_RESPONSE);
      }
      if (url === "/api/tasks") {
        return jsonResponse({ items: [] });
      }
      if (url.startsWith("/api/dialogs")) {
        return jsonResponse({}, 404);
      }
      return jsonResponse({}, 404);
    });

    vi.stubGlobal("fetch", fetchMock);

    render(<App />);

    await waitFor(() => {
      expect(screen.getByTestId("leads-kanban")).toBeInTheDocument();
    });
    expect(MockEventSource.lastUrl).toBe("/api/events/stream");

    // Emit SSE lead.created event (as pushed from Valkey Pub/Sub after webhook).
    const leadCreatedPayload = JSON.stringify({
      id: "evt-sse-1",
      type: "lead.created",
      organization_id: "rakhat",
      occurred_at: "2026-12-06T00:10:00Z",
      payload: {
        lead_id: "00000000-0000-4000-8000-000000000499",
        code: "L-1042",
        channel: "wa",
        lead_type: "Запись",
        status: "new",
        need: "Кардиолог из SSE",
        amount_kzt: 14500,
        assignee_label: "Бот",
        contact_name: "Динара Сагынтаева",
      },
    });
    act(() => {
      for (const fn of listeners.get("lead.created") ?? []) {
        fn(new MessageEvent("lead.created", { data: leadCreatedPayload }));
      }
    });

    await waitFor(() => {
      expect(screen.getByText("L-1042")).toBeInTheDocument();
      expect(screen.getByTestId("live-toast")).toHaveTextContent(
        "Новая заявка L-1042 (WhatsApp)",
      );
      expect(screen.getByTestId("nav-badge-leads")).toHaveTextContent("4");
    });

    vi.unstubAllGlobals();
  });

  it("silences routine clinic bell notifications and SSE toasts for topmd_support without leaking PII", async () => {
    const SUPPORT_USER = {
      id: "00000000-0000-4000-8000-000000000105",
      organization_id: "topmd_internal",
      organization_name: "TopMD",
      email: "support@topmd.kz",
      full_name: "Поддержка TopMD (Алишер)",
      role: "topmd_support",
      pii_masked: true,
    };

    const MASKED_LEADS_RESPONSE = {
      ...DEMO_LEADS_RESPONSE,
      items: [
        {
          ...DEMO_LEADS_RESPONSE.items[0],
          contact: {
            ...DEMO_LEADS_RESPONSE.items[0].contact,
            display_name: "Пациент …0134",
            phone: "+7 ••• ••• 0134",
            pii_masked: true,
          },
        },
      ],
    };

    const listeners = new Map<string, Set<(e: Event) => void>>();

    class SupportMockEventSource {
      static lastUrl = "";
      closed = false;

      constructor(url: string) {
        SupportMockEventSource.lastUrl = url;
      }

      addEventListener(type: string, fn: (e: Event) => void) {
        if (!listeners.has(type)) {
          listeners.set(type, new Set());
        }
        listeners.get(type)?.add(fn);
      }

      removeEventListener(type: string, fn: (e: Event) => void) {
        listeners.get(type)?.delete(fn);
      }

      close() {
        this.closed = true;
      }
    }

    vi.stubGlobal("EventSource", SupportMockEventSource);

    let leadsCalls = 0;
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url === "/healthz") {
        return jsonResponse({
          status: "ok",
          source: "fixtures",
          timestamp: "2026-12-06T00:00:00Z",
          dependencies: {
            postgres: { status: "ok" },
            valkey: { status: "ok" },
          },
        });
      }
      if (url === "/api/auth/me") {
        return jsonResponse({ user: SUPPORT_USER });
      }
      if (url.startsWith("/api/leads")) {
        leadsCalls++;
        return jsonResponse(MASKED_LEADS_RESPONSE);
      }
      if (url.startsWith("/api/dialogs")) {
        return jsonResponse({ items: [{ id: "d-1" }], need_operator_count: 1 });
      }
      return jsonResponse({}, 404);
    });

    vi.stubGlobal("fetch", fetchMock);

    render(<App />);

    await waitFor(() => {
      expect(screen.getByTestId("leads-kanban")).toBeInTheDocument();
    });

    // Bell badge must be hidden for topmd_support when there are no system errors
    // (routine clinic leads/dialogs counts must NOT trigger support notifications).
    expect(
      screen.queryByTestId("notifications-bell-badge"),
    ).not.toBeInTheDocument();

    // Open bell popover: must show empty system notifications, no routine clinic noise, no PII.
    fireEvent.click(screen.getByTestId("notifications-bell"));
    const popover = screen.getByTestId("notifications-popover");
    expect(popover).toHaveTextContent("Системные уведомления");
    expect(popover).toHaveTextContent("Системных уведомлений нет");
    expect(popover).not.toHaveTextContent("Новые заявки");
    expect(popover).not.toHaveTextContent("Диалоги: нужен оператор");
    expect(popover).not.toHaveTextContent("Айгуль Нурланова");
    expect(popover).not.toHaveTextContent("+77015550134");

    const callsBeforeSSE = leadsCalls;

    // Emit routine clinic SSE events (lead.created, dialog.message, dialog.state_changed).
    const eventsToEmit = [
      {
        type: "lead.created",
        data: JSON.stringify({
          id: "evt-sup-1",
          type: "lead.created",
          organization_id: "rakhat",
          occurred_at: "2026-12-06T00:10:00Z",
          payload: {
            lead_id: "00000000-0000-4000-8000-000000000499",
            code: "L-1042",
            channel: "wa",
            lead_type: "Запись",
            status: "new",
            need: "Консультация терапевта",
            amount_kzt: 15000,
            assignee_label: "Бот",
            contact_name: "Пациент …0134",
            contact_phone: "+7 ••• ••• 0134",
            pii_masked: true,
          },
        }),
      },
      {
        type: "dialog.message",
        data: JSON.stringify({
          id: "evt-sup-2",
          type: "dialog.message",
          organization_id: "rakhat",
          occurred_at: "2026-12-06T00:11:00Z",
          payload: {
            dialog_id: "00000000-0000-4000-8000-000000000601",
            channel: "wa",
            external_chat_id: "wa:••••",
            state: "need_operator",
            message_id: "m-sup-1",
            sender_type: "patient",
            body: "Здравствуйте, хочу записаться",
            contact_name: "Пациент …0134",
            pii_masked: true,
          },
        }),
      },
      {
        type: "dialog.state_changed",
        data: JSON.stringify({
          id: "evt-sup-3",
          type: "dialog.state_changed",
          organization_id: "rakhat",
          occurred_at: "2026-12-06T00:12:00Z",
          payload: {
            dialog_id: "00000000-0000-4000-8000-000000000601",
            channel: "wa",
            external_chat_id: "wa:••••",
            previous_state: "bot",
            state: "need_operator",
            contact_name: "Пациент …",
            pii_masked: true,
          },
        }),
      },
    ];

    act(() => {
      for (const ev of eventsToEmit) {
        for (const fn of listeners.get(ev.type) ?? []) {
          fn(new MessageEvent(ev.type, { data: ev.data }));
        }
      }
    });

    // Data still refreshes live via SSE, but ZERO toasts and ZERO bell notifications appear.
    await waitFor(() => {
      expect(leadsCalls).toBeGreaterThan(callsBeforeSSE);
    });
    expect(screen.queryByTestId("live-toast")).not.toBeInTheDocument();
    expect(
      screen.queryByTestId("notifications-bell-badge"),
    ).not.toBeInTheDocument();

    vi.unstubAllGlobals();
  });

  it("shows only system error alerts in bell for topmd_support when a dependency is degraded", async () => {
    const SUPPORT_USER = {
      id: "00000000-0000-4000-8000-000000000105",
      organization_id: "topmd_internal",
      organization_name: "TopMD",
      email: "support@topmd.kz",
      full_name: "Поддержка TopMD (Алишер)",
      role: "topmd_support",
      pii_masked: true,
    };

    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url === "/healthz") {
        return jsonResponse({
          status: "degraded",
          source: "fixtures",
          timestamp: "2026-12-06T00:00:00Z",
          dependencies: {
            postgres: { status: "ok" },
            valkey: { status: "error", error: "connection refused" },
          },
        });
      }
      if (url === "/api/auth/me") {
        return jsonResponse({ user: SUPPORT_USER });
      }
      if (url.startsWith("/api/leads")) {
        return jsonResponse(DEMO_LEADS_RESPONSE);
      }
      if (url.startsWith("/api/dialogs")) {
        return jsonResponse({ items: [{ id: "d-1" }], need_operator_count: 1 });
      }
      return jsonResponse({}, 404);
    });

    vi.stubGlobal("fetch", fetchMock);

    render(<App />);

    await waitFor(() => {
      expect(screen.getByTestId("notifications-bell-badge")).toHaveTextContent(
        "1",
      );
    });

    fireEvent.click(screen.getByTestId("notifications-bell"));
    const popover = screen.getByTestId("notifications-popover");
    expect(popover).toHaveTextContent("Сбой сервиса: valkey");
    expect(popover).not.toHaveTextContent("Новые заявки");
    expect(popover).not.toHaveTextContent("Диалоги: нужен оператор");

    // Clicking the system alert marks it as read and clears the bell badge.
    fireEvent.click(screen.getByTestId("system-notification-item"));
    expect(
      screen.queryByTestId("notifications-bell-badge"),
    ).not.toBeInTheDocument();
    expect(popover).toHaveTextContent("Системных уведомлений нет");

    vi.unstubAllGlobals();
  });

  it("marks bell notifications as read on click / mark-all, persists across reload, and re-alerts on new arrivals", async () => {
    let newLeadsCount = 3;
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url === "/healthz") {
        return jsonResponse({
          status: "ok",
          source: "fixtures",
          timestamp: "2026-12-06T00:00:00Z",
          dependencies: {
            postgres: { status: "ok" },
            valkey: { status: "ok" },
          },
        });
      }
      if (url === "/api/auth/me") {
        return jsonResponse({ user: DEMO_USER });
      }
      if (url.startsWith("/api/leads")) {
        return jsonResponse({
          ...DEMO_LEADS_RESPONSE,
          aggregates: {
            ...DEMO_LEADS_RESPONSE.aggregates,
            by_status: {
              ...DEMO_LEADS_RESPONSE.aggregates.by_status,
              new: { count: newLeadsCount, amount_kzt: 37500 },
            },
          },
        });
      }
      if (url === "/api/tasks") {
        return jsonResponse({
          items: [
            {
              id: "t-1",
              organization_id: "rakhat",
              scope: "clinic",
              title: "Просроченный перезвон",
              assignee_label: "Оператор 1",
              due_at: "2020-01-01T10:00:00Z",
              is_done: false,
              created_at: "2020-01-01T09:00:00Z",
            },
          ],
        });
      }
      if (url.startsWith("/api/dialogs")) {
        if (url.endsWith("/messages")) {
          return jsonResponse({
            dialog: {
              id: "d-1",
              organization_id: "rakhat",
              contact_id: DEMO_LEADS_RESPONSE.items[0].contact.id,
              channel: "wa",
              external_chat_id: "wa:+77015550134",
              state: "need_operator",
              last_message: "Здравствуйте",
              last_message_at: "2026-12-06T00:00:00Z",
              contact: DEMO_LEADS_RESPONSE.items[0].contact,
            },
            messages: [],
          });
        }
        return jsonResponse({
          items: [
            {
              id: "d-1",
              organization_id: "rakhat",
              contact_id: DEMO_LEADS_RESPONSE.items[0].contact.id,
              channel: "wa",
              external_chat_id: "wa:+77015550134",
              state: "need_operator",
              last_message: "Здравствуйте",
              last_message_at: "2026-12-06T00:00:00Z",
              contact: DEMO_LEADS_RESPONSE.items[0].contact,
            },
            {
              id: "d-2",
              organization_id: "rakhat",
              contact_id: DEMO_LEADS_RESPONSE.items[0].contact.id,
              channel: "ig",
              external_chat_id: "ig:@test",
              state: "need_operator",
              last_message: "Подскажите цену",
              last_message_at: "2026-12-06T00:01:00Z",
              contact: DEMO_LEADS_RESPONSE.items[0].contact,
            },
          ],
          counts: {
            total: 2,
            bot: 0,
            need_operator: 2,
            night_callback: 0,
            closed_by_bot: 0,
            closed: 0,
          },
          need_operator_count: 2,
        });
      }
      return jsonResponse({}, 404);
    });

    vi.stubGlobal("fetch", fetchMock);

    const { unmount } = render(<App />);

    // 3 new leads + 2 dialogs + 1 overdue task = 6 unread notifications
    await waitFor(() => {
      expect(screen.getByTestId("notifications-bell-badge")).toHaveTextContent("6");
      expect(screen.getByTestId("nav-badge-leads")).toHaveTextContent("3");
      expect(screen.getByTestId("nav-badge-dialogs")).toHaveTextContent("2");
      expect(screen.getByTestId("nav-badge-tasks")).toHaveTextContent("1");
    });

    // Click "Новые заявки" in bell -> clears both bell count and sidebar leads badge
    fireEvent.click(screen.getByTestId("notifications-bell"));
    const popover = screen.getByTestId("notifications-popover");
    fireEvent.click(screen.getByRole("button", { name: /Новые заявки/ }));

    await waitFor(() => {
      expect(screen.getByTestId("notifications-bell-badge")).toHaveTextContent("3");
    });
    expect(screen.queryByTestId("nav-badge-leads")).not.toBeInTheDocument();

    // Click "Диалоги" in sidebar -> clears both sidebar dialogs badge and bell count
    fireEvent.click(screen.getByRole("button", { name: /Диалоги/ }));
    await waitFor(() => {
      expect(screen.queryByTestId("nav-badge-dialogs")).not.toBeInTheDocument();
      expect(screen.getByTestId("notifications-bell-badge")).toHaveTextContent("1");
    });

    // Reopen popover: only overdue tasks left; click "Прочитать все" -> 0 unread everywhere
    fireEvent.click(screen.getByTestId("notifications-bell"));
    expect(screen.getByTestId("notifications-popover")).not.toHaveTextContent("Новые заявки");
    expect(screen.getByTestId("notifications-popover")).not.toHaveTextContent("Диалоги: нужен оператор");
    fireEvent.click(screen.getByRole("button", { name: /Прочитать все/ }));

    expect(screen.queryByTestId("notifications-bell-badge")).not.toBeInTheDocument();
    expect(screen.queryByTestId("nav-badge-tasks")).not.toBeInTheDocument();
    expect(screen.getByTestId("notifications-popover")).toHaveTextContent("Новых уведомлений нет");
    expect(popover).not.toBeInTheDocument();

    // Simulate reload (F5) with same counts -> still 0 unread in bell and sidebar
    unmount();
    const reload1 = render(<App />);
    await waitFor(() => {
      expect(screen.getByTestId("notifications-bell")).toBeInTheDocument();
    });
    expect(screen.queryByTestId("notifications-bell-badge")).not.toBeInTheDocument();
    expect(screen.queryByTestId("nav-badge-leads")).not.toBeInTheDocument();

    // Simulate reload when a brand new lead arrived (3 -> 4) -> both bell and sidebar badge show 1
    reload1.unmount();
    newLeadsCount = 4;
    render(<App />);
    await waitFor(() => {
      expect(screen.getByTestId("notifications-bell-badge")).toHaveTextContent("1");
      expect(screen.getByTestId("nav-badge-leads")).toHaveTextContent("1");
    });

    vi.unstubAllGlobals();
  });

  it("clears the sidebar leads badge when scrolling the Kanban board or clicking Заявки before badges finish loading", async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url === "/healthz") {
        return jsonResponse({
          status: "ok",
          source: "fixtures",
          timestamp: "2026-12-06T00:00:00Z",
          dependencies: {
            postgres: { status: "ok" },
            valkey: { status: "ok" },
          },
        });
      }
      if (url === "/api/auth/me") {
        return jsonResponse({ user: DEMO_USER });
      }
      if (url.startsWith("/api/leads")) {
        return jsonResponse(DEMO_LEADS_RESPONSE);
      }
      if (url === "/api/tasks") {
        return jsonResponse({ items: [] });
      }
      if (url.startsWith("/api/dialogs")) {
        return jsonResponse({ items: [], need_operator_count: 0 });
      }
      return jsonResponse({}, 404);
    });

    vi.stubGlobal("fetch", fetchMock);

    const { unmount } = render(<App />);

    await waitFor(() => {
      expect(screen.getByTestId("leads-kanban")).toBeInTheDocument();
      expect(screen.getByTestId("nav-badge-leads")).toHaveTextContent("3");
      expect(screen.getByTestId("notifications-bell-badge")).toHaveTextContent("3");
    });

    // Scrolling the Kanban board marks leads as viewed and clears both sidebar & bell badges.
    fireEvent.scroll(screen.getByTestId("leads-kanban"));

    expect(screen.queryByTestId("nav-badge-leads")).not.toBeInTheDocument();
    expect(screen.queryByTestId("notifications-bell-badge")).not.toBeInTheDocument();

    // Persists after reload.
    unmount();
    const reload = render(<App />);
    await waitFor(() => {
      expect(screen.getByTestId("leads-kanban")).toBeInTheDocument();
    });
    expect(screen.queryByTestId("nav-badge-leads")).not.toBeInTheDocument();

    // Clicking "Заявки" while badges are still loading (fresh storage) clears badge once loaded.
    reload.unmount();
    window.localStorage.clear();

    let resolveLeads!: (res: Response) => void;
    const delayedFetch = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url === "/healthz") {
        return jsonResponse({
          status: "ok",
          source: "fixtures",
          timestamp: "2026-12-06T00:00:00Z",
          dependencies: { postgres: { status: "ok" }, valkey: { status: "ok" } },
        });
      }
      if (url === "/api/auth/me") {
        return jsonResponse({ user: DEMO_USER });
      }
      if (url.startsWith("/api/leads")) {
        return new Promise<Response>((resolve) => {
          resolveLeads = resolve;
        });
      }
      if (url === "/api/tasks") {
        return jsonResponse({ items: [] });
      }
      if (url.startsWith("/api/dialogs")) {
        return jsonResponse({ items: [], need_operator_count: 0 });
      }
      return jsonResponse({}, 404);
    });

    vi.stubGlobal("fetch", delayedFetch);
    render(<App />);

    const leadsNavBtn = await screen.findByRole("button", { name: /Заявки/ });
    // Click "Заявки" before /api/leads has resolved.
    fireEvent.click(leadsNavBtn);

    await act(async () => {
      resolveLeads(jsonResponse(DEMO_LEADS_RESPONSE));
    });

    await waitFor(() => {
      expect(screen.queryByTestId("nav-badge-leads")).not.toBeInTheDocument();
      expect(screen.queryByTestId("notifications-bell-badge")).not.toBeInTheDocument();
    });

    vi.unstubAllGlobals();
  });
});
