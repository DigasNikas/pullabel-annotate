import { useId, useState, type ReactNode } from "react";

// ConfirmRemoval stands between people and what can't be undone: they type the
// name of what's about to go. children say what goes with it.
export function ConfirmRemoval({
  verb,
  name,
  remove,
  explain = String,
  onKeep,
  children,
}: {
  verb: string; // as on the button: Delete acme for good
  name: string;
  remove: () => Promise<void>; // and leave the page
  explain?: (error: unknown) => string;
  onKeep: () => void;
  children: ReactNode;
}) {
  const id = useId();
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function confirm() {
    setBusy(true);
    setError(null);
    try {
      await remove();
    } catch (e) {
      setError(explain(e));
      setBusy(false);
    }
  }

  return (
    <div className="confirm-delete">
      <p>{children}</p>
      <label htmlFor={id}>
        Type <code>{name}</code> to confirm
      </label>
      <input
        id={id}
        autoFocus // the button that led here is gone
        autoComplete="off"
        autoCapitalize="none"
        spellCheck={false}
        value={typed}
        onChange={(e) => setTyped(e.target.value)}
      />
      <div className="row confirm-actions">
        <button type="button" className="danger solid" disabled={busy || typed !== name} onClick={confirm}>
          {verb} {name} for good
        </button>
        <button type="button" onClick={onKeep}>
          Keep it
        </button>
      </div>
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
    </div>
  );
}
