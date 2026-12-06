import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { afterEach, expect, test, vi } from "vitest";
import { Picker, type Option } from "./Picker";

const all: Option[] = [
  { value: "42", label: "acme/api" },
  { value: "43", label: "acme/web" },
  { value: "44", label: "other/tool" },
];

function Harness({ load, initial = [] }: { load: (q: string) => Promise<Option[]>; initial?: Option[] }) {
  const [selected, setSelected] = useState<Option[]>(initial);
  return (
    <>
      <Picker id="projects" label="Projects" selected={selected} onChange={setSelected} load={load} emptyText="Nothing matches." />
      <output data-testid="value">{selected.map((o) => o.value).join(",")}</output>
    </>
  );
}

const filtering = (q: string) => Promise.resolve(all.filter((o) => o.label.includes(q)));

afterEach(cleanup);

test("Picker lists options on focus and adds the one clicked", async () => {
  const load = vi.fn(filtering);
  render(<Harness load={load} />);
  const user = userEvent.setup();
  await user.click(screen.getByRole("combobox", { name: "Projects" }));
  expect(load).toHaveBeenCalledWith("");
  await user.click(await screen.findByRole("option", { name: "acme/web" }));
  expect(screen.getByTestId("value").textContent).toBe("43");
  expect(screen.getByText("acme/web")).toBeTruthy();
});

test("Picker searches as you type and hides what's already picked", async () => {
  const load = vi.fn(filtering);
  render(<Harness load={load} initial={[all[0]]} />);
  const user = userEvent.setup();
  await user.type(screen.getByRole("combobox", { name: "Projects" }), "acme");
  await waitFor(() => expect(load).toHaveBeenLastCalledWith("acme"));
  expect(await screen.findByRole("option", { name: "acme/web" })).toBeTruthy();
  expect(screen.queryByRole("option", { name: "acme/api" })).toBeNull();
  expect(screen.queryByRole("option", { name: "other/tool" })).toBeNull();
});

test("Picker picks with the keyboard", async () => {
  render(<Harness load={filtering} />);
  const user = userEvent.setup();
  await user.click(screen.getByRole("combobox", { name: "Projects" }));
  await screen.findByRole("option", { name: "acme/api" });
  await user.keyboard("{ArrowDown}{Enter}");
  expect(screen.getByTestId("value").textContent).toBe("43");
});

test("Picker removes a picked option", async () => {
  render(<Harness load={filtering} initial={[all[0], all[1]]} />);
  await userEvent.setup().click(screen.getByRole("button", { name: "Remove acme/api" }));
  expect(screen.getByTestId("value").textContent).toBe("43");
});

test("Picker says when nothing matches", async () => {
  render(<Harness load={() => Promise.resolve([])} />);
  await userEvent.setup().click(screen.getByRole("combobox", { name: "Projects" }));
  expect(await screen.findByText("Nothing matches.")).toBeTruthy();
});
