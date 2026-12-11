import { useState } from "react";
import { PARTS, type Part } from "../api";
import { useTerms } from "../terms";

// What each part is called, and where raters meet it on the label page.
function partText(forge: string): Record<Part, { name: string; where: string }> {
  return {
    title: { name: "Title", where: "The heading above each one" },
    author: { name: "Author and merge date", where: "The line under the heading" },
    forge_links: { name: `Links to ${forge}`, where: `Open in ${forge}, and the commit link` },
    description: { name: "Description", where: "Its own tab" },
    changes: { name: "Changes", where: "The diff, file by file" },
    commits: { name: "Commits", where: "The list of commits" },
    discussions: { name: "Discussions", where: "Comments and review threads" },
  };
}

// Grouped as they sit on the label page: above the MR, then its tabs.
const GROUPS: { legend: string; parts: Part[] }[] = [
  { legend: "Above it", parts: ["title", "author", "forge_links"] },
  { legend: "Its tabs", parts: ["description", "changes", "commits", "discussions"] },
];

// hiddenNames lists hidden parts in running text: "title, links to GitLab".
export function hiddenNames(hidden: string[], forge: string): string {
  const text = partText(forge);
  return PARTS.filter((p) => hidden.includes(p))
    .map((p) => text[p].name.charAt(0).toLowerCase() + text[p].name.slice(1))
    .join(", ");
}

// hiddenSummary says in a few words what raters don't see.
export function hiddenSummary(hidden: Part[], forge: string): string {
  return hidden.length === 0 ? "Raters see everything" : `Hidden from raters: ${hiddenNames(hidden, forge)}`;
}

// RaterView is the dataset form's Advanced row: which parts of each MR raters
// see while labeling. Closed unless something is already hidden. One part
// always stays, so a rater never gets an empty page.
export function RaterView({ hidden, onChange }: { hidden: Part[]; onChange: (h: Part[]) => void }) {
  const t = useTerms();
  const [open, setOpen] = useState(hidden.length > 0);
  const [seen, setSeen] = useState(hidden.length > 0);
  if (!seen && hidden.length > 0) {
    // The dataset arrived with something hidden: show it.
    setSeen(true);
    setOpen(true);
  }
  const text = partText(t.name);
  const shown = PARTS.length - hidden.length;
  const toggle = (p: Part, show: boolean) => onChange(PARTS.filter((x) => (x === p ? !show : hidden.includes(x))));

  return (
    <details className="disclosure sheet-advanced" open={open} onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary>
        <span className="disclosure-title">Advanced</span>
        <span className="disclosure-state">{hiddenSummary(hidden, t.name)}</span>
      </summary>
      <section className="sheet-row" aria-label="What raters see">
        <header className="sheet-head">
          <h2>What raters see</h2>
          <p>
            The parts of each {t.one} shown while labeling. Untick one to keep raters on the rest; {t.name} itself still shows them
            everything.
          </p>
        </header>
        <div className="sheet-body option-groups">
          {GROUPS.map((g) => (
            <fieldset key={g.legend}>
              <legend>{g.legend}</legend>
              {g.parts.map((p) => {
                const on = !hidden.includes(p);
                return (
                  <label key={p} className={on ? "option" : "option off"}>
                    <input
                      type="checkbox"
                      checked={on}
                      disabled={on && shown === 1}
                      title={on && shown === 1 ? "Raters need something to look at" : undefined}
                      onChange={(e) => toggle(p, e.target.checked)}
                    />
                    <span className="option-name">{text[p].name}</span>
                    <span className="option-hint">{text[p].where}</span>
                  </label>
                );
              })}
            </fieldset>
          ))}
        </div>
      </section>
    </details>
  );
}
