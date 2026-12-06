import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ContactsPage } from "./ContactsPage";
import { buildContactPatch, describeContactChange } from "./contactUtils";
import type {
  ContactDetailDTO,
  ContactListItemDTO,
  LeadDTO,
  UserProfile,
} from "@/types/crm";

const OPERATOR: UserProfile = {
  id: "00000000-0000-4000-8000-000000000101",
  organization_id: "rakhat",
  organization_name: "Клиника «Рахат»",
  email: "operator@rakhat.kz",
  full_name: "Оператор 1 (Айгерим)",
  role: "clinic_operator",
  pii_masked: false,
};

const SUPPORT: UserProfile = {
  ...OPERATOR,
  id: "00000000-0000-4000-8000-000000000105",
  organization_id: "topmd_internal",
  role: "topmd_support",
  pii_masked: true,
};

const TEAM: UserProfile = { ...OPERATOR, organization_id: "topmd_internal", role: "topmd_team" };

const AIGUL_ID = "00000000-0000-4000-8000-000000000301";

const AIGUL: ContactListItemDTO = {
  id: AIGUL_ID,
  organization_id: "rakhat",
  display_name: "Айгуль Нурланова",
  phone: "+77015550134",
  ig_username: null,
  language: "ru",
  last_filial: "Жетысу",
  pii_masked: false,
  created_at: "2026-12-01T10:00:00Z",
  leads_count: 2,
  last_lead_at: "2026-12-05T10:00:00Z",
};

const ARUZHAN: ContactListItemDTO = {
  ...AIGUL,
  id: "00000000-0000-4000-8000-000000000302",
  display_name: "Аружан К.",
  phone: null,
  ig_username: "@aru_k",
  leads_count: 1,
};

const LEAD_1041: LeadDTO = {
  id: "00000000-0000-4000-8000-000000000401",
  code: "L-1041",
  organization_id: "rakhat",
  contact_id: AIGUL_ID,
  channel: "voice",
  lead_type: "Ночной перезвон",
  status: "new",
  need: "Приём терапевта",
  ai_summary: "",
  amount_kzt: 15000,
  assignee_label: "Бот",
  contact: AIGUL,
  created_at: "2026-12-05T10:00:00Z",
  updated_at: "2026-12-05T10:00:00Z",
};

function aigulCard(overrides: Partial<ContactDetailDTO> = {}): ContactDetailDTO {
  return {
    ...AIGUL,
    leads: [LEAD_1041, { ...LEAD_1041, id: "l-1039", code: "L-1039", status: "done", need: "Чек-ап" }],
    dialogs: [
      {
        id: "d-1",
        channel: "wa",
        state: "bot",
        last_message: "Здравствуйте, хочу записаться",
        last_message_at: "2026-12-05T09:00:00Z",
        lead_code: "L-1039",
      },
    ],
    bookings: [
      {
        id: "b-1",
        lead_id: "l-1039",
        lead_code: "L-1039",
        action: "lead.book_1c",
        kind: "Запись в 1С",
        body: "Записана к терапевту",
        external_ref: "1c-rakhat-1039",
        doctor_name: "Иванов И.И.",
        branch_name: "Жетысу",
        date: "2026-12-07",
        time: "10:00",
        created_at: "2026-12-05T08:00:00Z",
      },
    ],
    history: [],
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

type FetchCall = { url: string; method: string; body: unknown };

function stubFetch(handler: (call: FetchCall) => Response) {
  const calls: FetchCall[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const call = {
        url: String(input),
        method: init?.method ?? "GET",
        body: init?.body ? JSON.parse(String(init.body)) : undefined,
      };
      calls.push(call);
      return handler(call);
    }),
  );
  return calls;
}

