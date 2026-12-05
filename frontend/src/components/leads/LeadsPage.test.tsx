import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { LeadsPage } from "./LeadsPage";
import type { LeadDetailDTO, LeadDTO, UserProfile } from "@/types/crm";

const OPERATOR_USER: UserProfile = {
  id: "00000000-0000-4000-8000-000000000101",
  organization_id: "rakhat",
  organization_name: "Клиника «Рахат»",
  email: "operator@rakhat.kz",
  full_name: "Оператор 1 (Айгерим)",
  role: "clinic_operator",
  pii_masked: false,
};

const SUPPORT_USER: UserProfile = {
  id: "00000000-0000-4000-8000-000000000105",
  organization_id: "topmd_internal",
  organization_name: "TopMD Health",
  email: "support@topmd.kz",
  full_name: "Поддержка TopMD",
  role: "topmd_support",
  pii_masked: true,
};

const LEAD_VOICE: LeadDTO = {
  id: "lead-1041",
  code: "L-1041",
  organization_id: "rakhat",
  contact_id: "contact-1041",
  channel: "voice",
  lead_type: "Ночной перезвон",
  status: "new",
  need: "Приём терапевта и ОАК утром (филиал Жетысу)",
  ai_summary: "Пациентка звонила ночью, просила запись к терапевту.",
  amount_kzt: 15000,
  assignee_label: "Бот",
  contact: {
    id: "contact-1041",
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
};

const LEAD_WA: LeadDTO = {
  id: "lead-1040",
  code: "L-1040",
  organization_id: "rakhat",
  contact_id: "contact-1040",
  channel: "wa",
  lead_type: "WhatsApp",
  status: "work",
  need: "УЗИ брюшной полости",
  ai_summary: "Спросил стоимость УЗИ и время приёма на субботу.",
  amount_kzt: 12000,
  assignee_label: "Оператор 1 (Айгерим)",
  contact: {
    id: "contact-1040",
    organization_id: "rakhat",
    display_name: "Ерлан Сериков",
    phone: "+77021112233",
    ig_username: null,
    language: "ru",
    last_filial: "Тлендиева",
    pii_masked: false,
    created_at: "2026-12-05T10:15:00Z",
  },
  created_at: "2026-12-05T10:15:00Z",
  updated_at: "2026-12-05T10:15:00Z",
};

function buildListResponse(items: LeadDTO[]) {
  const byStatus = {
    new: { count: 0, amount_kzt: 0 },
    work: { count: 0, amount_kzt: 0 },
    cb: { count: 0, amount_kzt: 0 },
    done: { count: 0, amount_kzt: 0 },
    nocall: { count: 0, amount_kzt: 0 },
    ref: { count: 0, amount_kzt: 0 },
  };
  let inWorkCount = 0;
  let inWorkAmount = 0;
  for (const item of items) {
    byStatus[item.status].count += 1;
    byStatus[item.status].amount_kzt += item.amount_kzt;
    if (item.status === "new" || item.status === "work" || item.status === "cb") {
      inWorkCount += 1;
      inWorkAmount += item.amount_kzt;
    }
  }
  return {
    items,
    aggregates: {
      total_count: items.length,
      in_work_count: inWorkCount,
      in_work_amount_kzt: inWorkAmount,
      by_status: byStatus,
    },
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

describe("LeadsPage: Kanban/List, filters, DnD, Drawer quick actions, 1C booking & PII reveal", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("switches Kanban/List, filters by WhatsApp, opens L-1041 drawer and takes it into work", async () => {
    let currentLeads: LeadDTO[] = [LEAD_VOICE, LEAD_WA];
    let lead1041Detail: LeadDetailDTO = {
      ...LEAD_VOICE,
      timeline: [
        {
          id: "ev-1",
          lead_id: LEAD_VOICE.id,
          actor_type: "bot",
          kind: "Звонок голосового агента",
          body: "Создана заявка по ночному звонку.",
          created_at: "2026-12-05T10:00:00Z",
        },
      ],
    };

    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";

      if (url.startsWith("/api/leads?") || url === "/api/leads") {
        if (url.includes("channel=wa")) {
          return jsonResponse(
            buildListResponse(currentLeads.filter((l) => l.channel === "wa")),
          );
        }
        return jsonResponse(buildListResponse(currentLeads));
      }

      if (url === "/api/leads/lead-1041" && method === "GET") {
        return jsonResponse(lead1041Detail);
      }

      if (url === "/api/leads/lead-1041/take" && method === "POST") {
        lead1041Detail = {
          ...lead1041Detail,
          status: "work",
          assignee_label: OPERATOR_USER.full_name,
          timeline: [
            ...lead1041Detail.timeline,
            {
              id: "ev-2",
              lead_id: LEAD_VOICE.id,
              actor_type: "operator",
              kind: "Взята в работу",
              body: "Оператор взял заявку в работу",
              created_at: "2026-12-05T11:00:00Z",
            },
          ],
        };
        currentLeads = currentLeads.map((l) =>
          l.id === "lead-1041"
            ? { ...l, status: "work", assignee_label: OPERATOR_USER.full_name }
            : l,
        );
        return jsonResponse(lead1041Detail);
      }

      return jsonResponse({}, 404);
    });

    vi.stubGlobal("fetch", fetchMock);
    const onBadgesSync = vi.fn();

    render(
      <LeadsPage
        user={OPERATOR_USER}
        searchQuery=""
        onBadgesSync={onBadgesSync}
      />,
    );

    // Wait for Kanban to render with both leads and sum
    await waitFor(() => {
      expect(screen.getByTestId("lead-card-L-1041")).toBeInTheDocument();
    });
    expect(screen.getByTestId("leads-in-work-amount")).toHaveTextContent(
      "27 000 ₸",
    );
    expect(within(screen.getByTestId("kanban-col-new")).getByText("L-1041")).toBeInTheDocument();

    // Switch to List view
    fireEvent.click(screen.getByRole("button", { name: "Список" }));
    expect(screen.getByTestId("leads-table")).toBeInTheDocument();
    expect(screen.getByTestId("lead-row-L-1041")).toBeInTheDocument();

    // Switch back to Kanban
    fireEvent.click(screen.getByRole("button", { name: "Канбан" }));
    expect(screen.getByTestId("leads-kanban")).toBeInTheDocument();

    // Filter by WhatsApp
    fireEvent.click(screen.getByRole("button", { name: "WhatsApp" }));
    await waitFor(() => {
      expect(screen.queryByTestId("lead-card-L-1041")).not.toBeInTheDocument();
      expect(screen.getByTestId("lead-card-L-1040")).toBeInTheDocument();
    });

    // Reset filter to All
    fireEvent.click(screen.getByRole("button", { name: "Все" }));
    await waitFor(() => {
      expect(screen.getByTestId("lead-card-L-1041")).toBeInTheDocument();
    });

    // Open L-1041 drawer
    fireEvent.click(screen.getByTestId("lead-card-L-1041"));
    await waitFor(() => {
      expect(screen.getByTestId("lead-drawer")).toBeInTheDocument();
      expect(
        screen.getByText("Итог разговора (ИИ-сводка)"),
      ).toBeInTheDocument();
    });

    // Click "Взять в работу"
    fireEvent.click(screen.getByRole("button", { name: "Взять в работу" }));

    await waitFor(() => {
      expect(screen.getByText("Взята в работу")).toBeInTheDocument();
      expect(
        within(screen.getByTestId("kanban-col-work")).getByTestId(
          "lead-card-L-1041",
        ),
      ).toBeInTheDocument();
    });
    expect(screen.getByTestId("kanban-sum-work")).toHaveTextContent("27 000 ₸");
    expect(screen.getByTestId("kanban-sum-new")).toHaveTextContent("0 ₸");
  });

  it("supports drag-and-drop stage change and 1C booking from drawer", async () => {
    let currentLeads: LeadDTO[] = [LEAD_VOICE];
    let detail: LeadDetailDTO = {
      ...LEAD_VOICE,
      timeline: [],
    };

    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";

      if (url === "/api/leads" && method === "GET") {
        return jsonResponse(buildListResponse(currentLeads));
      }
      if (url === "/api/leads/lead-1041" && method === "PATCH") {
        const body = JSON.parse(String(init?.body)) as { status: LeadDTO["status"] };
        currentLeads = currentLeads.map((l) =>
          l.id === "lead-1041" ? { ...l, status: body.status } : l,
        );
        detail = { ...detail, status: body.status };
        return jsonResponse(detail);
      }
      if (url === "/api/leads/lead-1041" && method === "GET") {
        return jsonResponse(detail);
      }
      if (url === "/api/1c/catalog") {
        return jsonResponse({
          branches: [{ id: "br-1", name: "Жетысу" }],
          doctors: [
            {
              id: "doc-therapist-01",
              name: "Ахметова Г.С.",
              specialty: "Терапевт",
              branch_id: "br-1",
              branch_name: "Жетысу",
              price_kzt: 15000,
              duration_min: 30,
            },
          ],
          timezone: "Asia/Almaty",
          source: "fixtures",
        });
      }
      if (url.startsWith("/api/1c/slots")) {
        return jsonResponse({
          doctor_id: "doc-therapist-01",
          doctor_name: "Ахметова Г.С.",
          date: "2026-12-06",
          timezone: "Asia/Almaty",
          slots: [
            { start: "10:00", end: "10:30", datetime: "2026-12-06T10:00:00+05:00", available: true },
          ],
        });
      }
      if (url === "/api/leads/lead-1041/book" && method === "POST") {
        detail = {
          ...detail,
          status: "done",
          external_ref: "1c-rakhat-20261206-1000",
          timeline: [
            {
              id: "ev-1c",
              lead_id: detail.id,
              actor_type: "operator",
              kind: "Запись в 1С",
              body: "Записано к Ахметова Г.С. на 10:00",
              created_at: "2026-12-05T12:00:00Z",
            },
          ],
        };
        currentLeads = currentLeads.map((l) =>
          l.id === "lead-1041"
            ? { ...l, status: "done", external_ref: "1c-rakhat-20261206-1000" }
            : l,
        );
        return jsonResponse({
          lead: detail,
          booking: { ok: true, externalRef: "1c-rakhat-20261206-1000" },
          audit_log: {
            id: "a-1",
            organization_id: "rakhat",
            user_id: OPERATOR_USER.id,
            action: "lead.book_1c",
            entity_type: "lead",
            entity_id: detail.id,
            created_at: "2026-12-05T12:00:00Z",
          },
        });
      }
      return jsonResponse({}, 404);
    });

    vi.stubGlobal("fetch", fetchMock);

    render(
      <LeadsPage user={OPERATOR_USER} searchQuery="" onBadgesSync={vi.fn()} />,
    );

    const card = await screen.findByTestId("lead-card-L-1041");
    const cbCol = screen.getByTestId("kanban-col-cb");

    const dataTransfer = {
      setData: vi.fn(),
      getData: vi.fn(() => "lead-1041"),
      effectAllowed: "move",
      dropEffect: "move",
    };

    fireEvent.dragStart(card, { dataTransfer });
    fireEvent.dragOver(cbCol, { dataTransfer });
    fireEvent.drop(cbCol, { dataTransfer });

    await waitFor(() => {
      expect(
        within(screen.getByTestId("kanban-col-cb")).getByTestId("lead-card-L-1041"),
      ).toBeInTheDocument();
    });

    // Open drawer and book in 1C
    fireEvent.click(screen.getByTestId("lead-card-L-1041"));
    await screen.findByTestId("lead-drawer");

    fireEvent.click(screen.getByRole("button", { name: "Записать в 1С" }));
    await screen.findByTestId("booking-1c-panel");
    await screen.findByRole("button", { name: "10:00" });

    fireEvent.click(
      screen.getByRole("button", { name: "Подтвердить запись в 1С" }),
    );

    await waitFor(() => {
      expect(
        screen.getByText(/Пациент записан в 1С \(1c-rakhat-20261206-1000\)/),
      ).toBeInTheDocument();
      expect(screen.getByText("Запись в 1С")).toBeInTheDocument();
    });
  });

  it("renders read-only PII masking for topmd_support and allows revealing PII with reason", async () => {
    const maskedLead: LeadDTO = {
      ...LEAD_VOICE,
      contact: {
        ...LEAD_VOICE.contact,
        display_name: "Пациент …0134",
        phone: "+7 ••• ••• 0134",
        pii_masked: true,
      },
    };

    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";

      if (url === "/api/leads") {
        return jsonResponse(buildListResponse([maskedLead]));
      }
      if (url === "/api/leads/lead-1041") {
        return jsonResponse({ ...maskedLead, timeline: [] });
      }
      if (url === "/api/contacts/contact-1041/reveal" && method === "POST") {
        return jsonResponse({
          contact: LEAD_VOICE.contact,
          audit_log: {
            id: "audit-1",
            organization_id: "rakhat",
            user_id: SUPPORT_USER.id,
            action: "pii.reveal_phone",
            entity_type: "contact",
            entity_id: "contact-1041",
            created_at: "2026-12-05T12:10:00Z",
          },
          reason: "Разбор звонка L-1041",
        });
      }
      return jsonResponse({}, 404);
    });

    vi.stubGlobal("fetch", fetchMock);

    render(
      <LeadsPage user={SUPPORT_USER} searchQuery="" onBadgesSync={vi.fn()} />,
    );

    await screen.findByTestId("lead-card-L-1041");
    expect(screen.queryByRole("button", { name: "Заявка" })).not.toBeInTheDocument();

    fireEvent.click(screen.getByTestId("lead-card-L-1041"));
    await screen.findByTestId("lead-drawer");

    expect(
      screen.queryByRole("button", { name: "Взять в работу" }),
    ).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Раскрыть PII" }));
    fireEvent.change(
      screen.getByLabelText(/Причина раскрытия/),
      { target: { value: "Разбор звонка L-1041" } },
    );
    fireEvent.click(
      screen.getByRole("button", { name: "Подтвердить раскрытие" }),
    );

    await waitFor(() => {
      expect(screen.getByText("Айгуль Нурланова")).toBeInTheDocument();
      expect(screen.getByText("+77015550134")).toBeInTheDocument();
      expect(screen.getByText(/pii\.reveal_phone/)).toBeInTheDocument();
    });
  });

  it("creates a lead via modal and surfaces deduplication notice when merged", async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";

      if (url === "/api/leads" && method === "GET") {
        return jsonResponse(buildListResponse([LEAD_VOICE]));
      }
      if (url === "/api/leads" && method === "POST") {
        return jsonResponse({
          ...LEAD_VOICE,
          timeline: [],
          deduplicated: true,
        });
      }
      if (url === "/api/leads/lead-1041" && method === "GET") {
        return jsonResponse({ ...LEAD_VOICE, timeline: [] });
      }
      return jsonResponse({}, 404);
    });

    vi.stubGlobal("fetch", fetchMock);

    render(
      <LeadsPage user={OPERATOR_USER} searchQuery="" onBadgesSync={vi.fn()} />,
    );

    await screen.findByTestId("lead-card-L-1041");
    fireEvent.click(screen.getByRole("button", { name: "Заявка" }));

    fireEvent.change(screen.getByLabelText("ФИО пациента *"), {
      target: { value: "Айгуль Нурланова" },
    });
    fireEvent.change(screen.getByLabelText("Телефон"), {
      target: { value: "+7 701 555 01 34" },
    });
    fireEvent.change(screen.getByLabelText("Запрос пациента *"), {
      target: { value: "Повторное обращение" },
    });

    fireEvent.click(screen.getByRole("button", { name: "Создать заявку" }));

    await waitFor(() => {
      expect(
        screen.getByText(/склеено с активной заявкой L-1041/),
      ).toBeInTheDocument();
    });
  });
});
