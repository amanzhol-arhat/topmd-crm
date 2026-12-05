import { render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";

describe("App", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("renders TopMD CRM shell and healthcheck status", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue({
        ok: true,
        json: async () => ({
          status: "ok",
          source: "fixtures",
          timestamp: "2026-12-05T16:00:00Z",
          dependencies: {
            postgres: { status: "ok" },
            valkey: { status: "ok" },
          },
        }),
      }),
    );

    render(<App />);

    expect(screen.getByText("TopMD CRM")).toBeInTheDocument();
    await waitFor(() => {
      expect(screen.getByText("Демо-данные")).toBeInTheDocument();
    });
    expect(screen.getAllByText("ok")).toHaveLength(3);
  });
});
