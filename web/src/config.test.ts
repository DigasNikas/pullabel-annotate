import { afterEach, expect, test, vi } from "vitest";
import { api } from "./api";
import { getConfig } from "./config";
import { testConfig } from "./test-helpers";

afterEach(() => vi.unstubAllGlobals());

// The server refuses requests meant for another forge, so a page left open
// while its forge was replaced can't hand that one's tokens to the new one.
test("once the page knows its forge, every request says which it is", async () => {
  const fetchMock = vi.fn(async (_url: string, _init: RequestInit) => new Response(JSON.stringify(testConfig({ id: "f7" }))));
  vi.stubGlobal("fetch", fetchMock);
  expect((await getConfig()).id).toBe("f7");
  await api.get("/api/me");
  await api.send("POST", "/api/session", { access_token: "t" });
  await getConfig(); // asked once
  const forges = fetchMock.mock.calls.map(([, init]) => new Headers(init.headers).get("Pullabel-Forge"));
  expect(forges).toEqual([null, "f7", "f7"]);
});
