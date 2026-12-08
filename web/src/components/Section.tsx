import { useId, type ReactNode } from "react";

// Section is one row of the dataset setup sheet: on the left its title and
// what it's for, on the right its controls. The left side stays in view while
// the row scrolls.
export function Section({
  id,
  title,
  intro,
  tone,
  label,
  aside,
  children,
}: {
  id?: string;
  title: ReactNode;
  intro?: ReactNode;
  tone?: "danger";
  label?: string; // the section's name when its title carries a count
  aside?: ReactNode; // under the intro, e.g. a pager that stays in view
  children: ReactNode;
}) {
  const hid = useId();
  return (
    <section id={id} className={`sheet-row${tone ? ` ${tone}` : ""}`} aria-labelledby={label ? undefined : hid} aria-label={label}>
      <header className="sheet-head">
        <h2 id={hid}>{title}</h2>
        {intro && <p>{intro}</p>}
        {aside}
      </header>
      <div className="sheet-body">{children}</div>
    </section>
  );
}
