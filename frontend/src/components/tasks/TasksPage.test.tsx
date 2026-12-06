import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { TasksPage } from "./TasksPage";
import {
  almatyLocalInputToRFC3339,
  countOverdueTasks,
  formatDueLabel,
} from "./taskUtils";
import type { ProjectDTO, TaskDTO, UserProfile } from "@/types/crm";

const OPERATOR: UserProfile = {
  id: "00000000-0000-4000-8000-000000000101",
  organization_id: "rakhat",
  organization_name: "Клиника «Рахат»",
  email: "operator@rakhat.kz",
  full_name: "Оператор 1 (Айгерим)",
  role: "clinic_operator",
  pii_masked: false,
};

const TEAM: UserProfile = {
  ...OPERATOR,
  id: "00000000-0000-4000-8000-000000000104",
  organization_id: "topmd_internal",
  organization_name: "TopMD Health",
  email: "team@topmd.kz",
  full_name: "Команда TopMD (Архат)",
  role: "topmd_team",
};

const SUPPORT: UserProfile = { ...OPERATOR, role: "topmd_support", organization_id: "topmd_internal" };

const HOUR = 60 * 60 * 1000;

function iso(offsetMs: number) {
  return new Date(Date.now() + offsetMs).toISOString();
}

function makeTask(partial: Partial<TaskDTO> & Pick<TaskDTO, "id" | "title">): TaskDTO {
  return {
    organization_id: "rakhat",
    scope: "clinic",
    assignee_label: "Оператор 1 (Айгерим)",
    is_done: false,
    created_at: "2026-12-05T10:00:00Z",
    ...partial,
  };
}

const PROJECT: ProjectDTO = {
  id: "00000000-0000-4000-8000-000000000201",
  organization_id: "rakhat",
  organization_name: "Клиника «Рахат»",
  name: "Голосовой агент (входящие)",
  channel: "voice",
  state: "prod",
  tags: ["HubTalk"],
  current_status: "",
  next_step: "",
  leads_count: 3,
  active_leads_count: 2,
  open_tasks_count: 2,
  created_at: "2026-12-05T10:00:00Z",
};

function jsonResponse(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
    text: async () => JSON.stringify(body),
  } as Response;
}

describe("taskUtils", () => {
  it("counts only open overdue tasks", () => {
    const now = Date.now();
    const tasks = [
      makeTask({ id: "a", title: "a", due_at: iso(-HOUR) }),
      makeTask({ id: "b", title: "b", due_at: iso(-HOUR), is_done: true }),
      makeTask({ id: "c", title: "c", due_at: iso(HOUR) }),
      makeTask({ id: "d", title: "d" }),
    ];
    expect(countOverdueTasks(tasks, now)).toBe(1);
  });

  it("formats due labels in Asia/Almaty and converts datetime-local input", () => {
    const now = Date.parse("2026-12-06T04:00:00Z"); // 09:00 Almaty
    expect(formatDueLabel("2026-12-06T05:30:00Z", now)).toBe("Сегодня 10:30");
    expect(formatDueLabel("2026-12-07T03:00:00Z", now)).toBe("Завтра 08:00");
    expect(formatDueLabel("2026-12-01T13:00:00Z", now)).toBe("01.12, 18:00");
    expect(formatDueLabel(null, now)).toBe("Без срока");
    expect(almatyLocalInputToRFC3339("2026-12-07T09:00")).toBe("2026-12-07T09:00:00+05:00");
    expect(almatyLocalInputToRFC3339("завтра")).toBeUndefined();
  });
});

