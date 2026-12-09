import { afterEach, expect, test, vi } from "vitest";
import { api, ApiError, Unauthenticated } from "./api";

afterEach(() => vi.unstubAllGlobals());

test("throws Unauthenticated on 401", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => new Response('{"error":"unauthenticated"}', { status: 401 })),
  );
  await expect(api.get("/api/me")).rejects.toBeInstanceOf(Unauthenticated);
});

test("throws ApiError with the server's code", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => new Response('{"error":"conflict"}', { status: 409 })),
  );
  const err = await api.send("PUT", "/api/x", { key: "a" }).catch((e) => e);
  expect(err).toBeInstanceOf(ApiError);
  expect(err.status).toBe(409);
  expect(err.code).toBe("conflict");
});

test("sends Content-Type application/json on mutations", async () => {
  const fetchMock = vi.fn(async () => new Response(null, { status: 204 }));
  vi.stubGlobal("fetch", fetchMock);
  const out = await api.send("POST", "/api/datasets/x/items/1/2/skip");
  expect(out).toBeUndefined();
  const [, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
  expect(init.method).toBe("POST");
  expect(new Headers(init.headers).get("Content-Type")).toBe("application/json");
  expect(init.credentials).toBe("same-origin");
});

test("parses JSON responses", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => new Response('{"user":{"id":1}}', { status: 200 })),
  );
  expect(await api.get<{ user: { id: number } }>("/api/me")).toEqual({ user: { id: 1 } });
});
