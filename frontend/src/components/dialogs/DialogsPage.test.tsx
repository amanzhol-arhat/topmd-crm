import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { DialogsPage } from "@/components/dialogs/DialogsPage";
import type { DialogDTO, DialogMessageDTO, UserProfile } from "@/types/crm";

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
  organization_name: "TopMD",
  email: "support@topmd.kz",
  full_name: "Поддержка TopMD (Алишер)",
  role: "topmd_support",
  pii_masked: true,
};

const TEAM_USER: UserProfile = {
  id: "00000000-0000-4000-8000-000000000104",
  organization_id: "topmd_internal",
  organization_name: "TopMD",
  email: "team@topmd.kz",
  full_name: "Команда TopMD (Архат)",
  role: "topmd_team",
  pii_masked: false,
};

function makeInitialDialogs(): DialogDTO[] {
  return [
    {
      id: "00000000-0000-4000-8000-000000000602",
      organization_id: "rakhat",
      contact_id: "00000000-0000-4000-8000-000000000302",
      lead_id: "00000000-0000-4000-8000-000000000402",
      lead_code: "L-1040",
      lead_status: "new",
      lead_need: "УЗИ брюшной полости",
      channel: "wa",
      external_chat_id: "wa:77072221040",
      state: "need_operator",
      last_message: "Подключаю администратора клиники «Рахат».",
      last_message_at: "2026-12-06T08:30:00Z",
      contact: {
        id: "00000000-0000-4000-8000-000000000302",
        organization_id: "rakhat",
        display_name: "Марат Сериков",
        phone: "+77072221040",
        ig_username: null,
        language: "ru",
        last_filial: "Тлендиева",
        pii_masked: false,
        created_at: "2026-12-06T07:00:00Z",
      },
    },
    {
      id: "00000000-0000-4000-8000-000000000601",
      organization_id: "rakhat",
      contact_id: "00000000-0000-4000-8000-000000000303",
      lead_id: "00000000-0000-4000-8000-000000000403",
      lead_code: "L-1039",
      lead_status: "new",
      lead_need: "Консультация дерматолога в субботу",
      channel: "ig",
      external_chat_id: "ig:@aru_k",
      state: "bot",
      last_message: "Давайте на 11:30, пожалуйста.",
      last_message_at: "2026-12-06T08:10:00Z",
      contact: {
        id: "00000000-0000-4000-8000-000000000303",
        organization_id: "rakhat",
        display_name: "Аружан Касымова",
        phone: null,
        ig_username: "@aru_k",
        language: "ru",
        last_filial: "Абая — Манаса",
        pii_masked: false,
        created_at: "2026-12-06T07:00:00Z",
      },
    },
  ];
}

