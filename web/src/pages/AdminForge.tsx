import { Fragment, useId, useRef, useState, type ComponentProps, type FormEvent, type ReactNode } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { admin, explain, inWords, labels, slugFrom, type AdminForge, type Check, type Counts, type Kind } from "../admin";
import { BackLink } from "../components/BackLink";
import { ConfirmRemoval } from "../components/ConfirmRemoval";
import { Section } from "../components/Section";
import { useLoad } from "../hooks";
import { terms } from "../terms";
import type { Loads } from "./Admin";

// Where each kind of forge is, unless it's someone's own.
const publicForges: Record<Kind, string> = {
  gitlab: "https://gitlab.com",
  github: "https://github.com",
  gitea: "https://gitea.com",
  forgejo: "https://codeberg.org",
};

type Settings = Omit<AdminForge, "address">;

// Settings as they're typed: a list is text, with commas.
type Fields = Omit<Settings, "allowed_groups" | "admins"> & { allowed_groups: string; admins: string };

const text = (s: Settings): Fields => ({ ...s, allowed_groups: s.allowed_groups.join(", "), admins: s.admins.join(", ") });
const list = (typed: string) =>
  typed
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean);
const settings = (f: Fields): Settings => ({ ...f, allowed_groups: list(f.allowed_groups), admins: list(f.admins) });

// changes are the settings in now that differ from those in before.
const changes = (before: Settings, now: Settings): Partial<Settings> =>
  Object.fromEntries(Object.entries(now).filter(([k, v]) => String(v) !== String(before[k as keyof Settings])));

const count = (n: number, what: string) => `${n} ${what}${n === 1 ? "" : "s"}`;

// useAsking runs what a button asks of the server, one thing at a time, and
// keeps why it was refused. A question that ends with the page leaving says so:
// its button must not work again before the next page is there.
function useAsking(kind?: Kind) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  async function ask(question: () => Promise<void | "leaving">) {
    setBusy(true);
    setError(null);
    try {
      if ((await question()) === "leaving") return;
    } catch (e) {
      setError(explain(e, kind));
    }
    setBusy(false);
  }
  return { busy, error, ask };
}

const Refusal = ({ children }: { children: string | null }) =>
  children && (
    <p className="error" role="alert">
      {children}
    </p>
  );

// NewForge adds a forge.
export function NewForge({ loads }: { loads: Loads }) {
  const navigate = useNavigate();
  return (
    <div className="dataset-page">
      <BackLink to="/admin">Forges</BackLink>
      <h1>Add forge</h1>
      <ForgeForm loads={loads} onSaved={() => navigate("/admin")} />
    </div>
  );
}

// EditForge changes a forge, signs everyone out of it, or removes it.
export function EditForge({ loads }: { loads: Loads }) {
  const { slug = "" } = useParams();
  const navigate = useNavigate();
  const { data: forge, error, setData } = useLoad(() => loads(admin.forge(slug)), [slug], explain);
  const [saved, setSaved] = useState(""); // the address of the forge last saved here

  if (!forge || (error && forge.slug !== slug))
    return error ? (
      <>
        <BackLink to="/admin">Forges</BackLink>
        <p className="error">Couldn't load the forge: {error}</p>
      </>
    ) : (
      <p className="muted">Loading…</p>
    );

  function onSaved(now: AdminForge) {
    setSaved(now.slug);
    setData((f) => f && { ...f, ...now });
    if (now.slug !== slug) navigate(`/admin/edit/${now.slug}`, { replace: true });
  }

  return (
    // The browser's history can lead from one forge straight to another: then
    // nothing that was typed for the first may stay.
    <div className="dataset-page" key={forge.slug}>
      <BackLink to="/admin">Forges</BackLink>
      <h1>Edit {forge.name}</h1>
      <ForgeForm forge={forge} loads={loads} saved={saved === forge.slug} onSaved={onSaved} />
      <SignEveryoneOut slug={forge.slug} onDone={() => setData((f) => f && { ...f, sessions: 0 })} />
      <RemoveForge slug={forge.slug} />
    </div>
  );
}

