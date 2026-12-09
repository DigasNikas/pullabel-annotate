import { GitBranch, GithubLogo, GitlabLogo } from "@phosphor-icons/react";

// Home advertises Pullabel, a tool you run yourself: what it does, which
// forges it works with, what it needs (a read-only token, nothing more) and how
// to run it. When a Pullabel server is behind the page, the header also offers
// sign-in to it.

// A sample merge log for the hero. Your own label is shown as tape; other
// raters' labels stay face down, as they do in the app.
const log = [
  { iid: 1482, title: "Retry settlement webhooks with exponential backoff", who: "tomas.okafor", mine: "high", others: 2 },
  { iid: 1479, title: "Move ledger reconciliation to the read replica", who: "mei.lindqvist", mine: "medium", others: 1 },
  { iid: 1476, title: "Drop the legacy payout flag", who: "rita.alves", mine: null, others: 2 },
  { iid: 1471, title: "Bump the Postgres driver to 5.13", who: "jonas.brandt", mine: "low", others: 2 },
];
const tilts = ["tilt-a", "tilt-b", "tilt-c", "tilt-d"];
const REPO = "https://github.com/DigasNikas/pullabel-annotate";

export default function Home({ onSignIn }: { onSignIn?: () => void }) {
  return (
    <>
      <header className="top">
        <a href="/" className="brand">
          Pullabel Annotate
        </a>
        {onSignIn && (
          <button type="button" onClick={onSignIn}>
            Sign in
          </button>
        )}
      </header>

      <main className="home">
        <section className="home-hero">
          <h1>
            Label merged MRs as a team, <br />
            on your own servers.
          </h1>
          <div className="home-hero-row">
            <p className="lede">
              Pullabel Annotate is open source and self-hosted. Your team labels merged merge requests or pull requests blind, and you get
              a dataset. It only needs read-only access to GitLab, GitHub, Gitea or Forgejo, and it never copies your code.
            </p>
            <a className="button primary big" href="#self-host">
              Run it yourself
            </a>
          </div>

          <ol className="log" aria-label="Example: merged MRs with your labels and your teammates' hidden ones">
            {log.map((mr, i) => (
              <li key={mr.iid}>
                <span className="iid">!{mr.iid}</span>
                <span className="title">{mr.title}</span>
                <span className="who">{mr.who}</span>
                <span className="tapes">
                  {Array.from({ length: mr.others }, (_, j) => (
                    <span
                      key={j}
                      className={`tape face-down ${tilts[(i + j + 1) % 4]}`}
                      role="img"
                      aria-label="a teammate's label, hidden"
                    >
                      {" "}
                    </span>
                  ))}
                  {mr.mine ? (
                    <span className={`tape ${tilts[i % 4]}`}>{mr.mine}</span>
                  ) : (
                    <span className="tape slot">your label</span>
                  )}
                </span>
              </li>
            ))}
          </ol>
          <p className="log-note">You see your own labels. Your teammates' stay face down.</p>
        </section>

        <section className="home-forges">
          <h2>Works with your GitLab, GitHub, Gitea or Forgejo</h2>
          <ul aria-label="Forges">
            <li>
              <GitlabLogo size={28} weight="fill" aria-hidden="true" />
              <span>
                <strong>GitLab.com</strong>
                <span className="muted">Supported</span>
              </span>
            </li>
            <li>
              <GitlabLogo size={28} weight="regular" aria-hidden="true" />
              <span>
                <strong>Self-managed GitLab</strong>
                <span className="muted">Supported, on your own instance</span>
              </span>
            </li>
            <li>
              <GithubLogo size={28} weight="fill" aria-hidden="true" />
              <span>
                <strong>GitHub.com</strong>
                <span className="muted">Supported, through a GitHub App</span>
              </span>
            </li>
            <li>
              <GithubLogo size={28} weight="regular" aria-hidden="true" />
              <span>
                <strong>GitHub Enterprise Server</strong>
                <span className="muted">Supported, on your own instance</span>
              </span>
            </li>
            <li>
              <GitBranch size={28} weight="fill" aria-hidden="true" />
              <span>
                <strong>Gitea</strong>
                <span className="muted">New, on gitea.com or your own instance</span>
              </span>
            </li>
            <li>
              <GitBranch size={28} weight="regular" aria-hidden="true" />
              <span>
                <strong>Forgejo</strong>
                <span className="muted">New, on Codeberg or your own instance, with read-only tokens</span>
              </span>
            </li>
          </ul>
        </section>

        <section className="home-how">
          <div>
            <h2>How it works</h2>
            <dl className="steps">
              <dt>A dataset owner picks the MRs</dt>
              <dd>Merged MRs from chosen projects and dates, all of them or a random sample.</dd>
              <dt>Everyone listed labels each MR once</dt>
              <dd>From the keyboard, one MR at a time. Nobody sees anyone else's answer.</dd>
              <dt>The owner exports the labels</dt>
              <dd>One line per person per MR, ready for a model or a spreadsheet.</dd>
            </dl>
          </div>
          <figure className="shot">
            <picture>
              <source srcSet="/home/label-dark.png" media="(prefers-color-scheme: dark)" />
              <img
                src="/home/label-light.png"
                width={1000}
                height={430}
                loading="lazy"
                alt="The labeling page: one merged MR at a time, with its title, author and a link to GitLab, and the labels low, medium and high to choose from."
              />
            </picture>
          </figure>
        </section>

        <section className="home-privacy">
          <h2>A read-only token, nothing else</h2>
          <p className="muted">
            Pullabel reads your forge with each person's own read-only token: <code>read_api</code> on GitLab, a GitHub
            App with read-only permissions on GitHub, or a read-only personal access token. No write access, no
            webhooks, no admin rights, no bot account. Merge request details go from the forge straight to each
            person's browser and are never uploaded to the server, which keeps only references and labels.
          </p>
          <div className="ledger">
            <div>
              <h3>Kept in your database</h3>
              <ul>
                <li>Dataset settings and labels</li>
                <li>Project ID, MR number, and the commits it was added at</li>
                <li>Each person's forge user ID and the label they chose</li>
                <li>Each dataset's history: who changed what, and when</li>
              </ul>
            </div>
            <div>
              <h3>Never kept</h3>
              <ul>
                <li>Code, diffs, file contents</li>
                <li>MR titles, descriptions, comments</li>
                <li>Forge passwords or tokens</li>
              </ul>
            </div>
          </div>
        </section>

        <section id="self-host" className="home-self-host">
          <div>
            <h2>Run it yourself</h2>
            <p className="muted">
              One small binary serves the API and this web app: on your laptop, with Docker Compose and its own Postgres, or on
              Kubernetes. <code>init</code> asks a few questions and writes the settings.
            </p>
            <dl className="steps forge-needs" aria-label="What your forge needs">
              <dt>GitLab</dt>
              <dd>
                An OAuth app with the <code>read_api</code> scope.
              </dd>
              <dt>GitHub</dt>
              <dd>A GitHub App with read-only access to pull requests and contents.</dd>
              <dt>Gitea</dt>
              <dd>An OAuth app. Pullabel asks only for read scopes.</dd>
              <dt>Forgejo</dt>
              <dd>Nothing to create. People sign in with read-only personal access tokens.</dd>
            </dl>
            <p className="muted small">
              No client secret on any of them, and every forge can take personal tokens to try Pullabel before you make an app. The
              project's docs cover installing, configuring and running it.
            </p>
          </div>
          <pre className="code" tabIndex={0}>
            <code>
              <span className="c"># On your laptop</span>
              {"\n"}npx pullabel-annotate init{"\n"}npx pullabel-annotate{"\n\n"}
              <span className="c"># For your team, with its own Postgres</span>
              {"\n"}npx pullabel-annotate init --compose{"\n"}docker compose up -d{"\n\n"}
              <span className="c"># Kubernetes</span>
              {"\n"}helm install pullabel \{"\n"}
              {"  "}oci://ghcr.io/digasnikas/charts/pullabel-annotate \{"\n"}
              {"  "}--set config.forgeUrl=https://gitlab.example.com \{"\n"}
              {"  "}--set database.existingSecret=pullabel-db
            </code>
          </pre>
        </section>
      </main>

      <footer className="home-footer">
        <span>
          © 2026 Diogo Nicolau. All rights reserved. Pullabel Annotate is open source under the Apache 2.0 license.
        </span>
        <a className="footer-icon" href={REPO} target="_blank" rel="noreferrer" aria-label="Pullabel Annotate source code">
          <GithubLogo size={22} aria-hidden="true" />
          GitHub
        </a>
      </footer>
    </>
  );
}
