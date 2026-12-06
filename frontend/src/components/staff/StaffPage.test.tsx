import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ChangePasswordModal } from "@/components/auth/ChangePasswordModal";
import { SetPasswordPage } from "@/components/auth/SetPasswordPage";
import { StaffPage } from "@/components/staff/StaffPage";
import type { StaffUserDTO, UserProfile } from "@/types/crm";

const ADMIN_USER: UserProfile = {
  id: "00000000-0000-4000-8000-000000000102",
  organization_id: "rakhat",
  organization_name: "Клиника «Рахат»",
  email: "admin@rakhat.kz",
  full_name: "Администратор (Рахат)",
  role: "clinic_admin",
  pii_masked: false,
  must_change_password: false,
};

const OPERATOR_USER: UserProfile = {
  id: "00000000-0000-4000-8000-000000000101",
  organization_id: "rakhat",
  organization_name: "Клиника «Рахат»",
  email: "operator@rakhat.kz",
  full_name: "Оператор 1 (Айгерим)",
  role: "clinic_operator",
  pii_masked: false,
  must_change_password: true,
};

const INITIAL_STAFF: StaffUserDTO[] = [
  {
    id: ADMIN_USER.id,
    organization_id: "rakhat",
    email: "admin@rakhat.kz",
    full_name: "Администратор (Рахат)",
    role: "clinic_admin",
    is_active: true,
    must_change_password: false,
    created_at: "2026-12-05T10:00:00Z",
  },
  {
    id: OPERATOR_USER.id,
    organization_id: "rakhat",
    email: "operator@rakhat.kz",
    full_name: "Оператор 1 (Айгерим)",
    role: "clinic_operator",
    is_active: true,
    must_change_password: false,
    created_at: "2026-12-05T10:05:00Z",
  },
];

function jsonResponse(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
    text: async () => JSON.stringify(body),
  } as Response;
}