// ForgeForm has the settings of a forge, or of a new one without forge.
function ForgeForm({
  forge,
  loads,
  saved = false,
  onSaved,
}: {
  forge?: AdminForge & Counts;
  loads: Loads;
  saved?: boolean;
  onSaved: (now: AdminForge) => void;
}) {
  // Only what was typed here. Everything else shows the forge as it's stored,
  // or what follows from a new one's type and name. So what nobody touched is
  // never sent, and can't undo what a command changed meanwhile.
  const [typed, setTyped] = useState<Partial<Fields>>({});
  const type = (f: Partial<Fields>) => setTyped((t) => ({ ...t, ...f }));
  const kind = typed.kind ?? forge?.kind ?? "gitlab";
  const start: Fields = forge
    ? text(forge)
    : {
        slug: slugFrom(typed.name ?? ""),
        name: "",
        kind,
        url: publicForges[kind],
        client_id: "",
        token_login: false,
        allowed_groups: "",
        admins: "",
      };
  const forgejo = kind === "forgejo"; // its apps can't be limited to reading
  const fields: Fields = { ...start, ...typed, ...(forgejo && { client_id: "", token_login: true }) };
  const changed = changes(settings(start), settings(fields));
  const dirty = Object.keys(changed).length > 0;
  const { busy, error, ask } = useAsking(kind);

  // The forge's address when its field was last left: half of one is no use.
  const [left, setLeft] = useState<string>();

  // What was tested last. It says nothing about the form once that's changed.
  const target = { kind, url: fields.url, client_id: fields.client_id };
  const what = JSON.stringify(target);
  const [tested, setTested] = useState<{ what: string; checks?: Check[] }>();

  const save = (e: FormEvent) => {
    e.preventDefault();
    void ask(async () => {
      if (!forge) {
        onSaved(await admin.add(settings(fields)));
        return "leaving";
      }
      const now = dirty ? await admin.edit(forge.slug, changed) : forge;
      setTyped((t) => (t === typed ? {} : t)); // what's typed meanwhile stays
      onSaved(now);
    });
  };
  const test = () =>
    ask(async () => {
      setTested({ what });
      const checks = await admin.test(target);
      setTested({ what, checks });
    });

  const t = terms(kind);
  const label = labels(kind);
  const moves = forge && fields.slug !== forge.slug;

  return (
    <form onSubmit={save} className="dataset-form forge-form">
      <Section title="Forge" intro="Where it is, and what people see of it here.">
        {forge ? (
          <>
            <dl className="facts">
              <dt>{label.kind}</dt>
              <dd>{t.name}</dd>
              <dt>{label.url}</dt>
              <dd>{forge.url}</dd>
            </dl>
            <p className="hint">They can't change: the datasets here belong to that forge.</p>
          </>
        ) : (
          <>
            <label htmlFor="kind">{label.kind}</label>
            <select id="kind" value={kind} onChange={(e) => type({ kind: e.target.value as Kind })}>
              {(Object.keys(publicForges) as Kind[]).map((k) => (
                <option key={k} value={k}>
                  {terms(k).name}
                </option>
              ))}
            </select>
            <Field
              label={label.url}
              inputMode="url"
              value={fields.url}
              onChange={(e) => type({ url: e.target.value })}
              onBlur={() => setLeft(typed.url)}
              required
            />
          </>
        )}
        <Field
          label={label.name}
          hint="What people see at the top of each page, and where they choose a forge."
          value={fields.name}
          onChange={(e) => type({ name: e.target.value })}
          required
        />
        <Field
          label={label.slug}
          before={`${location.origin}/`}
          hint={
            moves ? (
              <strong>
                Old links to /{forge.slug} stop working, and everyone on it signs in again
                {forge.sessions > 0 && ` (it ends ${count(forge.sessions, "session")})`}.
              </strong>
            ) : (
              "Where people open it."
            )
          }
          value={fields.slug}
          onChange={(e) => type({ slug: e.target.value })}
          required
        />
      </Section>

      <Section
        title="Signing in"
        intro={
          forgejo
            ? "With tokens people make on the forge. Pullabel can only read."
            : "Through an app on the forge, with tokens people make there, or both. Pullabel can only read either way."
        }
      >
        <AppToMake kind={kind} url={left ?? start.url} loads={loads} />
        {!forgejo && <Field label={label.client_id} value={fields.client_id} onChange={(e) => type({ client_id: e.target.value })} />}
        <label className="option">
          <input
            type="checkbox"
            checked={fields.token_login}
            disabled={forgejo}
            onChange={(e) => type({ token_login: e.target.checked })}
          />
          <span className="option-name">{label.token_login}</span>
          <span className="option-hint">
            Each person makes their own on {t.name} and pastes it.{!forgejo && " No app is needed then."}
          </span>
        </label>
      </Section>

      <Section title="People" intro="Checked on the forge each time someone signs in.">
        <Field
          label={label.allowed_groups}
          hint={
            <>
              {t.groups[0].toUpperCase() + t.groups.slice(1)} on {t.name}, with commas between them, such as{" "}
              {kind === "gitlab" ? (
                <>
                  <code>acme/engineering</code>. Members of their subgroups count too.
                </>
              ) : (
                <>
                  <code>acme</code> or <code>acme/backend</code>.
                </>
              )}{" "}
              <code>*</code> is anyone with an account there.
            </>
          }
          value={fields.allowed_groups}
          onChange={(e) => type({ allowed_groups: e.target.value })}
          required
        />
        <Field
          label={label.admins}
          hint={
            <>
              Optional, with commas between them. They see and manage every dataset here. A user ID, such as <code>id:1234</code>, is safer
              than a username: once a username is given up, someone else can take it.
            </>
          }
          value={fields.admins}
          onChange={(e) => type({ admins: e.target.value })}
        />
      </Section>

      {/* The bar stays in view, so what its buttons answer is in it. */}
      <div className={`form-actions${forge && dirty ? " dirty" : ""}`}>
        <div className="answer">
          <div role="status">
            {tested?.what === what &&
              (tested.checks ? (
                <ul className="checks" aria-label="Connection test">
                  {tested.checks.map((c) => (
                    <li key={c.name} className={c.status}>
                      <strong>
                        {c.name[0].toUpperCase() + c.name.slice(1)}: {found[c.status]}
                      </strong>{" "}
                      <span>{inWords(c.detail, kind)}</span>
                    </li>
                  ))}
                </ul>
              ) : (
                busy && <p className="muted">Testing…</p>
              ))}
          </div>
          <Refusal>{error}</Refusal>
        </div>
        <div className="row">
          <button className={forge && !dirty ? undefined : "primary"} type="submit" disabled={busy}>
            {forge ? "Save changes" : "Add forge"}
          </button>
          <button type="button" onClick={test} disabled={busy}>
            Test connection
          </button>
          {forge ? (
            <span className="save-state" role="status">
              {dirty ? "Unsaved changes." : saved && "Saved."}
            </span>
          ) : (
            <Link to="/admin" className="button">
              Cancel
            </Link>
          )}
        </div>
      </div>
    </form>
  );
}

