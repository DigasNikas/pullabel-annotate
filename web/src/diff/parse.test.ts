import { expect, test } from "vitest";
import { contextBetween, parseDiff, sideBySide, stats } from "./parse";

const diff = `@@ -1,4 +1,5 @@
 package main
-import "fmt"
+import (
+	"fmt"
+)
${" "}
@@ -10,3 +11,2 @@ func main() {
 	fmt.Println("hi")
-	return
 }
\\ No newline at end of file
`;

test("parseDiff numbers old and new lines per hunk", () => {
  const hunks = parseDiff(diff);
  expect(hunks).toHaveLength(2);
  const [a, b] = hunks;
  expect([a.oldStart, a.oldLines, a.newStart, a.newLines]).toEqual([1, 4, 1, 5]);
  expect(a.lines.map((l) => `${l.kind}:${l.oldNo ?? "-"}:${l.newNo ?? "-"}`)).toEqual([
    "context:1:1",
    "del:2:-",
    "add:-:2",
    "add:-:3",
    "add:-:4",
    "context:3:5",
  ]);
  expect(a.lines[2].text).toBe("import (");
  expect(b.section).toBe("func main() {");
  expect(b.lines.at(-1)).toMatchObject({ kind: "meta", text: "No newline at end of file" });
});

test("stats counts added and removed lines", () => {
  expect(stats(parseDiff(diff))).toEqual({ added: 3, removed: 2 });
});

test("sideBySide pairs removed lines with the added lines that replace them", () => {
  const rows = sideBySide(parseDiff(diff)[0]);
  expect(rows.map((r) => `${r.left?.text ?? "·"} | ${r.right?.text ?? "·"}`)).toEqual([
    "package main | package main",
    'import "fmt" | import (',
    '· | \t"fmt"',
    "· | )",
    " | ",
  ]);
});

test("contextBetween says which new-file lines sit between hunks", () => {
  const hunks = parseDiff(diff);
  // Lines 6–10 of the new file aren't shown between the two hunks.
  expect(contextBetween(hunks[0], hunks[1])).toEqual({ from: 6, to: 10, oldOffset: -1 });
  // Before the first hunk there's nothing hidden.
  expect(contextBetween(null, hunks[0])).toBeNull();
});
