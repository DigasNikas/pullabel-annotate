// Home is the front page for people who aren't signed in: what this Pullabel
// is for, what it does and doesn't keep, and the way in.

// A sample merge log for the hero. Your own label is shown as tape; other
// raters' labels stay face down, as they do in the app.
const log = [
  { iid: 1482, title: "Retry settlement webhooks with exponential backoff", who: "tomas.okafor", mine: "high", others: 2 },
  { iid: 1479, title: "Move ledger reconciliation to the read replica", who: "mei.lindqvist", mine: "medium", others: 1 },
  { iid: 1476, title: "Drop the legacy payout flag", who: "rita.alves", mine: null, others: 2 },
  { iid: 1471, title: "Bump the Postgres driver to 5.13", who: "jonas.brandt", mine: "low", others: 2 },
];
const tilts = ["tilt-a", "tilt-b", "tilt-c", "tilt-d"];

export default function Home({ onSignIn }: { onSignIn: () => void }) {
  return (
    <>
      <header className="top">
        <a href="/" className="brand">
          Pullabel Annotate
        </a>
        <button type="button" onClick={onSignIn}>
          Sign in
        </button>
      </header>

      <main className="home">
        <section className="home-hero">
          <h1>
            Label merged MRs as a team. <br />
            Keep your code at home.
          </h1>
          <div className="home-hero-row">
            <p className="lede">
              Pick a label for each merged merge request, without seeing anyone else's. Your team's answers become a
              dataset. The code stays in GitLab.
            </p>
            <button type="button" className="primary big" onClick={onSignIn}>
              Sign in with GitLab
            </button>
          </div>

          <ol className="log" aria-label="Example: merged MRs with your labels and your teammates' hidden ones">
            {log.map((mr, i) => (
              <li key={mr.iid}>
                <span className="iid">!{mr.iid}</span>
                <span className="title">{mr.title}</span>
                <span className="who">{mr.who}</span>
                <span className="tapes">
                  {Array.from({ length: mr.others }, (_, j) => (
                    <span key={j} className={`tape face-down ${tilts[(i + j + 1) % 4]}`} role="img" aria-label="a teammate's label, hidden">
                      {"\u00a0"}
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
          <h2>The server never sees your code</h2>
          <p className="muted">
            MR details go from GitLab straight to your browser, with your own access. This server keeps only references
            and labels.
          </p>
          <div className="ledger">
            <div>
              <h3>Kept here</h3>
              <ul>
                <li>Dataset settings and labels</li>
                <li>Project ID, MR number, merge commit</li>
                <li>Your GitLab user ID and the label you chose</li>
              </ul>
            </div>
            <div>
              <h3>Never kept</h3>
              <ul>
                <li>Code, diffs, file contents</li>
                <li>MR titles, descriptions, comments</li>
                <li>Your GitLab password or token</li>
              </ul>
            </div>
          </div>
          <p className="muted small">Sign-in asks GitLab for read-only access. You only see MRs you can already open on GitLab.</p>
        </section>
      </main>

      <footer className="home-footer">
        <span>
          Pullabel Annotate is open source.{" "}
          <a href="https://github.com/DigasNikas/pullabel-annotate" target="_blank" rel="noreferrer">
            Source code
          </a>
        </span>
      </footer>
    </>
  );
}
