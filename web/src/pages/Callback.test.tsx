import { cleanup, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, expect, test, vi } from "vitest";
import { ApiError } from "../api";
import Callback from "./Callback";

const completeLogin = vi.fn();
vi.mock("../oauth", async (orig) => ({
  ...(await orig<typeof import("../oauth")>()),
  completeLogin: (...a: unknown[]) => completeLogin(...a),
}));
vi.mock("../config", () => ({
  getConfig: async () => ({ forge: "gitlab", forge_url: "https://gitlab.example.com", client_id: "c", token_login: false }),
}));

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
