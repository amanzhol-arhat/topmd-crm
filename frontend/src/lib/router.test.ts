import { describe, expect, it } from "vitest";
import { buildPath, isSafeInternalPath, parseRoute } from "./router";

describe("router", () => {
  it("parses section and nested params", () => {
    expect(parseRoute("/leads")).toEqual({ isLogin: false, section: "leads", params: [] });
    expect(parseRoute("/leads/L-1041/")).toEqual({
      isLogin: false,
      section: "leads",
      params: ["L-1041"],
    });
    expect(parseRoute("/contacts/abc/history").params).toEqual(["abc", "history"]);
    expect(parseRoute("/tasks/%D0%B7").params).toEqual(["з"]);
    expect(parseRoute("/login").isLogin).toBe(true);
    expect(parseRoute("/unknown/x")).toEqual({ isLogin: false, section: "leads", params: [] });
  });

  it("builds paths with encoded segments and non-empty query values", () => {
    expect(buildPath(["leads"])).toBe("/leads");
    expect(buildPath(["leads", "L-1041"], { view: "list", channel: null, org: "" })).toBe(
      "/leads/L-1041?view=list",
    );
    expect(buildPath(["login"], { next: "/leads/L-1041?view=list" })).toBe(
      "/login?next=%2Fleads%2FL-1041%3Fview%3Dlist",
    );
  });

  it("accepts only same-origin in-app redirect targets", () => {
    expect(isSafeInternalPath("/leads/L-1041?view=list")).toBe(true);
    expect(isSafeInternalPath("//evil.example")).toBe(false);
    expect(isSafeInternalPath("/\\evil.example")).toBe(false);
    expect(isSafeInternalPath("https://evil.example")).toBe(false);
    expect(isSafeInternalPath("/login?next=/leads")).toBe(false);
    expect(isSafeInternalPath(null)).toBe(false);
  });
});
