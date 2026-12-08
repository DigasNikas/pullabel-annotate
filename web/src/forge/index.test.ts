import { afterEach, expect, test, vi } from "vitest";
import { getConfig } from "../config";
import { getUser } from "./index";
import * as gitlab from "./gitlab";

vi.mock("../config", () => ({ getConfig: vi.fn() }));
vi.mock("./gitlab", async (orig) => ({ ...(await orig<typeof import("./gitlab")>()), getUser: vi.fn() }));

afterEach(() => vi.resetAllMocks());

test("the forge client goes to the configured forge", async () => {
  vi.mocked(getConfig).mockResolvedValue({ forge: "gitlab", forge_url: "https://gitlab.example.com", client_id: "", token_login: true });
  vi.mocked(gitlab.getUser).mockResolvedValue({ id: 1, username: "uma" });
  expect(await getUser(1)).toEqual({ id: 1, username: "uma" });
});

test("the forge client says so when the forge isn't supported", async () => {
  vi.mocked(getConfig).mockResolvedValue({ forge: "gitea" as "gitlab", forge_url: "https://x", client_id: "", token_login: true });
  await expect(getUser(1)).rejects.toThrow(/doesn't support the forge "gitea"/);
});
