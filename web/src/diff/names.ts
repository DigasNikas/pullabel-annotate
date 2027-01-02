// shortNames gives each path its file's name, with as many of its folders as
// it takes to tell it from the others: "pr/main_test.go", "issue/main_test.go".
export function shortNames(paths: string[]): string[] {
  const parts = paths.map((p) => p.split("/"));
  const depth = paths.map(() => 1);
  for (;;) {
    const names = parts.map((p, i) => p.slice(-depth[i]).join("/"));
    const count = new Map<string, number>();
    for (const n of names) count.set(n, (count.get(n) ?? 0) + 1);
    const unclear = names.flatMap((n, i) => (count.get(n)! > 1 && depth[i] < parts[i].length ? [i] : []));
    if (unclear.length === 0) return names;
    for (const i of unclear) depth[i]++;
  }
}