function makeMessagesMap(): Record<string, DialogMessageDTO[]> {
  return {
    "00000000-0000-4000-8000-000000000602": [
      {
        id: "m-1",
        dialog_id: "00000000-0000-4000-8000-000000000602",
        sender_type: "patient",
        body: "Добрый день, есть ли семейная скидка на УЗИ?",
        created_at: "2026-12-06T08:28:00Z",
      },
      {
        id: "m-2",
        dialog_id: "00000000-0000-4000-8000-000000000602",
        sender_type: "bot",
        body: "Подключаю администратора клиники «Рахат».",
        created_at: "2026-12-06T08:30:00Z",
      },
    ],
    "00000000-0000-4000-8000-000000000601": [
      {
        id: "m-3",
        dialog_id: "00000000-0000-4000-8000-000000000601",
        sender_type: "patient",
        body: "Здравствуйте! Есть ли запись к дерматологу на субботу?",
        created_at: "2026-12-06T08:05:00Z",
      },
      {
        id: "m-4",
        dialog_id: "00000000-0000-4000-8000-000000000601",
        sender_type: "bot",
        body: "В субботу свободны окна в 11:30 и 14:00.",
        created_at: "2026-12-06T08:07:00Z",
      },
      {
        id: "m-5",
        dialog_id: "00000000-0000-4000-8000-000000000601",
        sender_type: "patient",
        body: "Давайте на 11:30, пожалуйста.",
        created_at: "2026-12-06T08:10:00Z",
      },
    ],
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

describe("DialogsPage (Open Lines & Bot-to-Human handoff)", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("opens @aru_k dialog, takes over from AI bot, sends operator reply, closes dialog, and syncs badge", async () => {
    let dialogs = makeInitialDialogs();
    const messagesByDialog = makeMessagesMap();
    const onBadgesSync = vi.fn();

    const buildCounts = () => ({
      total: dialogs.length,
      bot: dialogs.filter((d) => d.state === "bot").length,
      need_operator: dialogs.filter((d) => d.state === "need_operator").length,
      night_callback: dialogs.filter((d) => d.state === "night_callback").length,
      closed_by_bot: dialogs.filter((d) => d.state === "closed_by_bot").length,
      closed: dialogs.filter((d) => d.state === "closed").length,
    });

    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";

      if (url.startsWith("/api/dialogs") && method === "GET" && !url.includes("/messages")) {
        const counts = buildCounts();
        return jsonResponse({
          items: dialogs,
          counts,
          need_operator_count: counts.need_operator,
        });
      }

      const msgMatch = url.match(/^\/api\/dialogs\/([^/]+)\/messages/);
      if (msgMatch && method === "GET") {
        const id = msgMatch[1];
        const dlg = dialogs.find((d) => d.id === id);
        return jsonResponse({
          dialog: dlg,
          messages: messagesByDialog[id] ?? [],
        });
      }

      if (msgMatch && method === "POST") {
        const id = msgMatch[1];
        const parsed = JSON.parse(String(init?.body ?? "{}")) as { body: string };
        const newMsg: DialogMessageDTO = {
          id: "m-op-1",
          dialog_id: id,
          sender_type: "operator",
          sender_id: OPERATOR_USER.id,
          body: parsed.body,
          created_at: "2026-12-06T08:40:00Z",
        };
        messagesByDialog[id] = [...(messagesByDialog[id] ?? []), newMsg];
        dialogs = dialogs.map((d) =>
          d.id === id
            ? {
                ...d,
                last_message: parsed.body,
                last_message_at: newMsg.created_at,
              }
            : d,
        );
        const updated = dialogs.find((d) => d.id === id)!;
        return jsonResponse(
          {
            dialog: updated,
            message: newMsg,
            external_message_id: "omni-fix-1",
          },
          201,
        );
      }

      const takeoverMatch = url.match(/^\/api\/dialogs\/([^/]+)\/takeover/);
      if (takeoverMatch && method === "POST") {
        const id = takeoverMatch[1];
        dialogs = dialogs.map((d) =>
          d.id === id ? { ...d, state: "need_operator" } : d,
        );
        const updated = dialogs.find((d) => d.id === id)!;
        return jsonResponse({
          dialog: updated,
          previous_state: "bot",
          bot_paused: true,
          paused_at: "2026-12-06T08:35:00Z",
        });
      }

      const releaseMatch = url.match(/^\/api\/dialogs\/([^/]+)\/release/);
      if (releaseMatch && method === "POST") {
        const id = releaseMatch[1];
        const parsed = JSON.parse(String(init?.body ?? "{}")) as {
          action: "bot" | "close";
        };
        const nextState = parsed.action === "bot" ? "bot" : "closed";
        dialogs = dialogs.map((d) =>
          d.id === id ? { ...d, state: nextState } : d,
        );
        const updated = dialogs.find((d) => d.id === id)!;
        return jsonResponse({
          dialog: updated,
          previous_state: "need_operator",
          action: parsed.action,
          bot_paused: false,
        });
      }

      return jsonResponse({}, 404);
    });

    vi.stubGlobal("fetch", fetchMock);

    render(
      <DialogsPage
        user={OPERATOR_USER}
        searchQuery=""
        onBadgesSync={onBadgesSync}
      />,
    );

    // Wait for list to load and initial badge sync (1 need_operator).
    await waitFor(() => {
      expect(screen.getByTestId("dialog-item-00000000-0000-4000-8000-000000000601")).toBeInTheDocument();
      expect(onBadgesSync).toHaveBeenCalledWith(1);
    });

    // Click @aru_k dialog (initially state = "bot" -> "Бот отвечает").
    fireEvent.click(
      screen.getByTestId("dialog-item-00000000-0000-4000-8000-000000000601"),
    );

    await waitFor(() => {
      expect(screen.getByTestId("active-dialog-state")).toHaveTextContent(
        "Бот отвечает",
      );
      expect(screen.getByTestId("open-linked-lead")).toHaveTextContent(
        "Заявка L-1039",
      );
    });

    // Click "Взять диалог у бота" -> status becomes "Нужен оператор", badge recalculates to 2.
    fireEvent.click(screen.getByTestId("btn-takeover-dialog"));

    await waitFor(() => {
      expect(screen.getByTestId("active-dialog-state")).toHaveTextContent(
        "Нужен оператор",
      );
      expect(onBadgesSync).toHaveBeenCalledWith(2);
    });

    // Send operator message and confirm it renders in the message feed.
    fireEvent.change(screen.getByTestId("dialog-message-input"), {
      target: { value: "Здравствуйте! Подтверждаю запись на субботу в 11:30." },
    });
    fireEvent.click(screen.getByTestId("btn-send-message"));

    await waitFor(() => {
      const feed = screen.getByTestId("dialog-messages-feed");
      expect(feed).toHaveTextContent(
        "Здравствуйте! Подтверждаю запись на субботу в 11:30.",
      );
      expect(screen.getByTestId("dialog-message-operator")).toBeInTheDocument();
    });

    // Close dialog -> status becomes "Закрыт" and badge recalculates back down to 1.
    fireEvent.click(screen.getByTestId("btn-close-dialog"));

    await waitFor(() => {
      expect(screen.getByTestId("active-dialog-state")).toHaveTextContent(
        "Закрыт",
      );
      expect(onBadgesSync).toHaveBeenCalledWith(1);
      expect(screen.queryByTestId("dialog-message-input")).not.toBeInTheDocument();
    });

    vi.unstubAllGlobals();
  });

  it("enforces read-only PII Masking for topmd_support and blocks topmd_team", async () => {
    const { rerender } = render(
      <DialogsPage user={TEAM_USER} searchQuery="" onBadgesSync={vi.fn()} />,
    );
    expect(
      screen.getByText(/Диалоги пациентов недоступны для роли «Команда TopMD»/),
    ).toBeInTheDocument();

    const maskedDialog: DialogDTO = {
      ...makeInitialDialogs()[0],
      external_chat_id: "wa:••••",
      contact: {
        ...makeInitialDialogs()[0].contact,
        display_name: "Пациент …1040",
        phone: "+7 ••• ••• 1040",
        pii_masked: true,
      },
    };

    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.includes("/messages")) {
        return jsonResponse({
          dialog: maskedDialog,
          messages: [
            {
              id: "m-s-1",
              dialog_id: maskedDialog.id,
              sender_type: "patient",
              body: "Нужна запись на УЗИ",
              created_at: "2026-12-06T08:28:00Z",
            },
          ],
        });
      }
      return jsonResponse({
        items: [maskedDialog],
        counts: {
          total: 1,
          bot: 0,
          need_operator: 1,
          night_callback: 0,
          closed_by_bot: 0,
          closed: 0,
        },
        need_operator_count: 1,
      });
    });
    vi.stubGlobal("fetch", fetchMock);

    rerender(
      <DialogsPage user={SUPPORT_USER} searchQuery="" onBadgesSync={vi.fn()} />,
    );

    await waitFor(() => {
      expect(
        screen.getByText(/Режим поддержки \(PII Masking, только чтение\)/),
      ).toBeInTheDocument();
      expect(screen.getAllByText("Пациент …1040").length).toBeGreaterThan(0);
    });
    expect(screen.queryByTestId("btn-takeover-dialog")).not.toBeInTheDocument();
    expect(screen.queryByTestId("dialog-message-input")).not.toBeInTheDocument();

    vi.unstubAllGlobals();
  });

  it("refreshes open dialog messages on SSE realtimeTick without page reload", async () => {
    const dialogs = makeInitialDialogs();
    const messagesByDialog = makeMessagesMap();
    let includeIncoming = false;

    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      const msgMatch = url.match(/^\/api\/dialogs\/([^/]+)\/messages/);
      if (msgMatch) {
        const id = msgMatch[1];
        const baseMsgs = messagesByDialog[id] ?? [];
        const msgs =
          includeIncoming && id === "00000000-0000-4000-8000-000000000602"
            ? [
                ...baseMsgs,
                {
                  id: "m-sse-live",
                  dialog_id: id,
                  sender_type: "patient" as const,
                  body: "Спасибо, жду подтверждения по скидке!",
                  created_at: "2026-12-06T08:45:00Z",
                },
              ]
            : baseMsgs;
        return jsonResponse({
          dialog: dialogs.find((d) => d.id === id),
          messages: msgs,
        });
      }
      return jsonResponse({
        items: dialogs,
        counts: {
          total: dialogs.length,
          bot: 1,
          need_operator: 1,
          night_callback: 0,
          closed_by_bot: 0,
          closed: 0,
        },
        need_operator_count: 1,
      });
    });

    vi.stubGlobal("fetch", fetchMock);

    const { rerender } = render(
      <DialogsPage
        user={OPERATOR_USER}
        searchQuery=""
        onBadgesSync={vi.fn()}
        realtimeTick={0}
        lastUpdatedDialogId={null}
      />,
    );

    await waitFor(() => {
      expect(screen.getByTestId("dialog-messages-feed")).toHaveTextContent(
        "Подключаю администратора клиники «Рахат».",
      );
    });

    includeIncoming = true;
    rerender(
      <DialogsPage
        user={OPERATOR_USER}
        searchQuery=""
        onBadgesSync={vi.fn()}
        realtimeTick={1}
        lastUpdatedDialogId="00000000-0000-4000-8000-000000000602"
      />,
    );

    await waitFor(() => {
      expect(screen.getByTestId("dialog-messages-feed")).toHaveTextContent(
        "Спасибо, жду подтверждения по скидке!",
      );
    });

    vi.unstubAllGlobals();
  });
});

