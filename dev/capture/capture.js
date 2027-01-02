// Takes the home page's screenshots of the real Pullabel web app, with sample
// data, in light and dark mode, at 2x. Every API call, Pullabel's and
// GitLab's, is answered here with made-up data, so no GitLab account is
// needed and nothing leaves the browser. See README.md for how to run it.
async (page) => {
  // The dev server has this forge at /gitlab: its Content Security Policy then
  // allows the calls to GitLab (which are all answered below anyway).
  const GITLAB = "https://gitlab.com";
  const APP = "http://localhost:8080/gitlab";
  const config = { id: "sample", slug: "gitlab", name: "GitLab", forge: "gitlab", forge_url: GITLAB, client_id: "demo", token_login: false };
  // Relative to the Playwright server's working directory.
  const OUT = "web/public/home";

  // The picture is the whole window: the labels are at the bottom of it.
  // Home.tsx gives the same width and height.
  const context = await page.context().browser().newContext({
    viewport: { width: 1000, height: 560 },
    deviceScaleFactor: 2,
  });
  try {
    const p = await context.newPage();
    await install(p);
    await capture(p);
  } finally {
    await context.close();
  }
  return "ok";

  async function capture(p) {
    for (const scheme of ["light", "dark"]) {
      await p.emulateMedia({ colorScheme: scheme, reducedMotion: "reduce" });

      await p.goto(`${APP}/datasets/d1/label`);
      await p.getByRole("heading", { name: /Retry settlement webhooks/ }).waitFor();
      await p.getByText("Settlement webhooks from the acquirer").waitFor();
      await p.screenshot({ path: `${OUT}/label-${scheme}.png` });
    }
  }

  async function install(p) {
    const json = (body, status = 200) => ({ status, contentType: "application/json", body: JSON.stringify(body) });
    const me = { id: 11, username: "rita.alves", admin: false };
    const datasets = [
      { id: "d1", name: "Outage risk: payments", role: "owner", can_manage: true, can_rate: true, can_export: false, progress: { items: 240, mine: 87, raters: 5, left: 153 } },
      { id: "d2", name: "Change type: platform", role: "rater", can_manage: false, can_rate: true, can_export: false, progress: { items: 118, mine: 118, raters: 4, left: 0 } },
      { id: "d3", name: "Migration risk: Q3 schema work", role: "owner", can_manage: true, can_rate: false, can_export: true, progress: { items: 64, mine: 0, raters: 3, left: 64 } },
    ];
    const d1 = {
      id: "d1",
      name: "Outage risk: payments",
      source_project_ids: [102], // one, so the page needn't say which
      owner_id: 11,
      keys: [
        { key: "low", retired: false },
        { key: "medium", retired: false },
        { key: "high", retired: false },
        { key: "unsure", retired: true },
      ],
      members: [
        { kind: "group", ref: "payments/backend" },
        { kind: "user", ref: "31" },
      ],
      role: "owner",
      can_manage: true,
      can_rate: true,
      can_export: false,
      hidden: [],
      progress: { items: 240, mine: 87, raters: 5, left: 153 },
    };
    const people = [
      { id: 11, username: "rita.alves", name: "Rita Alves", state: "active" },
      { id: 23, username: "tomas.okafor", name: "Tomás Okafor", state: "active" },
      { id: 24, username: "mei.lindqvist", name: "Mei Lindqvist", state: "active" },
      { id: 27, username: "jonas.brandt", name: "Jonas Brandt", state: "active" },
      { id: 31, username: "priya.raman", name: "Priya Raman", state: "active" },
    ];
    const projects = {
      101: { id: 101, path_with_namespace: "payments/ledger-api", web_url: `${GITLAB}/payments/ledger-api` },
      102: { id: 102, path_with_namespace: "payments/settlement-worker", web_url: `${GITLAB}/payments/settlement-worker` },
    };
    const mrs = {
      1482: {
        title: "Retry settlement webhooks with exponential backoff",
        author: people[1],
        changes: "7",
        project: 102,
        description:
          "Settlement webhooks from the acquirer fail about 0.4% of the time and we currently drop them.\n\n- Retry up to 5 times with exponential backoff (1s, 2s, 4s, 8s, 16s)\n- Park the event in `settlement_dlq` after the last attempt\n- Add a `webhook_retries_total` metric\n\nRolled out behind `SETTLEMENT_RETRY_ENABLED`.",
      },
      1479: { title: "Read settlements from the replica", author: people[2], changes: "12", project: 102 },
      1471: { title: "Bump pg driver to 5.13", author: people[3], changes: "2", project: 102 },
    };
    // The commits each MR was added at, which the page checks the MR still has.
    const MERGE = "9c41e0b7a2d84f61c3e5b0a7d9f2e8c1a4b6d3f0";
    const HEAD = "4b6d3f09c41e0b7a2d84f61c3e5b0a7d9f2e8c1a";
    const mr = (iid) => {
      const m = mrs[iid];
      return {
        iid: Number(iid),
        project_id: m.project,
        title: m.title,
        author: { id: m.author.id, username: m.author.username },
        merged_at: "2026-11-27T15:42:00Z",
        web_url: `${projects[m.project].web_url}/-/merge_requests/${iid}`,
        merge_commit_sha: MERGE,
        squash_commit_sha: null,
        sha: HEAD,
        changes_count: m.changes,
        description: m.description ?? "",
        diff_refs: { head_sha: HEAD, base_sha: "b", start_sha: "s" },
      };
    };

    await p.addInitScript((id) => sessionStorage.setItem(`pullabel.forge_token.${id}`, "sample-token"), config.id);
    await p.route("**/*", async (route) => {
      const req = route.request();
      const url = new URL(req.url());
      // Pullabel's own API is under the forge's address.
      const path = url.pathname.replace(/^\/gitlab\/api\//, "/api/");

      if (url.origin === GITLAB) {
        if (path.includes("/merge_requests/")) return route.fulfill(json(mr(path.split("/").pop())));
        if (path.endsWith("/members/all")) return route.fulfill(json(people));
        if (path === "/api/v4/projects") return route.fulfill(json(Object.values(projects)));
        if (path.startsWith("/api/v4/projects/")) return route.fulfill(json(projects[path.split("/")[4]] ?? projects[101]));
        if (path === "/api/v4/groups")
          return route.fulfill(
            json([
              { id: 7, full_path: "payments", web_url: `${GITLAB}/groups/payments` },
              { id: 8, full_path: "payments/backend", web_url: `${GITLAB}/groups/payments/backend` },
              { id: 9, full_path: "platform/sre", web_url: `${GITLAB}/groups/platform/sre` },
            ]),
          );
        if (path.startsWith("/api/v4/users/")) return route.fulfill(json(people.find((u) => String(u.id) === path.split("/").pop()) ?? people[4]));
        return route.fulfill(json({}, 404));
      }

      // Anything else from the app (pages, scripts, fonts) is served for real.
      if (!path.startsWith("/api/")) return route.continue();
      if (req.method() !== "GET") return route.fulfill({ status: 204 });
      if (path === "/api/config") return route.fulfill(json(config));
      if (path === "/api/forges") return route.fulfill(json([{ slug: config.slug, name: config.name, kind: config.forge, host: "gitlab.com" }]));
      if (path === "/api/me") return route.fulfill(json({ user: me }));
      if (path === "/api/datasets") return route.fulfill(json(datasets));
      if (path.endsWith("/queue"))
        return route.fulfill(json({ items: [1482, 1479, 1471].map((iid) => ({ project_id: mrs[iid].project, mr_iid: iid, merge_sha: MERGE, head_sha: HEAD, base_sha: null })) }));
      if (path.startsWith("/api/datasets/")) return route.fulfill(json(d1));
      return route.fulfill(json({ error: "not_found" }, 404));
    });
  }
}
