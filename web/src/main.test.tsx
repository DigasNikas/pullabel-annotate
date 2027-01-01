import { screen } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import { serveUnder } from "./test-helpers";

vi.mock("./App", async () => {
  const { useLocation } = await import("react-router-dom");
  return {
    default: function Where() {
      return <output>{useLocation().pathname}</output>;
    },
  };
});

test("paths in the app start after the forge's address", async () => {
  serveUnder("/acme");
  document.body.innerHTML = '<div id="root"></div>';
  history.replaceState(null, "", "/acme/datasets/d1");
  await import("./main");
  expect((await screen.findByRole("status")).textContent).toBe("/datasets/d1");
});
