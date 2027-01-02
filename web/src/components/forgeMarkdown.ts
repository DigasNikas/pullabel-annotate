// What forges make of Markdown beyond the standard, so a description reads in
// Pullabel as it does on the forge.
import { defaultSchema, type Options } from "rehype-sanitize";
import { withEmoji, type EmojiNames } from "../emoji";

// A node of the document, in Markdown (remark) or HTML (rehype).
type Node = {
  type: string;
  tagName?: string;
  value?: string;
  properties?: Record<string, unknown>;
  children?: Node[];
};

export type ForgeLinks = { forge: string; forgeURL: string; projectURL: string };

const text = (value: string): Node => ({ type: "text", value });
const link = (href: unknown, label: string): Node => ({
  type: "element",
  tagName: "a",
  properties: { href },
  children: [text(label)],
});

// remarkBreaks makes a new line in the source one on the page, as GitHub,
// Gitea and Forgejo do in descriptions and comments. GitLab doesn't.
export function remarkBreaks() {
  return breakLines;
}
function breakLines(node: Node) {
  node.children = node.children?.flatMap((c) => {
    if (c.type === "text") return c.value!.split("\n").flatMap((line, i) => (i ? [{ type: "break" }, text(line)] : [text(line)]));
    breakLines(c);
    return [c];
  });
}

const allowed = defaultSchema.attributes!;

// The HTML a description may use: what GitHub allows, less pictures that
// would load from elsewhere, and names, classes and keys that could pass for
// the app's own.
export const safeHTML: Options = {
  ...defaultSchema,
  tagNames: defaultSchema.tagNames!.filter((t) => t !== "picture" && t !== "source"),
  strip: ["script", "style"],
  clobber: [],
  attributes: {
    ...allowed,
    "*": ["align", "alt", "colSpan", "dir", "height", "lang", "open", "rowSpan", "scope", "start", "title", "vAlign", "value", "width"],
    input: [...allowed.input, "checked"],
    // Footnotes, and the way back from them.
    a: [...allowed.a, ["id", /^user-content-fnref-/]],
    li: [...allowed.li, ["id", /^user-content-fn-/]],
    h2: [...allowed.h2, ["id", "footnote-label"]],
  },
};

// rehypeForge finishes the page: #12 (and !34 on GitLab) link to the issue or
// merge request and @name to the account, :tada: becomes its emoji, GitHub's
// > [!NOTE] quotes become titled callouts, and pictures become links.
export function rehypeForge(links: ForgeLinks | null, names: EmojiNames) {
  return () => (tree: Node) => finish(tree, links, names, false);
}

function finish(node: Node, l: ForgeLinks | null, names: EmojiNames, inLink: boolean) {
  if (node.tagName === "blockquote") callout(node);
  node.children = node.children?.flatMap((c, i, all) => {
    if (c.type === "text") {
      let value = withEmoji(c.value!, names);
      if (l?.forge === "gitlab" && all[i - 1]?.tagName === "img") value = value.replace(SIZE, "");
      return l && !inLink ? references(value, l) : [text(value)];
    }
    if (c.tagName === "img") return [inLink ? text(pictureName(c)) : link(c.properties!.src, pictureName(c))];
    if (c.tagName !== "code" && c.tagName !== "pre") finish(c, l, names, inLink || c.tagName === "a");
    return [c];
  });
}

// GitLab takes a picture's size in braces after it: {width=900 height=83}.
const SIZE = /^\{\s*((width|height)="?\d+(px|%)?"?\s*)+\}/;

// pictureName is a picture's description, or else its file's name.
function pictureName(img: Node): string {
  const file = String(img.properties!.src ?? "")
    .replace(/[?#].*$/, "")
    .split("/")
    .pop()!;
  return String(img.properties!.alt || (/\.\w+$/.test(file) ? file : "image"));
}

// A reference or mention starts the text or follows something that isn't
// part of a word, a path or an email address.
const PATTERN = /(^|[^\w/&@.-])(?:([#!])(\d+)\b|@([A-Za-z0-9](?:[A-Za-z0-9_.-]*[A-Za-z0-9])?))/g;

function referenceURL(kind: string, n: string, l: ForgeLinks): string | null {
  const p = l.projectURL.replace(/\/$/, "");
  if (l.forge === "gitlab") return kind === "!" ? `${p}/-/merge_requests/${n}` : `${p}/-/issues/${n}`;
  if (kind === "!") return null;
  // GitHub and Gitea send an issue link on to the pull request it names.
  return `${p}/issues/${n}`;
}

function references(value: string, l: ForgeLinks): Node[] {
  const out: Node[] = [];
  let last = 0;
  for (const m of value.matchAll(PATTERN)) {
    const [whole, before, kind, n, user] = m;
    const url = user ? `${l.forgeURL.replace(/\/$/, "")}/${user}` : referenceURL(kind, n, l);
    if (!url) continue;
    const start = m.index + before.length;
    const label = whole.slice(before.length);
    out.push(text(value.slice(last, start)), link(url, label));
    last = start + label.length;
  }
  return [...out, text(value.slice(last))];
}

const CALLOUTS: Record<string, string> = { NOTE: "Note", TIP: "Tip", IMPORTANT: "Important", WARNING: "Warning", CAUTION: "Caution" };

// callout gives a quote that opens with [!TYPE] a title and a colour.
function callout(quote: Node) {
  const p = quote.children!.find((c) => c.type === "element");
  const first = p?.tagName === "p" ? p.children![0] : undefined;
  const m = first?.type === "text" ? /^\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]\s*/.exec(first.value!) : null;
  if (!m) return;
  first!.value = first!.value!.slice(m[0].length);
  if (p!.children![1]?.tagName === "br" && !first!.value) p!.children!.splice(0, 2);
  quote.properties = { className: ["markdown-alert", m[1].toLowerCase()] };
  quote.children!.unshift({
    type: "element",
    tagName: "p",
    properties: { className: ["markdown-alert-title"] },
    children: [text(CALLOUTS[m[1]])],
  });
}
