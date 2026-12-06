import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { almatyLocalToISO } from "./LeadOperatorPanel";
import { sortLeads } from "./LeadFiltersBar";
import { LeadsPage } from "./LeadsPage";
import type {
  LeadDetailDTO,
  LeadDTO,
  LeadEventDTO,
  StaffUserDTO,
  UserProfile,
} from "@/types/crm";

// CRM-19: responsible, «Перезвонить в…», comments, refusal reason, filters, author names.

const OPERATOR: UserProfile = {
  id: "user-op",
  organization_id: "rakhat",
  organization_name: "Клиника «Рахат»",
  email: "operator@rakhat.kz",
  full_name: "Оператор 1 (Айгерим)",
  role: "clinic_operator",
  pii_masked: false,
};

const SUPPORT: UserProfile = {
  id: "user-support",
  organization_id: "topmd_internal",
  organization_name: "TopMD Health",
  email: "support@topmd.kz",
  full_name: "Поддержка TopMD",
  role: "topmd_support",
  pii_masked: true,
};

const STAFF: StaffUserDTO[] = [
  {
    id: "user-op",
    organization_id: "rakhat",
    email: "operator@rakhat.kz",
    full_name: "Оператор 1 (Айгерим)",
    role: "clinic_operator",
    is_active: true,
    must_change_password: false,
    created_at: "2026-12-01T10:00:00Z",
  },
  {
    id: "user-admin",
    organization_id: "rakhat",
    email: "admin@rakhat.kz",
    full_name: "Администратор (Рахат)",
    role: "clinic_admin",
    is_active: true,
    must_change_password: false,
    created_at: "2026-12-01T10:00:00Z",
  },
  {
    id: "user-fired",
    organization_id: "rakhat",
    email: "fired@rakhat.kz",
    full_name: "Уволенный оператор",
    role: "clinic_operator",
    is_active: false,
    must_change_password: false,
    created_at: "2026-12-01T10:00:00Z",
  },
];

