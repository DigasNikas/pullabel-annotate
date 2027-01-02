import { expect, test } from "vitest";
import { isShortcut, shortcutFor } from "./keys";

test("shortcutFor maps the first nine keys to 1-9", () => {
  expect(shortcutFor(0)).toBe("1");
  expect(shortcutFor(8)).toBe("9");
  expect(shortcutFor(9)).toBeNull();
  expect(shortcutFor(-1)).toBeNull();
});

test("isShortcut: a key pressed anywhere but in a field that takes text", () => {
  document.body.innerHTML = `<p>text</p><button>b</button><input type="checkbox"><input type="text"><input type="number"><input type="date">
    <input class="bare"><textarea></textarea><select><option>o</option></select>`;
  const shortcut = (selector: string, over: KeyboardEventInit = {}) => {
    let was = false;
    const on = (e: KeyboardEvent) => void (was = isShortcut(e));
    window.addEventListener("keydown", on);
    document.querySelector(selector)!.dispatchEvent(new KeyboardEvent("keydown", { key: "2", bubbles: true, ...over }));
    window.removeEventListener("keydown", on);
    return was;
  };
  const places = ["p", "button", "[type=checkbox]", "[type=text]", "[type=number]", "[type=date]", ".bare", "textarea", "select"];
  expect(places.filter((p) => shortcut(p))).toEqual(["p", "button", "[type=checkbox]"]);
  // Together with these, a key is the browser's.
  expect(["metaKey", "ctrlKey", "altKey"].filter((k) => shortcut("p", { [k]: true }))).toEqual([]);
});
