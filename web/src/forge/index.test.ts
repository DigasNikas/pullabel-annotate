import { afterEach, expect, test, vi } from "vitest";
import { getConfig } from "../config";
import { testConfig } from "../test-helpers";
import { getUser } from "./index";
import * as gitea from "./gitea";
import * as gitlab from "./gitlab";

vi.mock("../config", () => ({ getConfig: vi.fn() }));
vi.mock("./gitea", async (orig) => ({ ...(await orig<typeof import("./gitea")>()), getUser: vi.fn() }));
vi.mock("./gitlab", async (orig) => ({ ...(await orig<typeof import("./gitlab")>()), getUser: vi.fn() }));

afterEach(() => vi.resetAllMocks());

test("the forge client goes to the configured forge", async () => {
  vi.mocked(getConfig).mockResolvedValue(testConfig());
  vi.mocked(gitlab.getUser).mockResolvedValue({ id: 1, username: "uma", name: "" });
  expect(await getUser(1)).toEqual({ id: 1, username: "uma", name: "" });
});

test("Gitea and Forgejo share one client", async () => {
  vi.mocked(gitea.getUser).mockResolvedValue({ id: 2, username: "bo", name: "" });
  for (const forge of ["gitea", "forgejo"] as const) {
    vi.mocked(getConfig).mockResolvedValue(testConfig({ forge }));
    expect(await getUser(2)).toEqual({ id: 2, username: "bo", name: "" });
  }
});

test("the forge client says so when the forge isn't supported", async () => {
  vi.mocked(getConfig).mockResolvedValue(testConfig({ forge: "bitbucket" as "github" }));
  await expect(getUser(1)).rejects.toThrow(/doesn't support the forge "bitbucket"/);
});
