// Syntax colouring for diffs. highlight.js (languages.ts) is loaded on first
// use, as its own chunk, so pages without a diff don't pay for it. Its output
// is escaped HTML made of <span class="hljs-…"> only, which is what makes it
// safe to insert.

const byExtension: Record<string, string> = {
  go: "go",
  ts: "typescript",
  tsx: "typescript",
  mts: "typescript",
  js: "javascript",
  jsx: "javascript",
  mjs: "javascript",
  cjs: "javascript",
  py: "python",
  rb: "ruby",
  rs: "rust",
  java: "java",
  kt: "kotlin",
  kts: "kotlin",
  scala: "scala",
  swift: "swift",
  c: "c",
  h: "c",
  cc: "cpp",
  cpp: "cpp",
  hpp: "cpp",
  cs: "csharp",
  php: "php",
  sh: "bash",
  bash: "bash",
  zsh: "bash",
  sql: "sql",
  json: "json",
  yaml: "yaml",
  yml: "yaml",
  toml: "ini",
  ini: "ini",
  xml: "xml",
  html: "xml",
  svg: "xml",
  css: "css",
  scss: "scss",
  less: "less",
  md: "markdown",
  graphql: "graphql",
  gql: "graphql",
  lua: "lua",
  pl: "perl",
  r: "r",
  dart: "dart",
  ex: "elixir",
  exs: "elixir",
  erl: "erlang",
  hs: "haskell",
  tf: "ini",
  proto: "protobuf",
  mk: "makefile",
  diff: "diff",
};

const byName: Record<string, string> = {
  Dockerfile: "dockerfile",
  Makefile: "makefile",
  "go.mod": "go",
  Gemfile: "ruby",
  Rakefile: "ruby",
};

export function languageFor(path: string): string | undefined {
  const name = path.split("/").pop() ?? "";
  if (byName[name]) return byName[name];
  if (name.startsWith("Dockerfile")) return "dockerfile";
  const dot = name.lastIndexOf(".");
  if (dot <= 0) return undefined;
  return byExtension[name.slice(dot + 1).toLowerCase()];
}

const escape = (s: string) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");

type HLJS = typeof import("highlight.js").default;
let loading: Promise<HLJS> | null = null;
const load = () => (loading ??= import("./languages").then((m) => m.default));

// highlightLines colours consecutive lines of one file together, so
// constructs that span lines (comments, strings) come out right, and returns
// one HTML string per input line.
export async function highlightLines(lines: string[], language: string | undefined): Promise<string[]> {
  if (!language) return lines.map(escape);
  const hljs = await load();
  if (!hljs.getLanguage(language)) return lines.map(escape);
  const html = hljs.highlight(lines.join("\n"), { language, ignoreIllegals: true }).value;
  const out = splitHighlighted(html);
  while (out.length < lines.length) out.push("");
  return out;
}

// splitHighlighted splits highlighted HTML into lines, closing the spans open
// at the end of each line and reopening them on the next.
export function splitHighlighted(html: string): string[] {
  const lines: string[] = [];
  const open: string[] = [];
  let current = "";
  const tag = /<span[^>]*>|<\/span>|\n/g;
  let last = 0;
  let m: RegExpExecArray | null;
  while ((m = tag.exec(html))) {
    current += html.slice(last, m.index);
    last = tag.lastIndex;
    if (m[0] === "\n") {
      lines.push(current + "</span>".repeat(open.length));
      current = open.join("");
    } else if (m[0] === "</span>") {
      open.pop();
      current += m[0];
    } else {
      open.push(m[0]);
      current += m[0];
    }
  }
  current += html.slice(last);
  lines.push(current);
  return lines;
}
