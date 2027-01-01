import { cleanup, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, expect, test, vi } from "vitest";
import { ApiError } from "../api";
import { serveUnder, testConfig } from "../test-helpers";
import Callback from "./Callback";

const completeLogin = vi.fn();
vi.mock("../oauth", async (orig) => ({
  ...(await orig<typeof import("../oauth")>()),
  completeLogin: (...a: unknown[]) => completeLogin(...a),
}));
vi.mock("../config", () => ({ getConfig: async () => testConfig() }));

afterEach(() => {
  cleanup();
  completeLogin.mockReset();
});

test("Callback explains a sign-in refused for group membership", async () => {
  completeLogin.mockRejectedValue(new ApiError(403, "not_allowed"));
  render(
    <MemoryRouter>
      <Callback />
    </MemoryRouter>,
  );
  await screen.findByText(/isn't in a group allowed to use this Pullabel/);
  expect(screen.queryByText(/403/)).toBeNull();
});

test("Try again goes to the forge the sign-in was for", async () => {
  serveUnder("/acme");
  completeLogin.mockRejectedValue(new Error("no"));
  render(
    <MemoryRouter>
      <Callback />
    </MemoryRouter>,
  );
  expect((await screen.findByRole("link", { name: "Try again" })).getAttribute("href")).toBe("/acme/");
});

test("Callback doesn't blame the network when GitLab answered with an error", async () => {
  completeLogin.mockRejectedValue(new ApiError(502, "forge_unavailable"));
  render(
    <MemoryRouter>
      <Callback />
    </MemoryRouter>,
  );
  await screen.findByText(/GitLab didn't answer as expected/);
  expect(screen.queryByText(/Couldn't reach GitLab/)).toBeNull();
});