const BASE_LEAD: LeadDTO = {
  id: "lead-1041",
  code: "L-1041",
  organization_id: "rakhat",
  contact_id: "contact-1041",
  channel: "voice",
  lead_type: "Ночной перезвон",
  status: "new",
  need: "Приём терапевта",
  ai_summary: "Просила запись к терапевту.",
  amount_kzt: 15000,
  assignee_label: "",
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

function listResponse(items: LeadDTO[]) {
  const zero = { count: 0, amount_kzt: 0 };
  return {
    items,
    aggregates: {
      total_count: items.length,
      in_work_count: 0,
      in_work_amount_kzt: 0,
      by_status: { new: zero, work: zero, cb: zero, done: zero, nocall: zero, ref: zero },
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

interface Call {
  url: string;
  method: string;
  body: Record<string, unknown> | null;
}

/** Small in-memory backend for one lead. */
function setupBackend(initial: Partial<LeadDTO> = {}) {
  let lead: LeadDetailDTO = { ...BASE_LEAD, ...initial, timeline: [] };
  const calls: Call[] = [];
  const event = (kind: string, body: string, actorName: string): LeadEventDTO => ({
    id: `ev-${lead.timeline.length + 1}`,
    lead_id: lead.id,
    actor_type: "operator",
    actor_id: "user-x",
    actor_name: actorName,
    kind,
    body,
    created_at: "2026-12-06T09:00:00Z",
  });

  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    const method = init?.method ?? "GET";
    const body = init?.body ? (JSON.parse(String(init.body)) as Record<string, unknown>) : null;
    calls.push({ url, method, body });

    if (url === "/api/users") return jsonResponse({ items: STAFF });
    if (url.startsWith("/api/leads?") || url === "/api/leads") {
      const params = new URLSearchParams(url.split("?")[1] ?? "");
      const visible =
        (!params.get("status") || params.get("status") === lead.status) &&
        (params.get("assignee") !== "me" || lead.assignee_id === OPERATOR.id);
      return jsonResponse(listResponse(visible ? [lead] : []));
    }
    if (url === "/api/leads/L-1041" && method === "GET") return jsonResponse(lead);

    if (url === "/api/leads/lead-1041/callback" && method === "POST") {
      lead = {
        ...lead,
        status: "cb",
        callback_at: String(body?.callback_at),
        assignee_id: OPERATOR.id,
        assignee_label: OPERATOR.full_name,
        timeline: [...lead.timeline, event("Перезвон", "Перезвонить 07.12 15:00", OPERATOR.full_name)],
      };
      return jsonResponse(lead);
    }
    if (url === "/api/leads/lead-1041/comments" && method === "POST") {
      lead = {
        ...lead,
        timeline: [...lead.timeline, event("Комментарий", String(body?.text), OPERATOR.full_name)],
      };
      return jsonResponse(lead, 201);
    }
    if (url === "/api/leads/lead-1041" && method === "PATCH") {
      if (typeof body?.assignee_id === "string") {
        const member = STAFF.find((u) => u.id === body.assignee_id);
        lead = {
          ...lead,
          assignee_id: member?.id,
          assignee_label: member?.full_name ?? "",
          timeline: [
            ...lead.timeline,
            event("Назначение ответственного", `Ответственный: → ${member?.full_name}`, "Администратор (Рахат)"),
          ],
        };
      }
      if (typeof body?.refusal_reason === "string") {
        lead = { ...lead, refusal_reason: (body.refusal_reason || null) as LeadDTO["refusal_reason"] };
      }
      return jsonResponse(lead);
    }
    return jsonResponse({}, 404);
  });

  vi.stubGlobal("fetch", fetchMock);
  return { calls, current: () => lead };
}

describe("CRM-19 lead operator tools", () => {
  beforeEach(() => {
    window.history.replaceState(null, "", "/leads");
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("schedules a callback at 15:00, then finds the lead with «Мои» + «Перезвонить» and resets filters", async () => {
    const backend = setupBackend();
    window.history.replaceState(null, "", "/leads/L-1041");
    const { unmount } = render(
      <LeadsPage user={OPERATOR} searchQuery="" onBadgesSync={vi.fn()} />,
    );

    const panel = await screen.findByTestId("lead-operator-panel");
    fireEvent.change(within(panel).getByLabelText("Дата и время перезвона"), {
      target: { value: "2027-03-01T15:00" },
    });
    fireEvent.change(within(panel).getByLabelText("Заметка к перезвону"), {
      target: { value: "после обеда" },
    });
    fireEvent.click(within(panel).getByRole("button", { name: "Назначить" }));

    await waitFor(() => {
      expect(screen.getByTestId("lead-callback-at")).toBeInTheDocument();
    });
    const post = backend.calls.find((c) => c.url.endsWith("/callback"));
    // 15:00 in Almaty (UTC+5) is 10:00 UTC.
    expect(post?.body).toEqual({ callback_at: "2027-03-01T10:00:00.000Z", note: "после обеда" });
    expect(screen.getByText(/Перезвон назначен на .*задача создана/)).toBeInTheDocument();
    // The timeline shows the operator's name, not a generic «Оператор».
    expect(within(screen.getByTestId("lead-timeline")).getByText("Оператор 1 (Айгерим)")).toBeInTheDocument();

    // «Мои» + stage «Перезвонить» → the API is asked for assignee=me&status=cb.
    fireEvent.click(screen.getByTestId("filter-my-leads"));
    fireEvent.change(screen.getByLabelText("Фильтр по этапу"), { target: { value: "cb" } });
    await waitFor(() => {
      expect(
        backend.calls.some(
          (c) => c.url.includes("assignee=me") && c.url.includes("status=cb"),
        ),
      ).toBe(true);
    });
    await waitFor(() => {
      expect(screen.getByTestId("lead-card-L-1041")).toBeInTheDocument();
    });
    expect(window.location.search).toContain("assignee=me");
    expect(window.location.search).toContain("stage=cb");

    fireEvent.click(screen.getByRole("button", { name: "Сбросить фильтры" }));
    expect(window.location.search).not.toContain("assignee");
    expect(window.location.search).not.toContain("stage");

    act(() => unmount());
  });

  it("reassigns the lead to an active colleague and shows who did it in the history", async () => {
    const backend = setupBackend();
    window.history.replaceState(null, "", "/leads/L-1041");
    const { unmount } = render(
      <LeadsPage user={OPERATOR} searchQuery="" onBadgesSync={vi.fn()} />,
    );

    const panel = await screen.findByTestId("lead-operator-panel");
    const select = within(panel).getByRole("combobox", { name: "Ответственный" });
    await waitFor(() => {
      expect(within(select).getByRole("option", { name: "Администратор (Рахат)" })).toBeInTheDocument();
    });
    // Disabled employees are not offered.
    expect(within(select).queryByRole("option", { name: "Уволенный оператор" })).not.toBeInTheDocument();

    fireEvent.change(select, { target: { value: "user-admin" } });
    await waitFor(() => {
      expect(screen.getByText("Ответственный назначен")).toBeInTheDocument();
    });
    const patch = backend.calls.find((c) => c.method === "PATCH");
    expect(patch?.body).toEqual({ assignee_id: "user-admin" });
    expect(
      within(screen.getByTestId("lead-timeline")).getByText("Администратор (Рахат)"),
    ).toBeInTheDocument();

    act(() => unmount());
  });

  it("adds a comment and sets a refusal reason for a refused lead", async () => {
    const backend = setupBackend({ status: "ref" });
    window.history.replaceState(null, "", "/leads/L-1041");
    const { unmount } = render(
      <LeadsPage user={OPERATOR} searchQuery="" onBadgesSync={vi.fn()} />,
    );

    const panel = await screen.findByTestId("lead-operator-panel");
    fireEvent.change(within(panel).getByLabelText("Причина отказа"), {
      target: { value: "spam" },
    });
    await waitFor(() => {
      expect(screen.getByTestId("lead-refusal-reason")).toHaveTextContent("Спам");
    });
    expect(backend.calls.find((c) => c.method === "PATCH")?.body).toEqual({ refusal_reason: "spam" });

    fireEvent.change(within(panel).getByPlaceholderText(/Заметка для коллег/), {
      target: { value: "Просит женщину-врача" },
    });
    fireEvent.click(within(panel).getByRole("button", { name: "Добавить комментарий" }));
    await waitFor(() => {
      expect(within(screen.getByTestId("lead-timeline")).getByText("Просит женщину-врача")).toBeInTheDocument();
    });
    expect(backend.calls.find((c) => c.url.endsWith("/comments"))?.body).toEqual({
      text: "Просит женщину-врача",
    });

    act(() => unmount());
  });

  it("keeps topmd_support read-only: no operator tools and no «Мои» filter", async () => {
    const backend = setupBackend({ status: "ref", refusal_reason: "duplicate" });
    window.history.replaceState(null, "", "/leads/L-1041");
    const { unmount } = render(
      <LeadsPage user={SUPPORT} searchQuery="" onBadgesSync={vi.fn()} />,
    );

    await waitFor(() => {
      expect(screen.getByTestId("lead-refusal-reason")).toHaveTextContent("Дубль");
    });
    expect(screen.queryByTestId("lead-operator-panel")).not.toBeInTheDocument();
    expect(screen.queryByTestId("filter-my-leads")).not.toBeInTheDocument();
    expect(backend.calls.some((c) => c.url === "/api/users")).toBe(false);

    act(() => unmount());
  });
});

describe("CRM-19 helpers", () => {
  it("converts clinic (Almaty) local time to UTC", () => {
    expect(almatyLocalToISO("2026-12-07T15:00")).toBe("2026-12-07T10:00:00.000Z");
    expect(almatyLocalToISO("завтра")).toBeNull();
  });

  it("sorts by nearest callback, leads without callback last", () => {
    const a = { ...BASE_LEAD, code: "A", callback_at: "2026-12-08T10:00:00Z" };
    const b = { ...BASE_LEAD, code: "B", callback_at: null };
    const c = { ...BASE_LEAD, code: "C", callback_at: "2026-12-07T10:00:00Z" };
    expect(sortLeads([a, b, c], "callback").map((l) => l.code)).toEqual(["C", "A", "B"]);
    expect(sortLeads([{ ...a, amount_kzt: 1 }, { ...c, amount_kzt: 9 }], "amount").map((l) => l.code)).toEqual(["C", "A"]);
  });
});
