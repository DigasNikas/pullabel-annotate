import { expect, test } from "vitest";
import { highlightLines, languageFor, splitHighlighted } from "./highlight";

test("languageFor picks a language from the file name", () => {
  expect(languageFor("cmd/main.go")).toBe("go");
  expect(languageFor("web/src/App.tsx")).toBe("typescript");
  expect(languageFor("Dockerfile")).toBe("dockerfile");
  expect(languageFor("deploy/values.yaml")).toBe("yaml");
  expect(languageFor("README")).toBeUndefined();
});

test("splitHighlighted keeps spans balanced on every line", () => {
  const html = '<span class="a">one\ntwo</span>\n<span class="b">three</span>';
  expect(splitHighlighted(html)).toEqual(['<span class="a">one</span>', '<span class="a">two</span>', '<span class="b">three</span>']);
});

test("highlightLines colours code and escapes it", async () => {
  const out = await highlightLines(["const x = '<b>';", "/* multi", "line */ let y = 1"], "typescript");
  expect(out).toHaveLength(3);
  expect(out[0]).toContain("hljs-keyword");
  expect(out[0]).toContain("&lt;b&gt;");
  // The comment spans two lines and is closed and reopened on each.
  expect(out[1]).toMatch(/^<span class="hljs-comment">.*<\/span>$/);
  expect(out[2]).toMatch(/^<span class="hljs-comment">line \*\/<\/span>/);
});

test("highlightLines without a language still escapes", async () => {
  expect(await highlightLines(["<script>"], undefined)).toEqual(["&lt;script&gt;"]);
});
