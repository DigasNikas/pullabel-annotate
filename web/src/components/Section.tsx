import { useId, type ReactNode } from "react";

// Section is one row of the dataset setup sheet: on the left its title, what
// it's for, and whether its changes wait for Save or apply right away; on the
// right its controls. The left side stays in view while the row scrolls.
export function Section({
  id,
  title,
  intro,
  applies,
  tone,
  children,
}: {
  id?: string;
  title: ReactNode;
  intro?: ReactNode;
  applies?: "save" | "now";
  tone?: "danger";
  children: ReactNode;
}) {
  const hid = useId();
  return (
    <section id={id} className={`sheet-row${tone ? ` ${tone}` : ""}`} aria-labelledby={hid}>
      <header className="sheet-head">
        <h2 id={hid}>{title}</h2>
        {intro && <p>{intro}</p>}
        {applies && (
          <p className={`applies ${applies}`}>{applies === "now" ? "Changes here apply right away." : "Saved with Save changes."}</p>
        )}
      </header>
      <div className="sheet-body">{children}</div>
    </section>
  );
}
