// Parsing GitLab's unified diffs (one file's `diff` text) into hunks with
// line numbers, plus the helpers the diff view needs.

export type Line = {
  kind: "context" | "add" | "del" | "meta";
  text: string;
  oldNo?: number;
  newNo?: number;
};

export type Hunk = {
  oldStart: number;
  oldLines: number;
  newStart: number;
  newLines: number;
  section: string; // what follows the @@ … @@ header, often the enclosing function
  lines: Line[];
};

const header = /^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@ ?(.*)$/;

export function parseDiff(text: string): Hunk[] {
  const hunks: Hunk[] = [];
  let h: Hunk | null = null;
  let oldNo = 0;
  let newNo = 0;
  for (const raw of text.split("\n")) {
    const m = header.exec(raw);
    if (m) {
      h = {
        oldStart: Number(m[1]),
        oldLines: m[2] === undefined ? 1 : Number(m[2]),
        newStart: Number(m[3]),
        newLines: m[4] === undefined ? 1 : Number(m[4]),
        section: m[5].trim(),
        lines: [],
      };
      hunks.push(h);
      oldNo = h.oldStart;
      newNo = h.newStart;
      continue;
    }
    if (!h || raw === "") continue;
    const body = raw.slice(1);
    switch (raw[0]) {
      case " ":
        h.lines.push({ kind: "context", text: body, oldNo: oldNo++, newNo: newNo++ });
        break;
      case "+":
        h.lines.push({ kind: "add", text: body, newNo: newNo++ });
        break;
      case "-":
        h.lines.push({ kind: "del", text: body, oldNo: oldNo++ });
        break;
      case "\\":
        h.lines.push({ kind: "meta", text: body.trim() });
        break;
    }
  }
  // A context line that is an empty line arrives as " " and is kept above;
  // a bare "" between lines is only the split artefact of the final newline.
  return hunks;
}

export function stats(hunks: Hunk[]): { added: number; removed: number } {
  let added = 0;
  let removed = 0;
  for (const h of hunks)
    for (const l of h.lines) {
      if (l.kind === "add") added++;
      if (l.kind === "del") removed++;
    }
  return { added, removed };
}

export type Row = { left?: Line; right?: Line };

// sideBySide lays a hunk out in two columns: unchanged lines on both sides,
// and each run of removed lines next to the added lines that replace it.
export function sideBySide(h: Hunk): Row[] {
  const rows: Row[] = [];
  let dels: Line[] = [];
  let adds: Line[] = [];
  const flush = () => {
    for (let i = 0; i < Math.max(dels.length, adds.length); i++) rows.push({ left: dels[i], right: adds[i] });
    dels = [];
    adds = [];
  };
  for (const l of h.lines) {
    if (l.kind === "del") {
      if (adds.length) flush();
      dels.push(l);
    } else if (l.kind === "add") adds.push(l);
    else {
      flush();
      if (l.kind === "context") rows.push({ left: l, right: l });
      else rows.push({ right: l });
    }
  }
  flush();
  return rows;
}

// Gap is a run of unchanged new-file lines the diff doesn't show.
// oldNo = newNo + oldOffset for every line in it.
export type Gap = { from: number; to: number; oldOffset: number };

// contextBetween returns the hidden lines between two hunks, or before the
// first one when prev is null.
export function contextBetween(prev: Hunk | null, next: Hunk): Gap | null {
  const from = prev ? prev.newStart + prev.newLines : 1;
  const to = next.newStart - 1;
  if (to < from) return null;
  return { from, to, oldOffset: next.oldStart - next.newStart };
}

// contextAfter returns the hidden lines after the last hunk, given the new
// file's length.
export function contextAfter(last: Hunk, fileLines: number): Gap | null {
  const from = last.newStart + last.newLines;
  if (fileLines < from) return null;
  return { from, to: fileLines, oldOffset: last.oldStart + last.oldLines - (last.newStart + last.newLines) };
}
