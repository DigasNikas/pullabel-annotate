import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test } from "vitest";
import { Title } from "./Title";

afterEach(cleanup);

const show = (text: string) =>
  render(
    <h2>
      <Title text={text} />
    </h2>,
  ).container.querySelector("h2")!;

test("backticks in a title are code, as on the forge", () => {
  const h = show("fix(`mr create`): keep `--fill` and $HOME");
  expect([...h.querySelectorAll("code")].map((c) => c.textContent)).toEqual(["mr create", "--fill"]);
  expect(h.textContent).toBe("fix(mr create): keep --fill and $HOME");
});

test("a lone backtick, and a title without any, stay as they are", () => {
  expect(show("It`s fine").textContent).toBe("It`s fine");
  cleanup();
  expect(show("Plain").innerHTML).toBe("Plain");
});

test("an emoji's name shows as the emoji", async () => {
  show(":sparkles: Add `:tada:`");
  expect(await screen.findByText(/✨/)).toBeTruthy();
  expect(screen.getByRole("heading").textContent).toBe("✨ Add :tada:");
});
