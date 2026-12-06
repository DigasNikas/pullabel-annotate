import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { afterEach, expect, test } from "vitest";
import { KeyList } from "./KeyList";

function Harness({ initial = [""] }: { initial?: string[] }) {
  const [keys, setKeys] = useState(initial);
  return (
    <>
      <KeyList value={keys} onChange={setKeys} />
      <output data-testid="keys">{JSON.stringify(keys)}</output>
    </>
  );
}

const keys = () => JSON.parse(screen.getByTestId("keys").textContent!);

afterEach(cleanup);

test("KeyList: Enter adds the next label and moves to it", async () => {
  render(<Harness />);
  await userEvent.setup().type(screen.getByLabelText("Label 1"), "low{Enter}medium{Enter}high");
  expect(keys()).toEqual(["low", "medium", "high"]);
  expect(document.activeElement).toBe(screen.getByLabelText("Label 3"));
});

test("KeyList: + Add label adds an empty row", async () => {
  render(<Harness initial={["low"]} />);
  await userEvent.setup().click(screen.getByRole("button", { name: "+ Add label" }));
  expect(keys()).toEqual(["low", ""]);
  expect(document.activeElement).toBe(screen.getByLabelText("Label 2"));
});

test("KeyList: remove a label, and Backspace on an empty row removes it", async () => {
  render(<Harness initial={["low", "medium", "high"]} />);
  const user = userEvent.setup();
  await user.click(screen.getByRole("button", { name: "Remove label 2" }));
  expect(keys()).toEqual(["low", "high"]);
  await user.click(screen.getByRole("button", { name: "+ Add label" }));
  await user.keyboard("{Backspace}");
  expect(keys()).toEqual(["low", "high"]);
  expect(document.activeElement).toBe(screen.getByLabelText("Label 2"));
});

test("KeyList: pasting several lines makes several labels", async () => {
  render(<Harness />);
  const user = userEvent.setup();
  await user.click(screen.getByLabelText("Label 1"));
  await user.paste("low\nmedium\n\nhigh");
  expect(keys()).toEqual(["low", "medium", "high"]);
});

test("KeyList: shows shortcuts, a preview of the rater buttons, and flags duplicates", async () => {
  render(<Harness initial={["low", "high", "low"]} />);
  const preview = screen.getByRole("group", { name: "Raters will see" });
  expect(preview.textContent).toContain("1low");
  expect(preview.textContent).toContain("2high");
  expect(screen.getByText("Already listed")).toBeTruthy();
});
