import { render, screen, within } from "@testing-library/react";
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
});