describe("contactUtils", () => {
  it("builds a PATCH with only changed, trimmed fields", () => {
    const initial = {
      display_name: "Айгуль Нурланова",
      phone: "+77015550134",
      ig_username: "",
      language: "ru",
      last_filial: "Жетысу",
    };
    expect(buildContactPatch(initial, { ...initial })).toEqual({});
    expect(
      buildContactPatch(initial, {
        ...initial,
        display_name: " Айгуль Нурланқызы ",
        last_filial: "",
      }),
    ).toEqual({ display_name: "Айгуль Нурланқызы", last_filial: "" });
  });

  it("describes history changes, hiding masked PII", () => {
    expect(describeContactChange({ field: "display_name", from: "А", to: "Б" })).toBe("Имя: А → Б");
    expect(describeContactChange({ field: "language", from: "ru", to: "kk" })).toBe("Язык: Русский → Қазақша");
    expect(describeContactChange({ field: "last_filial", from: null, to: "Жетысу" })).toBe("Филиал: — → Жетысу");
    expect(
      describeContactChange({ field: "phone", from: null, to: null, masked: true }),
    ).toBe("Телефон изменено (скрыто)");
  });
});

describe("ContactsPage", () => {
  beforeEach(() => {
    window.history.replaceState(null, "", "/contacts");
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("lists clinic patients, searches by phone and opens the card at /contacts/:id", async () => {
    const calls = stubFetch(({ url }) => {
      if (url.startsWith("/api/contacts?q=")) return jsonResponse({ items: [AIGUL] });
      if (url === "/api/contacts") return jsonResponse({ items: [AIGUL, ARUZHAN] });
      if (url === `/api/contacts/${AIGUL_ID}`) return jsonResponse(aigulCard());
      return jsonResponse({ error: "unexpected" }, 500);
    });

    const { rerender } = render(<ContactsPage user={OPERATOR} searchQuery="" />);
    expect(await screen.findAllByTestId("contact-row")).toHaveLength(2);
    expect(screen.getByText("Айгуль Нурланова")).toBeInTheDocument();
    expect(screen.getByText("@aru_k")).toBeInTheDocument();

    rerender(<ContactsPage user={OPERATOR} searchQuery="8 701 555 01 34" />);
    await waitFor(() => {
      expect(screen.getAllByTestId("contact-row")).toHaveLength(1);
    });
    expect(calls.some((c) => c.url === "/api/contacts?q=8+701+555+01+34")).toBe(true);
    expect(screen.getByTestId("contacts-summary")).toHaveTextContent("Найдено по запросу «8 701 555 01 34»: 1");

    fireEvent.click(screen.getByText("Айгуль Нурланова"));
    expect(window.location.pathname).toBe(`/contacts/${AIGUL_ID}`);

    const leads = await screen.findAllByTestId("contact-lead");
    expect(leads).toHaveLength(2);
    expect(screen.getByTestId("contact-booking")).toHaveTextContent("Иванов И.И.");
    expect(screen.getByTestId("contact-booking")).toHaveTextContent("ref: 1c-rakhat-1039");
    expect(screen.getByTestId("contact-dialog")).toHaveTextContent("Здравствуйте, хочу записаться");

    // Lead row leads to the lead card.
    fireEvent.click(leads[0]);
    expect(window.location.pathname).toBe("/leads/L-1041");
  });

  it("corrects a typo in the patient's name and shows the change in history", async () => {
    window.history.replaceState(null, "", `/contacts/${AIGUL_ID}`);
    let card = aigulCard();
    const calls = stubFetch(({ url, method, body }) => {
      if (url === `/api/contacts/${AIGUL_ID}` && method === "PATCH") {
        const patch = body as { display_name?: string };
        card = {
          ...card,
          display_name: patch.display_name ?? card.display_name,
          history: [
            {
              id: "h-1",
              kind: "contact.update",
              actor_name: "Оператор 1 (Айгерим)",
              changes: [{ field: "display_name", from: "Айгуль Нурланова", to: patch.display_name ?? "" }],
              created_at: "2026-12-06T10:00:00Z",
            },
          ],
        };
        return jsonResponse(card);
      }
      if (url === `/api/contacts/${AIGUL_ID}`) return jsonResponse(card);
      return jsonResponse({ error: "unexpected" }, 500);
    });

    render(<ContactsPage user={OPERATOR} searchQuery="" />);
    fireEvent.click(await screen.findByRole("button", { name: /Исправить данные/ }));

    const form = screen.getByRole("form", { name: "Редактирование данных пациента" });
    fireEvent.change(within(form).getByLabelText(/Имя пациента/), {
      target: { value: "Айгуль Нурланқызы" },
    });
    fireEvent.click(within(form).getByRole("button", { name: "Сохранить" }));

    expect(await screen.findByRole("status")).toHaveTextContent("изменение записано в историю");
    expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent("Айгуль Нурланқызы");
    expect(screen.getByTestId("contact-history-event")).toHaveTextContent(
      "Имя: Айгуль Нурланова → Айгуль Нурланқызы",
    );

    const patchCall = calls.find((c) => c.method === "PATCH");
    expect(patchCall?.body).toEqual({ display_name: "Айгуль Нурланқызы" });
  });

  it("shows the API validation error next to the form and keeps it open", async () => {
    window.history.replaceState(null, "", `/contacts/${AIGUL_ID}`);
    stubFetch(({ url, method }) => {
      if (method === "PATCH") {
        return jsonResponse(
          { error: "Пациент с таким телефоном или Instagram уже есть в базе клиники", code: "contact_conflict" },
          409,
        );
      }
      if (url === `/api/contacts/${AIGUL_ID}`) return jsonResponse(aigulCard());
      return jsonResponse({ error: "unexpected" }, 500);
    });

    render(<ContactsPage user={OPERATOR} searchQuery="" />);
    fireEvent.click(await screen.findByRole("button", { name: /Исправить данные/ }));
    const form = screen.getByRole("form", { name: "Редактирование данных пациента" });
    fireEvent.change(within(form).getByLabelText("Телефон"), { target: { value: "+77015550999" } });
    fireEvent.click(within(form).getByRole("button", { name: "Сохранить" }));

    expect(await within(form).findByRole("alert")).toHaveTextContent("уже есть в базе клиники");
    expect(within(form).getByLabelText("Телефон")).toHaveAttribute("aria-invalid", "true");
  });

  it("explains a missing or foreign patient by direct link", async () => {
    window.history.replaceState(null, "", "/contacts/00000000-0000-4000-8000-000000000311");
    stubFetch(() => jsonResponse({ error: "not found" }, 404));

    render(<ContactsPage user={OPERATOR} searchQuery="" />);
    expect(await screen.findByRole("alert")).toHaveTextContent("Пациент не найден");
    expect(screen.queryByRole("button", { name: /Исправить данные/ })).not.toBeInTheDocument();
  });

  it("support sees a read-only masked card and can reveal PII with a reason", async () => {
    window.history.replaceState(null, "", `/contacts/${AIGUL_ID}?org=rakhat`);
    const masked = aigulCard({
      display_name: "Пациент …0134",
      phone: "+7 ••• ••• 0134",
      pii_masked: true,
    });
    const calls = stubFetch(({ url, method }) => {
      if (url === `/api/contacts/${AIGUL_ID}?organization_id=rakhat`) return jsonResponse(masked);
      if (url === `/api/contacts/${AIGUL_ID}/reveal` && method === "POST") {
        return jsonResponse({
          contact: { ...AIGUL },
          audit_log: {
            id: "a-1",
            organization_id: "rakhat",
            user_id: SUPPORT.id,
            action: "pii.reveal_phone",
            entity_type: "contact",
            entity_id: AIGUL_ID,
            created_at: "2026-12-06T10:00:00Z",
          },
          reason: "Жалоба",
        });
      }
      return jsonResponse({ error: "unexpected" }, 500);
    });

    render(<ContactsPage user={SUPPORT} searchQuery="" />);
    expect(await screen.findByRole("heading", { level: 1 })).toHaveTextContent("Пациент …0134");
    expect(screen.getByText("+7 ••• ••• 0134")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Исправить данные/ })).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /Раскрыть PII/ }));
    fireEvent.change(screen.getByLabelText(/Причина раскрытия/), { target: { value: "Жалоба" } });
    fireEvent.click(screen.getByRole("button", { name: "Подтвердить раскрытие" }));

    expect(await screen.findByText("PII раскрыто для этой сессии")).toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent("Айгуль Нурланова");
    expect(calls.find((c) => c.method === "POST")?.body).toEqual({ reason: "Жалоба", organization_id: "rakhat" });
  });

  it("is not available to topmd_team and makes no requests", () => {
    const calls = stubFetch(() => jsonResponse({ items: [] }));
    render(<ContactsPage user={TEAM} searchQuery="" />);
    expect(screen.getByText(/недоступен для роли Команда TopMD/)).toBeInTheDocument();
    expect(calls).toHaveLength(0);
  });
});
