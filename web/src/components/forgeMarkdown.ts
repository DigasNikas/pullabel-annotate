// A remark plugin for what forges add to Markdown, so a description reads in
// Pullabel as it does on the forge: #12 (and !34 on GitLab) link to the issue
// or merge request, @name to the account, and GitHub's > [!NOTE] quotes
// become titled callouts.

type Node = {
  type: string;
  value?: string;
  url?: string;
  children?: Node[];
  data?: { hProperties?: Record<string, unknown> };
};

export type ForgeLinks = { forge: string; forgeURL: string; projectURL: string };

// Not inside code or an existing link.
const SKIP = new Set(["code", "inlineCode", "link", "linkReference", "html"]);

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

function link(text: Node, l: ForgeLinks): Node[] {
  const value = text.value ?? "";
  const out: Node[] = [];
  let last = 0;
  for (const m of value.matchAll(PATTERN)) {
    const [whole, before, kind, n, user] = m;
    const url = user ? `${l.forgeURL.replace(/\/$/, "")}/${user}` : referenceURL(kind, n, l);
    if (!url) continue;
    const start = m.index + before.length;
    if (start > last) out.push({ type: "text", value: value.slice(last, start) });
    const label = whole.slice(before.length);
    out.push({ type: "link", url, children: [{ type: "text", value: label }] });
    last = start + label.length;
  }
  if (last === 0) return [text];
  if (last < value.length) out.push({ type: "text", value: value.slice(last) });
  return out;
}

const ALERTS: Record<string, string> = { NOTE: "Note", TIP: "Tip", IMPORTANT: "Important", WARNING: "Warning", CAUTION: "Caution" };

// alert turns a quote that opens with [!TYPE] into a titled callout.
function alert(quote: Node) {
  const first = quote.children?.[0];
  const text = first?.type === "paragraph" ? first.children?.[0] : undefined;
  const m = text?.type === "text" ? /^\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]\s*/.exec(text.value ?? "") : null;
  if (!m || !first || !text) return;
  const type = m[1];
  text.value = (text.value ?? "").slice(m[0].length);
  if (!text.value) first.children!.shift();
  if (first.children!.length === 0) quote.children!.shift();
  quote.data = { hProperties: { className: ["markdown-alert", type.toLowerCase()] } };
  quote.children!.unshift({
    type: "paragraph",
    data: { hProperties: { className: ["markdown-alert-title"] } },
    children: [{ type: "text", value: ALERTS[type] }],
  });
}

function walk(node: Node, l: ForgeLinks | null) {
  if (!node.children || SKIP.has(node.type)) return;
  if (node.type === "blockquote") alert(node);
  node.children = node.children.flatMap((c) => {
    if (c.type === "text" && l) return link(c, l);
    walk(c, l);
    return [c];
  });
}

export function remarkForge(links: ForgeLinks | null) {
  return () => (tree: Node) => walk(tree, links);
}