describe("DialogsPage — CRM-19", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("creates a lead for a dialog without one and shows the operator's name on replies", async () => {
    const dialogId = "00000000-0000-4000-8000-000000000601";
    let dialogs = makeInitialDialogs().map((d) =>
      d.id === dialogId
        ? { ...d, lead_id: undefined, lead_code: undefined, lead_status: undefined, lead_need: undefined }
        : d,
    );
    const messages: DialogMessageDTO[] = [
      {
        id: "m-op",
        dialog_id: dialogId,
        sender_type: "operator",
        sender_id: OPERATOR_USER.id,
        sender_name: "Оператор 1 (Айгерим)",
        body: "Добрый день! Уточню расписание.",
        created_at: "2026-12-06T08:12:00Z",
      },
    ];
    const posted: string[] = [];

    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === `/api/dialogs/${dialogId}/lead` && method === "POST") {
        posted.push(url);
        dialogs = dialogs.map((d) =>
          d.id === dialogId
            ? { ...d, lead_id: "lead-new", lead_code: "L-1042", lead_status: "new" }
            : d,
        );
        return jsonResponse(
          { id: "lead-new", code: "L-1042", status: "new", need: "Запись к дерматологу", deduplicated: false, timeline: [] },
          201,
        );
      }
      if (url.startsWith(`/api/dialogs/${dialogId}/messages`)) {
        return jsonResponse({ dialog: dialogs.find((d) => d.id === dialogId), messages });
      }
      if (url.startsWith("/api/dialogs") && method === "GET") {
        return jsonResponse({
          items: dialogs,
          counts: { total: 2, bot: 1, need_operator: 1, night_callback: 0, closed_by_bot: 0, closed: 0 },
          need_operator_count: 1,
        });
      }
      return jsonResponse({}, 404);
    });
    vi.stubGlobal("fetch", fetchMock);

    render(<DialogsPage user={OPERATOR_USER} searchQuery="" onBadgesSync={vi.fn()} />);

    fireEvent.click(await screen.findByTestId(`dialog-item-${dialogId}`));
    await waitFor(() => {
      expect(screen.getByTestId("dialog-message-operator")).toHaveTextContent("Оператор 1 (Айгерим)");
    });
    expect(screen.queryByTestId("open-linked-lead")).not.toBeInTheDocument();

    fireEvent.click(screen.getByTestId("create-lead-from-dialog"));
    await waitFor(() => {
      expect(screen.getByTestId("open-linked-lead")).toHaveTextContent("Заявка L-1042");
    });
    expect(screen.getByText("Создана заявка L-1042")).toBeInTheDocument();
    expect(screen.queryByTestId("create-lead-from-dialog")).not.toBeInTheDocument();
    expect(posted).toHaveLength(1);
  });

  it("does not offer «Создать заявку» to topmd_support", async () => {
    const dialogId = "00000000-0000-4000-8000-000000000601";
    const dialogs = makeInitialDialogs().map((d) =>
      d.id === dialogId ? { ...d, lead_id: undefined, lead_code: undefined } : d,
    );
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        if (url.startsWith(`/api/dialogs/${dialogId}/messages`)) {
          return jsonResponse({ dialog: dialogs.find((d) => d.id === dialogId), messages: [] });
        }
        if (url.startsWith("/api/dialogs")) {
          return jsonResponse({
            items: dialogs,
            counts: { total: 2, bot: 1, need_operator: 1, night_callback: 0, closed_by_bot: 0, closed: 0 },
            need_operator_count: 1,
          });
        }
        return jsonResponse({}, 404);
      }),
    );

    render(<DialogsPage user={SUPPORT_USER} searchQuery="" onBadgesSync={vi.fn()} />);
    fireEvent.click(await screen.findByTestId(`dialog-item-${dialogId}`));
    await waitFor(() => {
      expect(screen.getByTestId("active-dialog-state")).toBeInTheDocument();
    });
    expect(screen.queryByTestId("create-lead-from-dialog")).not.toBeInTheDocument();
  });
});
