import { useEffect, useState } from "react";
import { useTerms } from "../terms";
import { listMembers, listMyGroups, searchUsers, type UserRef } from "../forge";
import { Picker, type Option } from "./Picker";
import { Section } from "./Section";

type Props = {
  // Projects picked for the dataset: their members are offered as people.
  projectIds: string[];
  groups: Option[]; // value: group full path
  users: Option[]; // value: user ID, label: @username
  onGroups: (g: Option[]) => void;
  onUsers: (u: Option[]) => void;
};

const MEMBER_LIMIT = 100;
const people = (n: number) => `${n} ${n === 1 ? "person" : "people"}`;

// Raters is the dataset's member list: one "+ Add" for groups and people,
// groups expandable to show who's in them, and a count of distinct people.
export function Raters({ projectIds, groups, users, onGroups, onUsers }: Props) {
  const t = useTerms();
  const [adding, setAdding] = useState(false);
  const [members, setMembers] = useState<Record<string, UserRef[] | "error">>({});
  const [open, setOpen] = useState<Record<string, boolean>>({});

  // Load each group's members once, to show and count them.
  useEffect(() => {
    for (const g of groups) {
      if (g.value in members) continue;
      listMembers({ kind: "group", ref: g.value }, "").then(
        (m) => setMembers((prev) => ({ ...prev, [g.value]: m })),
        () => setMembers((prev) => ({ ...prev, [g.value]: "error" })),
      );
    }
  }, [groups, members]);

  const groupsOf = (userId: number) =>
    groups.filter((g) => {
      const m = members[g.value];
      return Array.isArray(m) && m.some((u) => u.id === userId);
    });

  const everyone = new Set<number>(users.map((u) => Number(u.value)));
  for (const g of groups) {
    const m = members[g.value];
    if (Array.isArray(m)) m.forEach((u) => everyone.add(u.id));
  }

  async function candidates(q: string): Promise<Option[]> {
    const added = new Set(users.map((u) => u.value));
    const picked = new Set(groups.map((g) => g.value));
    // People found by name come after the projects' own members: the forge
    // may not list a project's people at all (GitHub shows collaborators
    // only to those who can write).
    const [myGroups, found, ...projectMembers] = await Promise.all([
      listMyGroups(q),
      searchUsers(q.replace(/^@/, "")).catch((): UserRef[] => []),
      ...projectIds.map((id) => listMembers({ kind: "project", ref: id }, q)),
    ]);
    const groupOpts = myGroups
      .filter((g) => !picked.has(g.full_path))
      .map((g) => ({ value: `g:${g.full_path}`, label: g.full_path, hint: g.full_path.includes("/") ? t.team : t.group }));
    const seen = new Set<number>();
    const userOpts: Option[] = [];
    for (const u of projectMembers.flat()) {
      if (seen.has(u.id) || added.has(String(u.id))) continue;
      seen.add(u.id);
      userOpts.push({ value: `u:${u.id}`, label: `@${u.username}`, hint: u.name });
    }
    userOpts.sort((a, b) => a.label.localeCompare(b.label));
    for (const u of found) {
      if (seen.has(u.id) || added.has(String(u.id))) continue;
      seen.add(u.id);
      userOpts.push({ value: `u:${u.id}`, label: `@${u.username}`, hint: u.name || undefined });
    }
    return [...groupOpts, ...userOpts];
  }

  function add(o: Option) {
    const value = o.value.slice(2);
    if (o.value.startsWith("g:")) {
      if (!groups.some((g) => g.value === value)) onGroups([...groups, { value, label: o.label }]);
    } else if (!users.some((u) => u.value === value)) {
      onUsers([...users, { value, label: o.label, hint: o.hint }]);
    }
  }

  return (
    <Section
      title={
        <>
          Raters <span className="count">{people(everyone.size)}</span>
        </>
      }
      intro={`Everyone listed labels every ${t.long.replace(/s$/, "")} once. ${t.groups[0].toUpperCase()}${t.groups.slice(1)} follow ${t.name}: people who join or leave later are added or removed.`}
    >
      <p className="raters-add">
        <button type="button" onClick={() => setAdding(true)} aria-expanded={adding}>
          + Add {t.rater}
        </button>
      </p>

      {adding && (
        <div className="add-rater">
          <Picker
            id="add-rater"
            label={`Add ${t.rater}`}
            autoFocus
            // Everything already in the list counts as picked, so it isn't offered again.
            selected={[...groups.map((g) => ({ ...g, value: `g:${g.value}` })), ...users.map((u) => ({ ...u, value: `u:${u.value}` }))]}
            chips={false}
            onChange={(sel) => sel.length && add(sel[sel.length - 1])}
            load={candidates}
            placeholder={`${t.yourGroups}, members of the ${t.projects} above, or anyone by name`}
            emptyText={
              projectIds.length
                ? `No one by that name on ${t.name}, and nothing left to add.`
                : `No matching ${t.groups} or people. Pick a ${t.project} to see its members too.`
            }
          />
          <button type="button" onClick={() => setAdding(false)}>
            Done
          </button>
        </div>
      )}

      {groups.length + users.length === 0 && (
        <p className="muted">No raters yet. Add everyone who should label, including yourself if you will.</p>
      )}
      <ul className="rater-list" hidden={groups.length + users.length === 0}>
        {groups.map((g) => {
          const m = members[g.value];
          const isOpen = open[g.value];
          return (
            <li key={`g:${g.value}`} aria-label={g.value} className="group">
              <div className="row spread">
                <button
                  type="button"
                  className="link"
                  aria-expanded={!!isOpen}
                  aria-label={`${isOpen ? "Hide" : "Show"} members of ${g.value}`}
                  onClick={() => setOpen((o) => ({ ...o, [g.value]: !o[g.value] }))}
                >
                  {isOpen ? "▾" : "▸"} {g.label}
                </button>
                <span className="muted">
                  {m === undefined
                    ? "loading…"
                    : m === "error"
                      ? "couldn't load members"
                      : m.length >= MEMBER_LIMIT
                        ? `${MEMBER_LIMIT}+ people`
                        : people(m.length)}
                </span>
                <button type="button" aria-label={`Remove ${g.value}`} onClick={() => onGroups(groups.filter((x) => x.value !== g.value))}>
                  Remove
                </button>
              </div>
              {isOpen && Array.isArray(m) && (
                <ul className="nested">
                  {m.map((u) => (
                    <li key={u.id}>
                      <span>@{u.username}</span> <span className="muted">{u.name}</span>
                    </li>
                  ))}
                </ul>
              )}
            </li>
          );
        })}

        {users.map((u) => {
          const via = groupsOf(Number(u.value));
          return (
            <li key={`u:${u.value}`} aria-label={u.label}>
              <div className="row spread">
                <span>
                  {u.label} {u.hint && <span className="muted">{u.hint}</span>}
                </span>
                <span className="muted">added individually{via.length > 0 && ` · also in ${via.map((g) => g.value).join(", ")}`}</span>
                <button type="button" aria-label={`Remove ${u.label}`} onClick={() => onUsers(users.filter((x) => x.value !== u.value))}>
                  Remove
                </button>
              </div>
            </li>
          );
        })}
      </ul>
    </Section>
  );
}