describe("StaffPage, ChangePasswordModal and SetPasswordPage (CRM-18)", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("restricts StaffPage for clinic_operator without calling /api/users", () => {
    const fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);

    render(<StaffPage user={OPERATOR_USER} />);

    expect(
      screen.getByText("Раздел доступен только администратору клиники"),
    ).toBeInTheDocument();
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("lets clinic_admin add staff via temp password and invite link, reset password, and deactivate", async () => {
    let staffList = [...INITIAL_STAFF];

    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";

      if (url === "/api/users" && method === "GET") {
        return jsonResponse({ items: staffList });
      }

      if (url === "/api/users" && method === "POST") {
        const body = JSON.parse(String(init?.body ?? "{}")) as {
          full_name: string;
          email: string;
          role: "clinic_operator" | "clinic_admin";
          mode: "temporary_password" | "invite_link";
        };
        const created: StaffUserDTO = {
          id:
            body.mode === "invite_link"
              ? "00000000-0000-4000-8000-000000001102"
              : "00000000-0000-4000-8000-000000001101",
          organization_id: "rakhat",
          email: body.email.toLowerCase(),
          full_name: body.full_name,
          role: body.role,
          is_active: true,
          must_change_password: true,
          created_at: "2026-12-06T12:00:00Z",
        };
        staffList = [created, ...staffList];
        if (body.mode === "invite_link") {
          return jsonResponse(
            {
              user: created,
              mode: "invite_link",
              action_link_path: "/set-password?token=invite-token-xyz",
              action_token_expires_at: "2026-12-07T12:00:00Z",
            },
            201,
          );
        }
        return jsonResponse(
          {
            user: created,
            mode: "temporary_password",
            temporary_password: "TempPass!99",
          },
          201,
        );
      }

      if (url.endsWith("/reset-password") && method === "POST") {
        const updated = { ...INITIAL_STAFF[1], must_change_password: true };
        return jsonResponse({
          user: updated,
          mode: "reset_link",
          action_link_path: "/set-password?token=reset-token-abc",
          action_token_expires_at: "2026-12-07T12:00:00Z",
        });
      }

      if (url.startsWith("/api/users/") && method === "PATCH") {
        const body = JSON.parse(String(init?.body ?? "{}")) as {
          is_active?: boolean;
          role?: "clinic_operator" | "clinic_admin";
        };
        const id = url.replace("/api/users/", "");
        staffList = staffList.map((u) =>
          u.id === id
            ? {
                ...u,
                ...(body.is_active !== undefined
                  ? { is_active: body.is_active }
                  : {}),
                ...(body.role !== undefined ? { role: body.role } : {}),
              }
            : u,
        );
        const updated = staffList.find((u) => u.id === id);
        return jsonResponse({ user: updated });
      }

      return jsonResponse({}, 404);
    });
    vi.stubGlobal("fetch", fetchMock);

    render(<StaffPage user={ADMIN_USER} />);

    await waitFor(() => {
      expect(screen.getByText("Оператор 1 (Айгерим)")).toBeInTheDocument();
    });

    // 1. Add operator with temporary password (Variant A)
    fireEvent.click(screen.getByTestId("add-staff-btn"));
    fireEvent.change(screen.getByLabelText("Имя и фамилия"), {
      target: { value: "Мадина Серикова" },
    });
    fireEvent.change(screen.getByLabelText("Email (логин для входа)"), {
      target: { value: "madina@rakhat.kz" },
    });
    fireEvent.click(
      screen.getAllByRole("button", { name: "Добавить сотрудника" }).at(-1)!,
    );

    await waitFor(() => {
      expect(screen.getByTestId("created-temp-password")).toHaveTextContent(
        "TempPass!99",
      );
    });
    fireEvent.click(screen.getByRole("button", { name: "Готово" }));

    // 2. Add operator with one-time invite link (Variant B)
    fireEvent.click(screen.getByTestId("add-staff-btn"));
    fireEvent.change(screen.getByLabelText("Имя и фамилия"), {
      target: { value: "Алия Нурпеисова" },
    });
    fireEvent.change(screen.getByLabelText("Email (логин для входа)"), {
      target: { value: "aliya@rakhat.kz" },
    });
    fireEvent.click(screen.getByText("Одноразовая ссылка"));
    fireEvent.click(
      screen.getAllByRole("button", { name: "Добавить сотрудника" }).at(-1)!,
    );

    await waitFor(() => {
      const input = screen.getByTestId("created-invite-link") as HTMLInputElement;
      expect(input.value).toContain("/set-password?token=invite-token-xyz");
    });
    fireEvent.click(screen.getByRole("button", { name: "Готово" }));

    // 3. Reset password of Оператор 1 via reset link
    const opRow = screen.getByTestId("staff-row-operator@rakhat.kz");
    fireEvent.click(
      opRow.querySelector("button:first-of-type") as HTMLButtonElement,
    );
    fireEvent.click(screen.getByText("Ссылка сброса"));
    fireEvent.click(
      screen.getAllByRole("button", { name: "Сбросить пароль" }).at(-1)!,
    );

    await waitFor(() => {
      const linkInput = screen.getByTestId(
        "reset-action-link",
      ) as HTMLInputElement;
      expect(linkInput.value).toContain("/set-password?token=reset-token-abc");
    });
    fireEvent.click(screen.getByRole("button", { name: "Готово" }));

    // 4. Deactivate Оператор 1 with confirmation modal
    const deactivateButtons = opRow.querySelectorAll("button");
    fireEvent.click(deactivateButtons[1]);
    expect(screen.getByText("Отключить сотрудника?")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Отключить доступ" }));

    await waitFor(() => {
      expect(opRow).toHaveTextContent("Отключён");
    });
  });

  it("allows any authenticated user to change own password via ChangePasswordModal", async () => {
    const onSuccess = vi.fn();
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      if (String(input) === "/api/auth/password") {
        return jsonResponse({
          user: { ...OPERATOR_USER, must_change_password: false },
        });
      }
      return jsonResponse({}, 404);
    });
    vi.stubGlobal("fetch", fetchMock);

    render(
      <ChangePasswordModal
        open={true}
        onClose={vi.fn()}
        onSuccess={onSuccess}
      />,
    );

    fireEvent.change(screen.getByLabelText("Текущий пароль"), {
      target: { value: "TempPass!99" },
    });
    fireEvent.change(screen.getByLabelText("Новый пароль"), {
      target: { value: "MyOwnSecret123!" },
    });
    fireEvent.change(screen.getByLabelText("Повторите новый пароль"), {
      target: { value: "MyOwnSecret123!" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Сохранить пароль" }));

    await waitFor(() => {
      expect(screen.getByText("Пароль успешно изменён")).toBeInTheDocument();
    });
    expect(onSuccess).toHaveBeenCalledWith(
      expect.objectContaining({ must_change_password: false }),
    );
  });

  it("renders SetPasswordPage for a valid invite token and completes setup", async () => {
    const onSuccess = vi.fn();
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.startsWith("/api/auth/action-token")) {
        return jsonResponse({
          purpose: "invite",
          email: "aliya@rakhat.kz",
          full_name: "Алия Нурпеисова",
          organization_name: "Клиника «Рахат»",
          expires_at: "2026-12-07T12:00:00Z",
        });
      }
      if (url === "/api/auth/setup-password") {
        return jsonResponse({
          user: {
            ...OPERATOR_USER,
            email: "aliya@rakhat.kz",
            full_name: "Алия Нурпеисова",
            must_change_password: false,
          },
        });
      }
      return jsonResponse({}, 404);
    });
    vi.stubGlobal("fetch", fetchMock);

    render(
      <SetPasswordPage
        token="valid-invite-token-123456"
        onSuccess={onSuccess}
        onGoToLogin={vi.fn()}
      />,
    );

    await waitFor(() => {
      expect(screen.getByText("Активация аккаунта")).toBeInTheDocument();
    });
    expect(screen.getByText("Алия Нурпеисова")).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText("Новый пароль"), {
      target: { value: "AliyaSecure123!" },
    });
    fireEvent.change(screen.getByLabelText("Повторите пароль"), {
      target: { value: "AliyaSecure123!" },
    });
    fireEvent.click(
      screen.getByRole("button", { name: "Установить пароль и войти" }),
    );

    await waitFor(() => {
      expect(onSuccess).toHaveBeenCalledWith(
        expect.objectContaining({
          email: "aliya@rakhat.kz",
          must_change_password: false,
        }),
      );
    });
  });
});
