import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ProjectsPage } from "./ProjectsPage";
import type { ProjectDTO, UserProfile } from "@/types/crm";

const TEAM: UserProfile = {
  id: "00000000-0000-4000-8000-000000000104",
  organization_id: "topmd_internal",
  organization_name: "TopMD Health",
  email: "team@topmd.kz",
  full_name: "Команда TopMD (Архат)",
  role: "topmd_team",
  pii_masked: false,
};

function project(partial: Partial<ProjectDTO> & Pick<ProjectDTO, "id" | "name">): ProjectDTO {
  return {
    organization_id: "rakhat",
    organization_name: "Клиника «Рахат»",
    channel: "voice",
    state: "prod",
    tags: [],
    current_status: "",
    next_step: "",
    leads_count: 0,
    active_leads_count: 0,
    open_tasks_count: 0,
    created_at: "2026-12-05T10:00:00Z",
    ...partial,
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

describe("ProjectsPage", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("renders project cards with state badges, tags, now/next and counters", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        jsonResponse({
          items: [
            project({
              id: "p1",
              name: "Голосовой агент (входящие)",
              tags: ["HubTalk", "Binotel"],
              current_status: "Принимает входящие",
              next_step: "Сверка через Binotel",
              leads_count: 5,
              active_leads_count: 3,
              open_tasks_count: 2,
            }),
            project({
              id: "p2",
              name: "Пилот NDDA",
              organization_id: "ndda",
              organization_name: "NDDA",
              state: "pilot",
            }),
            project({
              id: "p3",
              name: "TopMD CRM v1",
              organization_id: "topmd_internal",
              organization_name: "TopMD",
              state: "dev",
            }),
          ],
        }),
      ),
    );

    render(<ProjectsPage user={TEAM} />);

    const card = await screen.findByRole("article", { name: "Клиника «Рахат»: Голосовой агент (входящие)" });
    expect(within(card).getByText("Прод")).toBeInTheDocument();
    expect(within(card).getByText("Binotel")).toBeInTheDocument();
    expect(within(card).getByText("Принимает входящие")).toBeInTheDocument();
    expect(within(card).getByText("Сверка через Binotel")).toBeInTheDocument();
    expect(card).toHaveTextContent("Заявок: 5 (в работе 3)");
    expect(card).toHaveTextContent("Задач открыто: 2");

    expect(screen.getByRole("article", { name: "NDDA: Пилот NDDA" })).toHaveTextContent("Пилот");
    expect(screen.getByRole("article", { name: "TopMD: TopMD CRM v1" })).toHaveTextContent("Разработка");
    expect(screen.getByRole("article", { name: "TopMD: TopMD CRM v1" })).toHaveTextContent("Сейчас: —");
  });

  it("filters cards by the global search query", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        jsonResponse({
          items: [
            project({ id: "p1", name: "WhatsApp-бот", tags: ["WhatsApp"] }),
            project({ id: "p2", name: "Instagram Direct бот" }),
          ],
        }),
      ),
    );
    render(<ProjectsPage user={TEAM} searchQuery="whatsapp" />);
    expect(await screen.findByText("WhatsApp-бот")).toBeInTheDocument();
    expect(screen.getAllByTestId("project-card")).toHaveLength(1);
  });

  it("shows a no-access state for topmd_support", () => {
    const fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
    render(<ProjectsPage user={{ ...TEAM, role: "topmd_support" }} />);
    expect(screen.getByText("Раздел недоступен")).toBeInTheDocument();
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("hides create and edit controls for clinic roles", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        jsonResponse({
          items: [project({ id: "p1", name: "WhatsApp-бот", tags: ["WhatsApp"] })],
        }),
      ),
    );
    render(
      <ProjectsPage
        user={{
          ...TEAM,
          organization_id: "rakhat",
          organization_name: "Клиника «Рахат»",
          role: "clinic_operator",
        }}
      />,
    );

    await screen.findByText("WhatsApp-бот");
    expect(screen.queryByRole("button", { name: /Проект/i })).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Редактировать проект/i }),
    ).not.toBeInTheDocument();
  });

  it("creates a project with free-form tags (Enter/comma) and quick suggestions", async () => {
    const calls: { url: string; method: string; body?: unknown }[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = String(input);
        const method = init?.method ?? "GET";
        const body = init?.body ? JSON.parse(String(init.body)) : undefined;
        calls.push({ url, method, body });

        if (method === "GET" && url === "/api/projects") {
          return jsonResponse({
            items: [
              project({
                id: "p1",
                name: "Голосовой агент",
                tags: ["HubTalk", "Binotel"],
              }),
            ],
          });
        }
        if (method === "POST" && url === "/api/projects") {
          return jsonResponse(
            project({
              id: "p-new",
              organization_id: body.organization_id,
              organization_name: "Клиника «Рахат»",
              name: body.name,
              channel: body.channel,
              state: body.state,
              tags: body.tags,
              current_status: body.current_status,
              next_step: body.next_step,
            }),
            201,
          );
        }
        return jsonResponse({}, 404);
      }),
    );

    render(<ProjectsPage user={TEAM} />);
    await screen.findByText("Голосовой агент");

    fireEvent.click(screen.getByRole("button", { name: /^Проект$/ }));
    const dialog = screen.getByRole("dialog", { name: "Новый проект" });

    fireEvent.change(within(dialog).getByLabelText(/Название проекта/i), {
      target: { value: "Телеграм-бот записи" },
    });

    const tagInput = within(dialog).getByLabelText("Ввод тегов");
    // Free-form tag via Enter
    fireEvent.change(tagInput, { target: { value: "Telegram" } });
    fireEvent.keyDown(tagInput, { key: "Enter" });
    // Free-form tag via comma
    fireEvent.change(tagInput, { target: { value: "AI-агент" } });
    fireEvent.keyDown(tagInput, { key: "," });
    // Existing tag from quick suggestion chip
    fireEvent.click(
      within(dialog).getByRole("button", { name: "Добавить тег HubTalk" }),
    );
    // Duplicate ignored
    fireEvent.change(tagInput, { target: { value: "telegram" } });
    fireEvent.keyDown(tagInput, { key: "Enter" });

    fireEvent.click(within(dialog).getByRole("button", { name: "Создать проект" }));

    const newCard = await screen.findByRole("article", {
      name: "Клиника «Рахат»: Телеграм-бот записи",
    });
    expect(within(newCard).getByText("Telegram")).toBeInTheDocument();
    expect(within(newCard).getByText("AI-агент")).toBeInTheDocument();
    expect(within(newCard).getByText("HubTalk")).toBeInTheDocument();

    const postCall = calls.find((c) => c.method === "POST" && c.url === "/api/projects");
    expect(postCall?.body).toMatchObject({
      organization_id: "rakhat",
      name: "Телеграм-бот записи",
      tags: ["Telegram", "AI-агент", "HubTalk"],
    });
  });

  it("edits an existing project: removes a tag via × and adds a custom tag", async () => {
    const calls: { url: string; method: string; body?: unknown }[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = String(input);
        const method = init?.method ?? "GET";
        const body = init?.body ? JSON.parse(String(init.body)) : undefined;
        calls.push({ url, method, body });

        if (method === "GET" && url === "/api/projects") {
          return jsonResponse({
            items: [
              project({
                id: "p1",
                name: "Голосовой агент",
                tags: ["HubTalk", "Binotel"],
              }),
              project({
                id: "p2",
                name: "WhatsApp-бот",
                tags: ["WhatsApp", "1С"],
              }),
            ],
          });
        }
        if (method === "PATCH" && url === "/api/projects/p1") {
          return jsonResponse(
            project({
              id: "p1",
              name: body.name,
              channel: body.channel,
              state: body.state,
              tags: body.tags,
              current_status: body.current_status,
              next_step: body.next_step,
            }),
          );
        }
        return jsonResponse({}, 404);
      }),
    );

    render(<ProjectsPage user={TEAM} />);
    await screen.findByText("Голосовой агент");

    fireEvent.click(
      screen.getByRole("button", { name: "Редактировать проект «Голосовой агент»" }),
    );
    const dialog = screen.getByRole("dialog", { name: "Редактировать проект" });

    // Remove existing tag Binotel via ×
    fireEvent.click(
      within(dialog).getByRole("button", { name: "Удалить тег Binotel" }),
    );
    // Add a custom tag via Enter
    const tagInput = within(dialog).getByLabelText("Ввод тегов");
    fireEvent.change(tagInput, { target: { value: "SIP-транк" } });
    fireEvent.keyDown(tagInput, { key: "Enter" });

    fireEvent.click(within(dialog).getByRole("button", { name: "Сохранить" }));

    await waitFor(() => {
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    });

    const card = screen.getByRole("article", {
      name: "Клиника «Рахат»: Голосовой агент",
    });
    expect(within(card).getByText("HubTalk")).toBeInTheDocument();
    expect(within(card).getByText("SIP-транк")).toBeInTheDocument();
    expect(within(card).queryByText("Binotel")).not.toBeInTheDocument();

    const patchCall = calls.find(
      (c) => c.method === "PATCH" && c.url === "/api/projects/p1",
    );
    expect(patchCall?.body).toMatchObject({
      name: "Голосовой агент",
      tags: ["HubTalk", "SIP-транк"],
    });
  });
});