describe("TasksPage", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("toggles an overdue clinic task, updates the overdue counter and syncs the sidebar badge", async () => {
    let tasks: TaskDTO[] = [
      makeTask({
        id: "t-801",
        title: "Перезвонить по ночной заявке L-1041",
        due_at: iso(-14 * HOUR),
        project_name: "Голосовой агент (входящие)",
        lead_code: "L-1041",
      }),
      makeTask({ id: "t-802", title: "Сверить перезвон в Binotel", due_at: iso(-3 * HOUR) }),
      makeTask({ id: "t-803", title: "Отправить памятку ЭКГ", due_at: iso(20 * HOUR) }),
    ];

    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/tasks" && (!init?.method || init.method === "GET")) {
        return jsonResponse({ items: tasks });
      }
      if (url === "/api/projects") {
        return jsonResponse({ items: [PROJECT] });
      }
      const toggle = url.match(/^\/api\/tasks\/([^/]+)\/toggle$/);
      if (toggle && init?.method === "POST") {
        tasks = tasks.map((t) => (t.id === toggle[1] ? { ...t, is_done: !t.is_done } : t));
        return jsonResponse(tasks.find((t) => t.id === toggle[1]));
      }
      return jsonResponse({ error: "not found" }, 404);
    });
    vi.stubGlobal("fetch", fetchMock);
    const onOverdueSync = vi.fn();

    render(<TasksPage user={OPERATOR} onOverdueSync={onOverdueSync} />);

    const row = (await screen.findByText("Перезвонить по ночной заявке L-1041")).closest("li")!;
    expect(within(row).getByText("L-1041")).toBeInTheDocument();
    expect(within(row).getByText("Голосовой агент (входящие)")).toBeInTheDocument();
    expect(within(row).getByTestId("task-due")).toHaveClass("text-danger-strong");
    expect(screen.getByTestId("tasks-overdue-count")).toHaveTextContent("2");
    await waitFor(() => expect(onOverdueSync).toHaveBeenLastCalledWith(2));

    // Операторы клиники не видят переключатель контуров clinic/internal.
    expect(screen.queryByRole("button", { name: "Внутренние" })).not.toBeInTheDocument();

    fireEvent.click(within(row).getByRole("checkbox"));

    await waitFor(() =>
      expect(screen.getByTestId("tasks-overdue-count")).toHaveTextContent("1"),
    );
    await waitFor(() => expect(onOverdueSync).toHaveBeenLastCalledWith(1));
    expect(fetchMock).toHaveBeenCalledWith(
      "/api/tasks/t-801/toggle",
      expect.objectContaining({ method: "POST" }),
    );
    // Выполненная задача уходит из фильтра «Открытые».
    await waitFor(() =>
      expect(screen.queryByText("Перезвонить по ночной заявке L-1041")).not.toBeInTheDocument(),
    );
    fireEvent.click(screen.getByRole("button", { name: "Выполненные" }));
    expect(await screen.findByText("Перезвонить по ночной заявке L-1041")).toHaveClass("line-through");
  });

  it("rolls back the checkbox when the toggle request fails", async () => {
    const tasks = [makeTask({ id: "t-1", title: "Задача с ошибкой", due_at: iso(-HOUR) })];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        if (url === "/api/tasks") return jsonResponse({ items: tasks });
        if (url === "/api/projects") return jsonResponse({ items: [] });
        return jsonResponse({ error: "not found" }, 404);
      }),
    );

    render(<TasksPage user={OPERATOR} />);
    const checkbox = await screen.findByRole("checkbox");
    fireEvent.click(checkbox);
    expect(await screen.findByRole("alert")).toHaveTextContent("not found");
    expect(screen.getByRole("checkbox")).toHaveAttribute("aria-checked", "false");
    expect(screen.getByTestId("tasks-overdue-count")).toHaveTextContent("1");
  });

  it("creates a clinic task via «+ Задача» with Almaty deadline", async () => {
    const created = makeTask({ id: "t-new", title: "Новая задача оператора", due_at: "2026-12-07T04:00:00Z" });
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/tasks" && init?.method === "POST") return jsonResponse(created, 201);
      if (url === "/api/tasks") return jsonResponse({ items: [] });
      if (url === "/api/projects") return jsonResponse({ items: [PROJECT] });
      return jsonResponse({}, 404);
    });
    vi.stubGlobal("fetch", fetchMock);

    render(<TasksPage user={OPERATOR} />);
    fireEvent.click(await screen.findByRole("button", { name: /Задача/ }));

    const dialog = await screen.findByRole("dialog", { name: "Новая задача" });
    fireEvent.change(within(dialog).getByLabelText("Задача *"), {
      target: { value: "Новая задача оператора" },
    });
    fireEvent.change(within(dialog).getByLabelText("Проект"), { target: { value: PROJECT.id } });
    fireEvent.change(within(dialog).getByLabelText("Срок (Алматы)"), {
      target: { value: "2026-12-07T09:00" },
    });
    fireEvent.click(within(dialog).getByRole("button", { name: "Создать задачу" }));

    expect(await screen.findByText("Новая задача оператора")).toBeInTheDocument();
    const postCall = fetchMock.mock.calls.find(([, init]) => init?.method === "POST");
    expect(JSON.parse(String(postCall?.[1]?.body))).toEqual({
      title: "Новая задача оператора",
      project_id: PROJECT.id,
      due_at: "2026-12-07T09:00:00+05:00",
    });
  });

  it("topmd_team sees internal tasks with org badges and creates only internal tasks", async () => {
    const tasks = [
      makeTask({ id: "i", title: "Маппинг слотов 1С", scope: "internal" }),
      makeTask({
        id: "i2",
        title: "Подключить вебхук Binotel",
        scope: "internal",
        organization_id: "topmd_internal",
      }),
    ];
    const created = makeTask({ id: "i3", title: "Ревью прайсов", scope: "internal" });
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/tasks" && init?.method === "POST") return jsonResponse(created, 201);
      if (url === "/api/tasks") return jsonResponse({ items: tasks });
      if (url === "/api/projects") return jsonResponse({ items: [PROJECT] });
      return jsonResponse({}, 404);
    });
    vi.stubGlobal("fetch", fetchMock);

    render(<TasksPage user={TEAM} />);
    expect(await screen.findByText("Маппинг слотов 1С")).toBeInTheDocument();
    expect(screen.getByText("Внутренняя · Клиника «Рахат»")).toBeInTheDocument();
    expect(screen.getByText("Внутренняя · topmd_internal")).toBeInTheDocument();
    // Фильтра контуров clinic/internal у команды больше нет.
    expect(screen.queryByRole("button", { name: "Клиники" })).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /Задача/ }));
    const dialog = await screen.findByRole("dialog", { name: "Новая задача" });
    expect(within(dialog).queryByRole("radiogroup")).not.toBeInTheDocument();
    fireEvent.change(within(dialog).getByLabelText("Задача *"), { target: { value: "Ревью прайсов" } });
    fireEvent.change(within(dialog).getByLabelText("Проект"), { target: { value: PROJECT.id } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Создать задачу" }));

    expect(await screen.findByText("Ревью прайсов")).toBeInTheDocument();
    const postCall = fetchMock.mock.calls.find(([, init]) => init?.method === "POST");
    expect(JSON.parse(String(postCall?.[1]?.body))).toEqual({
      title: "Ревью прайсов",
      project_id: PROJECT.id,
      scope: "internal",
      organization_id: "rakhat",
    });
  });

  it("shows a no-access state for topmd_support without calling the API", () => {
    const fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
    render(<TasksPage user={SUPPORT} />);
    expect(screen.getByText("Раздел недоступен")).toBeInTheDocument();
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("hides delete buttons for clinic_operator", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        if (url === "/api/tasks") {
          return jsonResponse({
            items: [makeTask({ id: "t-1", title: "Задача оператора" })],
          });
        }
        return jsonResponse({ items: [] });
      }),
    );

    render(<TasksPage user={OPERATOR} />);
    await screen.findByText("Задача оператора");
    expect(
      screen.queryByRole("button", { name: /Удалить задачу/i }),
    ).not.toBeInTheDocument();
  });

  it("allows clinic_admin to delete a clinic task with confirmation and updates overdue badge", async () => {
    const ADMIN: UserProfile = {
      ...OPERATOR,
      id: "00000000-0000-4000-8000-000000000102",
      email: "admin@rakhat.kz",
      full_name: "Администратор (Рахат)",
      role: "clinic_admin",
    };
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/tasks/t-del" && init?.method === "DELETE") {
        return { ok: true, status: 204, json: async () => null, text: async () => "" } as Response;
      }
      if (url === "/api/tasks") {
        return jsonResponse({
          items: [
            makeTask({ id: "t-del", title: "Просроченная на удаление", due_at: iso(-2 * HOUR) }),
            makeTask({ id: "t-keep", title: "Оставить задачу", due_at: iso(4 * HOUR) }),
          ],
        });
      }
      return jsonResponse({ items: [] });
    });
    vi.stubGlobal("fetch", fetchMock);
    const onOverdueSync = vi.fn();

    render(<TasksPage user={ADMIN} onOverdueSync={onOverdueSync} />);
    await screen.findByText("Просроченная на удаление");
    expect(screen.getByTestId("tasks-overdue-count")).toHaveTextContent("1");
    await waitFor(() => expect(onOverdueSync).toHaveBeenLastCalledWith(1));

    fireEvent.click(
      screen.getByRole("button", { name: "Удалить задачу «Просроченная на удаление»" }),
    );
    const dialog = await screen.findByRole("dialog", { name: "Удалить задачу?" });
    fireEvent.click(within(dialog).getByRole("button", { name: "Удалить" }));

    await waitFor(() =>
      expect(screen.queryByText("Просроченная на удаление")).not.toBeInTheDocument(),
    );
    expect(screen.getByText("Оставить задачу")).toBeInTheDocument();
    expect(screen.getByTestId("tasks-overdue-count")).toHaveTextContent("0");
    await waitFor(() => expect(onOverdueSync).toHaveBeenLastCalledWith(0));
    expect(fetchMock).toHaveBeenCalledWith(
      "/api/tasks/t-del",
      expect.objectContaining({ method: "DELETE" }),
    );
  });

  it("allows topmd_team to delete an internal task", async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/tasks/i-del" && init?.method === "DELETE") {
        return { ok: true, status: 204, json: async () => null, text: async () => "" } as Response;
      }
      if (url === "/api/tasks") {
        return jsonResponse({
          items: [makeTask({ id: "i-del", title: "Устаревшая внутренняя", scope: "internal" })],
        });
      }
      return jsonResponse({ items: [] });
    });
    vi.stubGlobal("fetch", fetchMock);

    render(<TasksPage user={TEAM} />);
    await screen.findByText("Устаревшая внутренняя");

    fireEvent.click(
      screen.getByRole("button", { name: "Удалить задачу «Устаревшая внутренняя»" }),
    );
    const dialog = await screen.findByRole("dialog", { name: "Удалить задачу?" });
    fireEvent.click(within(dialog).getByRole("button", { name: "Удалить" }));

    await waitFor(() =>
      expect(screen.queryByText("Устаревшая внутренняя")).not.toBeInTheDocument(),
    );
    expect(fetchMock).toHaveBeenCalledWith(
      "/api/tasks/i-del",
      expect.objectContaining({ method: "DELETE" }),
    );
  });
});