const found: Record<Check["status"], string> = { ok: "OK", warn: "warning", fail: "failed", skip: "skipped" };

// Field is a setting that's typed: its label, and a line on what goes there.
function Field({ label, hint, before, ...input }: { label: string; hint?: ReactNode; before?: string } & ComponentProps<"input">) {
  const id = useId();
  return (
    <>
      <label htmlFor={id}>{label}</label>
      <div className="typed">
        {before && <span className="muted">{before}</span>}
        <input id={id} aria-describedby={`${id}-hint`} autoComplete="off" autoCapitalize="none" spellCheck={false} {...input} />
      </div>
      {/* It may come to say what a change costs. */}
      <p id={`${id}-hint`} className="hint" role="status">
        {hint}
      </p>
    </>
  );
}

// AppToMake says how to make the app people sign in with, on the forge at url.
function AppToMake({ kind, url, loads }: { kind: Kind; url: string; loads: Loads }) {
  // The first question finds out whether there's a session, as loading any page
  // does. Later ones mustn't take away a form that's being filled in.
  const first = useRef(true);
  const [tries, setTries] = useState(1);
  const { data: app, error } = useLoad(
    () => {
      const answer = admin.app({ kind, url });
      if (!first.current) return answer;
      first.current = false;
      return loads(answer);
    },
    [kind, url, tries],
    (e) => explain(e, kind),
  );
  if (error)
    return (
      <>
        <p className="error">{error}</p>
        <p>
          <button type="button" onClick={() => setTries(tries + 1)}>
            Try again
          </button>
        </p>
      </>
    );
  if (app?.kind !== kind) return <p className="muted">Loading…</p>;
  if (app.no_app) return <p>{app.note}</p>;
  return (
    <>
      <p>
        Create {app.app} at{" "}
        <a href={app.page} target="_blank" rel="noreferrer">
          {app.page?.replace(/^https?:\/\//, "")}
        </a>{" "}
        with:
      </p>
      <dl className="facts">
        {app.fields?.map((f) => (
          <Fragment key={f.name}>
            <dt>{f.name}</dt>
            <dd>
              {f.value} {/^https?:/.test(f.value) && <Copy value={f.value} />}
            </dd>
          </Fragment>
        ))}
      </dl>
      {app.note && <p className="hint">{app.note}</p>}
    </>
  );
}

// Copy is there where the browser lets pages copy: over https:// or on
// localhost.
function Copy({ value }: { value: string }) {
  const [copied, setCopied] = useState(false);
  if (!navigator.clipboard) return null;
  return (
    <button
      type="button"
      onClick={() =>
        navigator.clipboard.writeText(value).then(
          () => setCopied(true),
          () => {},
        )
      }
    >
      {copied ? "Copied" : "Copy"}
    </button>
  );
}

function SignEveryoneOut({ slug, onDone }: { slug: string; onDone: () => void }) {
  const { busy, error, ask } = useAsking();
  const [ended, setEnded] = useState<number>();
  const signOut = () =>
    ask(async () => {
      const { sessions } = await admin.signEveryoneOut(slug);
      setEnded(sessions);
      onDone();
    });
  return (
    <Section
      title="Sign everyone out"
      intro="People keep the access they signed in with until they sign in again. After taking away a group or an admin, sign everyone out to make that count now."
    >
      <div className="row">
        <button type="button" onClick={signOut} disabled={busy}>
          Sign everyone out
        </button>
        <span className="muted" role="status">
          {ended !== undefined && `Signed out of ${count(ended, "session")}.`}
        </span>
      </div>
      <Refusal>{error}</Refusal>
    </Section>
  );
}

function RemoveForge({ slug }: { slug: string }) {
  const navigate = useNavigate();
  const { busy, error, ask } = useAsking();
  const [goes, setGoes] = useState<Counts>(); // what goes with it, once asked
  return (
    <Section title="Remove forge" intro="Takes it away for everyone, with its datasets and answers." tone="danger">
      {goes ? (
        <ConfirmRemoval
          verb="Remove"
          name={slug}
          remove={async () => {
            await admin.remove(slug);
            navigate("/admin", { replace: true });
          }}
          explain={explain}
          onKeep={() => setGoes(undefined)}
        >
          This deletes {count(goes.datasets, "dataset")}, {count(goes.answers, "answer")} and {count(goes.sessions, "session")}. There's no
          way back.
        </ConfirmRemoval>
      ) : (
        <button type="button" className="danger" disabled={busy} onClick={() => ask(async () => setGoes(await admin.forge(slug)))}>
          Remove forge…
        </button>
      )}
      <Refusal>{error}</Refusal>
    </Section>
  );
}
