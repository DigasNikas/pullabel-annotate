import { useEffect, useRef, useState, type KeyboardEvent } from "react";

export type Option = { value: string; label: string; hint?: string };

type Props = {
  id: string;
  label: string;
  selected: Option[];
  onChange: (selected: Option[]) => void;
  // load returns the options matching a search; "" means "what to show first".
  load: (query: string) => Promise<Option[]>;
  placeholder?: string;
  emptyText?: string;
  // chips: show picks as removable chips above the input (default). Off when
  // the caller shows picks itself, e.g. as rows in a list below. The options
  // then close after a pick, as they'd cover it.
  chips?: boolean;
  autoFocus?: boolean;
};

// Picker is a multi-select combobox: type to search, pick from the list,
// remove picks with their × button.
export function Picker({ id, label, selected, onChange, load, placeholder, emptyText = "No matches.", chips = true, autoFocus }: Props) {
  const [query, setQuery] = useState("");
  const [open, setOpen] = useState(false);
  const [options, setOptions] = useState<Option[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [active, setActive] = useState(0);
  const loadRef = useRef(load);
  loadRef.current = load;

  // Search as the user types, a moment after they stop.
  useEffect(() => {
    if (!open) return;
    let cancelled = false;
    const t = setTimeout(
      () => {
        loadRef.current(query.trim()).then(
          (o) => {
            if (cancelled) return;
            setOptions(o);
            setError(null);
            setActive(0);
          },
          (e) => !cancelled && setError(String(e)),
        );
      },
      query ? 250 : 0,
    );
    return () => {
      cancelled = true;
      clearTimeout(t);
    };
  }, [query, open]);

  const picked = new Set(selected.map((o) => o.value));
  const shown = (options ?? []).filter((o) => !picked.has(o.value));
  const listId = `${id}-options`;

  function choose(o: Option) {
    onChange([...selected, o]);
    setQuery("");
    setActive(0);
    if (!chips) setOpen(false);
  }

  function onKeyDown(e: KeyboardEvent<HTMLInputElement>) {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      setOpen(true);
      setActive((a) => Math.min(a + 1, shown.length - 1));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setActive((a) => Math.max(a - 1, 0));
    } else if (e.key === "Enter" && open && shown[active]) {
      e.preventDefault();
      choose(shown[active]);
    } else if (e.key === "Escape") {
      setOpen(false);
    } else if (e.key === "Backspace" && chips && !query && selected.length > 0) {
      onChange(selected.slice(0, -1));
    }
  }

  return (
    <div className="picker">
      <label htmlFor={id}>{label}</label>
      {chips && selected.length > 0 && (
        <ul className="chips">
          {selected.map((o) => (
            <li key={o.value} className="chip">
              {o.label}
              <button type="button" aria-label={`Remove ${o.label}`} onClick={() => onChange(selected.filter((s) => s.value !== o.value))}>
                ×
              </button>
            </li>
          ))}
        </ul>
      )}
      <input
        id={id}
        role="combobox"
        aria-expanded={open}
        aria-controls={listId}
        aria-autocomplete="list"
        aria-activedescendant={open && shown[active] ? `${id}-opt-${shown[active].value}` : undefined}
        autoComplete="off"
        autoFocus={autoFocus}
        value={query}
        placeholder={placeholder}
        onChange={(e) => {
          setQuery(e.target.value);
          setOpen(true);
        }}
        onFocus={() => setOpen(true)}
        onClick={() => setOpen(true)}
        onBlur={() => setOpen(false)}
        onKeyDown={onKeyDown}
      />
      {open && (
        <ul id={listId} role="listbox" className="options">
          {error && <li className="error">{error}</li>}
          {!error && options === null && <li className="muted">Loading…</li>}
          {!error && options !== null && shown.length === 0 && (
            <li className="muted">{options.length > 0 ? "You've picked all of them." : emptyText}</li>
          )}
          {shown.map((o, i) => (
            <li
              key={o.value}
              id={`${id}-opt-${o.value}`}
              role="option"
              aria-selected={i === active}
              className={i === active ? "active" : undefined}
              // mousedown, not click: keep focus in the input so the list stays open.
              onMouseDown={(e) => {
                e.preventDefault();
                choose(o);
              }}
              onMouseEnter={() => setActive(i)}
            >
              {o.label}
              {o.hint && <span className="muted"> {o.hint}</span>}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
