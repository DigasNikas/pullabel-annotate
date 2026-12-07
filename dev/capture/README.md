# Home page screenshots

The screenshots on Pullabel's home page (`web/public/home/`) are the real web app rendered with sample data. `capture.js` answers every API call (Pullabel's and GitLab's) with made-up data, so no GitLab account is involved and nothing leaves the browser.

To refresh them after a UI change:

1. Start the app: `make dev` (the capture expects it at `http://localhost:8080` with `FORGE_URL=https://gitlab.com`).
2. Run `capture.js` with Playwright's run-code, for example through the Playwright MCP server's `browser_run_code` tool with `filename` pointing at this file. It takes light and dark screenshots at 2x.
3. It writes to `web/public/home/` relative to the Playwright server's working directory. Move the files into this repository's `web/public/home/` if that's somewhere else.

The names, groups and MRs in the sample data are invented.
