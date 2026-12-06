import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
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
  beforeEach(() => {
    window.history.replaceState(null, "", "/leads");
  });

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

      if (url === "/api/leads/L-1041" && method === "GET") {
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
      if (url === "/api/leads/L-1041" && method === "GET") {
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
      if (url === "/api/leads/L-1041") {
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
      if (url === "/api/leads/L-1041" && method === "GET") {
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

  it("shows Cancel & Reschedule instead of Book 1C on booked lead, supports reschedule and cancel, and confirms manual done", async () => {
    const bookedLead: LeadDTO = {
      ...LEAD_VOICE,
      id: "lead-1031",
      code: "L-1031",
      status: "done",
      external_ref: "1c-rakhat-20261205-1031",
    };

    let currentLeads: LeadDTO[] = [bookedLead, LEAD_WA];
    let bookedDetail: LeadDetailDTO = {
      ...bookedLead,
      timeline: [
        {
          id: "ev-book-1",
          lead_id: bookedLead.id,
          actor_type: "operator",
          kind: "Запись в 1С",
          body: "Создана запись 1c-rakhat-20261205-1031",
          metadata: {
            external_ref: "1c-rakhat-20261205-1031",
            doctor_name: "Ибрагимов Арман Талгатович",
            branch_name: "Абая — Манаса",
            date: "2026-12-05",
            time: "14:00",
          },
          created_at: "2026-12-05T10:00:00Z",
        },
      ],
    };
    let waDetail: LeadDetailDTO = { ...LEAD_WA, timeline: [] };
    const captured: {
      cancelPayload: Record<string, unknown> | null;
      reschedulePayload: Record<string, unknown> | null;
      manualDonePayload: Record<string, unknown> | null;
    } = {
      cancelPayload: null,
      reschedulePayload: null,
      manualDonePayload: null,
    };

    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";

      if (url === "/api/leads" && method === "GET") {
        return jsonResponse(buildListResponse(currentLeads));
      }
      if (url === "/api/leads/L-1031" && method === "GET") {
        return jsonResponse(bookedDetail);
      }
      if (url === "/api/leads/L-1040" && method === "GET") {
        return jsonResponse(waDetail);
      }
      if (url === "/api/1c/catalog") {
        return jsonResponse({
          branches: [{ id: "zhetysu", name: "Жетысу" }],
          doctors: [
            {
              id: "doc-therapist-01",
              name: "Смирнова Елена Владимировна",
              specialty: "Терапевт",
              branch_id: "zhetysu",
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
          doctor_name: "Смирнова Елена Владимировна",
          date: "2026-12-07",
          timezone: "Asia/Almaty",
          slots: [
            { start: "11:00", end: "11:30", datetime: "2026-12-07T11:00:00+05:00", available: true },
          ],
        });
      }
      if (url === "/api/leads/lead-1031/booking/reschedule" && method === "POST") {
        captured.reschedulePayload = JSON.parse(String(init?.body)) as Record<string, unknown>;
        bookedDetail = {
          ...bookedDetail,
          status: "done",
          external_ref: "1c-rakhat-20261207-1052",
          timeline: [
            ...bookedDetail.timeline,
            {
              id: "ev-reschedule",
              lead_id: bookedDetail.id,
              actor_type: "operator",
              kind: "Перенос записи в 1С",
              body: "Перенесена запись в 1С: отменена 1c-rakhat-20261205-1031, создана 1c-rakhat-20261207-1052",
              created_at: "2026-12-06T11:00:00Z",
            },
          ],
        };
        currentLeads = currentLeads.map((l) =>
          l.id === "lead-1031"
            ? { ...l, status: "done", external_ref: "1c-rakhat-20261207-1052" }
            : l,
        );
        return jsonResponse({
          lead: bookedDetail,
          cancellation: { ok: true, appointmentId: "1c-rakhat-20261205-1031", status: "cancelled" },
          booking: { ok: true, externalRef: "1c-rakhat-20261207-1052" },
          previous_external_ref: "1c-rakhat-20261205-1031",
          audit_log: {
            id: "a-res",
            organization_id: "rakhat",
            user_id: OPERATOR_USER.id,
            action: "lead.reschedule_1c",
            entity_type: "lead",
            entity_id: bookedDetail.id,
            created_at: "2026-12-06T11:00:00Z",
          },
        });
      }
      if (url === "/api/leads/lead-1031/booking/cancel" && method === "POST") {
        captured.cancelPayload = JSON.parse(String(init?.body)) as Record<string, unknown>;
        const nextStatus =
          (captured.cancelPayload.target_status as LeadDTO["status"] | undefined) ?? "work";
        bookedDetail = {
          ...bookedDetail,
          status: nextStatus,
          external_ref: null,
          timeline: [
            ...bookedDetail.timeline,
            {
              id: "ev-cancel",
              lead_id: bookedDetail.id,
              actor_type: "operator",
              kind: "Отмена записи в 1С",
              body: "Отменена запись в 1С (ref: 1c-rakhat-20261207-1052)",
              created_at: "2026-12-06T11:15:00Z",
            },
          ],
        };
        currentLeads = currentLeads.map((l) =>
          l.id === "lead-1031"
            ? { ...l, status: nextStatus, external_ref: null }
            : l,
        );
        return jsonResponse({
          lead: bookedDetail,
          cancellation: { ok: true, appointmentId: "1c-rakhat-20261207-1052", status: "cancelled" },
          cancelled_external_ref: "1c-rakhat-20261207-1052",
          audit_log: {
            id: "a-cancel",
            organization_id: "rakhat",
            user_id: OPERATOR_USER.id,
            action: "lead.cancel_1c",
            entity_type: "lead",
            entity_id: bookedDetail.id,
            created_at: "2026-12-06T11:15:00Z",
          },
        });
      }
      if (url === "/api/leads/lead-1040/done" && method === "POST") {
        captured.manualDonePayload = JSON.parse(String(init?.body)) as Record<string, unknown>;
        waDetail = { ...waDetail, status: "done" };
        currentLeads = currentLeads.map((l) =>
          l.id === "lead-1040" ? { ...l, status: "done" } : l,
        );
        return jsonResponse(waDetail);
      }
      return jsonResponse({}, 404);
    });

    vi.stubGlobal("fetch", fetchMock);

    render(
      <LeadsPage user={OPERATOR_USER} searchQuery="" onBadgesSync={vi.fn()} />,
    );

    // 1. Open booked lead L-1031: "Перенести" and "Отменить запись" shown, "Записать в 1С" hidden
    fireEvent.click(await screen.findByTestId("lead-card-L-1031"));
    await screen.findByTestId("active-1c-booking");
    expect(screen.queryByRole("button", { name: "Записать в 1С" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Записан вне 1С" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Перенести" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Отменить запись" })).toBeInTheDocument();

    // 2. Reschedule via drawer panel
    fireEvent.click(screen.getByRole("button", { name: "Перенести" }));
    await screen.findByTestId("booking-1c-panel");
    await screen.findByRole("button", { name: "11:00" });
    fireEvent.change(screen.getByLabelText("Причина переноса (опционально)"), {
      target: { value: "Пациент попросил перенести" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Подтвердить перенос" }));

    await waitFor(() => {
      expect(
        screen.getByText(/Запись перенесена в 1С \(1c-rakhat-20261205-1031 → 1c-rakhat-20261207-1052\)/),
      ).toBeInTheDocument();
      expect(screen.getByText("Перенос записи в 1С")).toBeInTheDocument();
    });
    expect(captured.reschedulePayload?.reason).toBe("Пациент попросил перенести");

    // 3. Leaving "Записан" stage opens confirmation dialog offering to cancel 1C booking
    const drawer = screen.getByTestId("lead-drawer");
    fireEvent.click(within(drawer).getByRole("button", { name: "Перезвонить" }));
    const confirmLeave = await screen.findByTestId("confirm-leave-done-dialog");
    expect(
      within(confirmLeave).getByText(/У заявки есть активная запись в 1С/),
    ).toBeInTheDocument();
    fireEvent.change(
      within(confirmLeave).getByLabelText(/Причина отмены записи в 1С/),
      { target: { value: "Передумал приходить" } },
    );
    fireEvent.click(
      within(confirmLeave).getByRole("button", {
        name: "Отменить запись в 1С и сменить этап",
      }),
    );

    await waitFor(() => {
      expect(screen.getByText("Отмена записи в 1С")).toBeInTheDocument();
      expect(screen.getByRole("button", { name: "Записать в 1С" })).toBeInTheDocument();
    });
    expect(captured.cancelPayload).toEqual({
      reason: "Передумал приходить",
      target_status: "cb",
    });

    // 4. Close L-1031 drawer, open unbooked lead L-1040, test "Записан вне 1С" with confirmation
    fireEvent.click(screen.getByRole("button", { name: "Закрыть карточку" }));
    fireEvent.click(screen.getByTestId("lead-card-L-1040"));
    await screen.findByTestId("lead-drawer");

    fireEvent.click(screen.getByRole("button", { name: "Записан вне 1С" }));
    const manualDialog = await screen.findByTestId("manual-done-dialog");
    expect(captured.manualDonePayload).toBeNull();
    fireEvent.change(within(manualDialog).getByLabelText(/Комментарий/), {
      target: { value: "Записан в регистратуре" },
    });
    fireEvent.click(
      within(manualDialog).getByRole("button", {
        name: "Подтвердить «Записан вне 1С»",
      }),
    );

    await waitFor(() => {
      expect(
        screen.getByText("Статус изменён на «Записан» (вне 1С)"),
      ).toBeInTheDocument();
    });
    expect(captured.manualDonePayload).toEqual({ note: "Записан в регистратуре" });
  });

  it("asks confirmation with 1C cancel option when dragging a booked lead out of Done column", async () => {
    const bookedLead: LeadDTO = {
      ...LEAD_VOICE,
      id: "lead-1031",
      code: "L-1031",
      status: "done",
      external_ref: "1c-rakhat-20261205-1031",
    };
    let currentLeads: LeadDTO[] = [bookedLead];
    let patchCalls = 0;
    let cancelCalls = 0;

    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";

      if (url === "/api/leads" && method === "GET") {
        return jsonResponse(buildListResponse(currentLeads));
      }
      if (url === "/api/leads/lead-1031" && method === "PATCH") {
        patchCalls += 1;
        return jsonResponse({ ...bookedLead, status: "work", timeline: [] });
      }
      if (url === "/api/leads/lead-1031/booking/cancel" && method === "POST") {
        cancelCalls += 1;
        currentLeads = [{ ...bookedLead, status: "work", external_ref: null }];
        return jsonResponse({
          lead: { ...currentLeads[0], timeline: [] },
          cancellation: { ok: true, status: "cancelled" },
          cancelled_external_ref: "1c-rakhat-20261205-1031",
          audit_log: {
            id: "a-1",
            organization_id: "rakhat",
            user_id: OPERATOR_USER.id,
            action: "lead.cancel_1c",
            entity_type: "lead",
            entity_id: bookedLead.id,
            created_at: "2026-12-06T12:00:00Z",
          },
        });
      }
      return jsonResponse({}, 404);
    });

    vi.stubGlobal("fetch", fetchMock);

    render(
      <LeadsPage user={OPERATOR_USER} searchQuery="" onBadgesSync={vi.fn()} />,
    );

    const card = await screen.findByTestId("lead-card-L-1031");
    const workCol = screen.getByTestId("kanban-col-work");
    const dataTransfer = {
      setData: vi.fn(),
      getData: vi.fn(() => "lead-1031"),
      effectAllowed: "move",
      dropEffect: "move",
    };

    fireEvent.dragStart(card, { dataTransfer });
    fireEvent.dragOver(workCol, { dataTransfer });
    fireEvent.drop(workCol, { dataTransfer });

    const confirmDialog = await screen.findByTestId("confirm-leave-done-dialog");
    expect(patchCalls).toBe(0);

    fireEvent.click(
      within(confirmDialog).getByRole("button", {
        name: "Отменить запись в 1С и сменить этап",
      }),
    );

    await waitFor(() => {
      expect(cancelCalls).toBe(1);
      expect(
        within(screen.getByTestId("kanban-col-work")).getByTestId("lead-card-L-1031"),
      ).toBeInTheDocument();
    });
    expect(patchCalls).toBe(0);
  });
});

describe("LeadsPage: deep links and screen state in the URL (CRM-25)", () => {
  const detail1041: LeadDetailDTO = { ...LEAD_VOICE, timeline: [] };

  function stubLeadsApi() {
    const calls: string[] = [];
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      calls.push(url);
      if (url.startsWith("/api/leads?") || url === "/api/leads") {
        const items = url.includes("channel=wa")
          ? [LEAD_WA]
          : [LEAD_VOICE, LEAD_WA];
        return jsonResponse(buildListResponse(items));
      }
      if (url === "/api/leads/L-1041") {
        return jsonResponse(detail1041);
      }
      return jsonResponse({ error: "not found" }, 404);
    });
    vi.stubGlobal("fetch", fetchMock);
    return calls;
  }

  function renderPage() {
    return render(
      <LeadsPage user={OPERATOR_USER} searchQuery="" onBadgesSync={vi.fn()} />,
    );
  }

  beforeEach(() => {
    window.history.replaceState(null, "", "/leads");
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("opens the lead drawer from /leads/L-1041 and returns to /leads on close", async () => {
    const calls = stubLeadsApi();
    window.history.replaceState(null, "", "/leads/L-1041");
    renderPage();

    const drawer = await screen.findByTestId("lead-drawer");
    expect(
      await within(drawer).findByRole("heading", { name: "L-1041" }),
    ).toBeInTheDocument();
    expect(calls).toContain("/api/leads/L-1041");

    fireEvent.click(within(drawer).getByRole("button", { name: "Закрыть карточку" }));
    await waitFor(() => {
      expect(screen.queryByTestId("lead-drawer")).not.toBeInTheDocument();
    });
    expect(window.location.pathname).toBe("/leads");
  });

  it("links from the lead drawer to the patient card (/contacts/:id)", async () => {
    stubLeadsApi();
    window.history.replaceState(null, "", "/leads/L-1041");
    const { unmount } = renderPage();

    const drawer = await screen.findByTestId("lead-drawer");
    const link = await within(drawer).findByRole("button", { name: "Карточка пациента" });
    // In the app the section switch unmounts LeadsPage; do the same here right after navigating.
    act(() => {
      fireEvent.click(link);
      unmount();
    });
    expect(window.location.pathname).toBe("/contacts/contact-1041");
  });

  it("puts the opened lead into the URL and closes it on browser Back", async () => {
    stubLeadsApi();
    renderPage();

    fireEvent.click(await screen.findByTestId("lead-card-L-1041"));
    await screen.findByTestId("lead-drawer");
    expect(window.location.pathname).toBe("/leads/L-1041");

    // Browser "Back": the history entry before opening the card is /leads.
    act(() => {
      window.history.replaceState(null, "", "/leads");
      window.dispatchEvent(new PopStateEvent("popstate"));
    });
    await waitFor(() => {
      expect(screen.queryByTestId("lead-drawer")).not.toBeInTheDocument();
    });

    // Browser "Forward" reopens it.
    act(() => {
      window.history.replaceState(null, "", "/leads/L-1041");
      window.dispatchEvent(new PopStateEvent("popstate"));
    });
    expect(await screen.findByTestId("lead-drawer")).toBeInTheDocument();
  });

  it("restores list view and channel filter from the URL and writes changes back", async () => {
    const calls = stubLeadsApi();
    window.history.replaceState(null, "", "/leads?view=list&channel=wa");
    renderPage();

    expect(await screen.findByTestId("leads-table")).toBeInTheDocument();
    expect(screen.queryByTestId("leads-kanban")).not.toBeInTheDocument();
    expect(await screen.findByTestId("lead-row-L-1040")).toBeInTheDocument();
    expect(screen.queryByTestId("lead-row-L-1041")).not.toBeInTheDocument();
    expect(calls.some((u) => u.includes("channel=wa"))).toBe(true);

    fireEvent.click(screen.getByRole("button", { name: "Канбан" }));
    expect(await screen.findByTestId("leads-kanban")).toBeInTheDocument();
    expect(window.location.search).toBe("?channel=wa");

    fireEvent.click(screen.getByRole("button", { name: "Все" }));
    await waitFor(() => expect(window.location.search).toBe(""));

    fireEvent.click(screen.getByRole("button", { name: "Список" }));
    expect(await screen.findByTestId("leads-table")).toBeInTheDocument();
    expect(window.location.search).toBe("?view=list");

    // Opening a card keeps the list state in the URL.
    fireEvent.click(await screen.findByTestId("lead-row-L-1041"));
    await screen.findByTestId("lead-drawer");
    expect(`${window.location.pathname}${window.location.search}`).toBe(
      "/leads/L-1041?view=list",
    );
  });

  it("shows «Заявка не найдена» for an unknown or foreign lead code", async () => {
    stubLeadsApi();
    window.history.replaceState(null, "", "/leads/L-9999");
    renderPage();

    const notFound = await screen.findByTestId("lead-not-found");
    expect(within(notFound).getByText("Заявка не найдена")).toBeInTheDocument();
    expect(within(notFound).getByText(/L-9999/)).toBeInTheDocument();

    fireEvent.click(within(notFound).getByRole("button", { name: "К списку заявок" }));
    await waitFor(() => {
      expect(screen.queryByTestId("lead-drawer")).not.toBeInTheDocument();
    });
    expect(window.location.pathname).toBe("/leads");
  });

  it("creates a task bound to the lead from LeadDrawer «Задача» button (CRM-20)", async () => {
    let createdPayload: Record<string, unknown> | null = null;
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url.startsWith("/api/leads?") || url === "/api/leads") {
        return jsonResponse(buildListResponse([LEAD_VOICE]));
      }
      if (url === "/api/leads/L-1041" || url === `/api/leads/${LEAD_VOICE.id}`) {
        return jsonResponse(detail1041);
      }
      if (url === "/api/projects") {
        return jsonResponse({ items: [] });
      }
      if (url === "/api/users") {
        return jsonResponse({
          items: [
            {
              id: OPERATOR_USER.id,
              organization_id: "rakhat",
              email: OPERATOR_USER.email,
              full_name: OPERATOR_USER.full_name,
              role: "clinic_operator",
              is_active: true,
              must_change_password: false,
              created_at: "2026-12-05T10:00:00Z",
            },
          ],
        });
      }
      if (url === "/api/tasks" && method === "POST") {
        createdPayload = JSON.parse(String(init?.body ?? "{}")) as Record<string, unknown>;
        return jsonResponse(
          {
            id: "task-from-lead-1",
            organization_id: "rakhat",
            lead_id: LEAD_VOICE.id,
            lead_code: LEAD_VOICE.code,
            scope: "clinic",
            title: createdPayload.title,
            assignee_id: OPERATOR_USER.id,
            assignee_label: OPERATOR_USER.full_name,
            is_done: false,
            created_at: "2026-12-06T12:00:00Z",
          },
          201,
        );
      }
      return jsonResponse({}, 404);
    });
    vi.stubGlobal("fetch", fetchMock);

    window.history.replaceState(null, "", "/leads/L-1041");
    renderPage();

    const drawer = await screen.findByTestId("lead-drawer");
    const taskBtn = await within(drawer).findByTestId("lead-create-task-btn");
    fireEvent.click(taskBtn);

    const dialog = await screen.findByRole("dialog", { name: "Новая задача" });
    expect(within(dialog).getByTestId("create-task-linked-lead")).toHaveTextContent(
      "L-1041",
    );
    fireEvent.click(within(dialog).getByRole("button", { name: "Создать задачу" }));

    await waitFor(() => {
      expect(createdPayload).toMatchObject({
        lead_id: LEAD_VOICE.id,
        title: "Перезвонить по заявке L-1041",
      });
    });
    expect(
      await within(drawer).findByText(/Создана задача.*по заявке L-1041/),
    ).toBeInTheDocument();
  });
});
