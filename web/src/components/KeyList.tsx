import { useEffect, useRef, useState, type ClipboardEvent, type KeyboardEvent } from "react";

type Props = { value: string[]; onChange: (keys: string[]) => void };

// KeyList edits the labels a new dataset starts with: one row per label,
// Enter for the next one, Backspace on an empty row to drop it. The order
// sets the raters' keyboard shortcuts, shown next to each row and in a
// preview of the buttons raters will see.
export function KeyList({ value, onChange }: Props) {
  const inputs = useRef<(HTMLInputElement | null)[]>([]);
  const [focus, setFocus] = useState<number | null>(null);

  useEffect(() => {
    if (focus === null) return;
    inputs.current[focus]?.focus();
    setFocus(null);
  }, [focus, value]);

  const set = (i: number, v: string) => onChange(value.map((k, j) => (j === i ? v : k)));
  const insertAfter = (i: number, items: string[] = [""]) => {
    onChange([...value.slice(0, i + 1), ...items, ...value.slice(i + 1)]);
    setFocus(i + items.length);
  };
  const remove = (i: number) => {
    const next = value.filter((_, j) => j !== i);
    onChange(next.length ? next : [""]);
    setFocus(Math.max(0, i - 1));
  };

  function onKeyDown(i: number, e: KeyboardEvent<HTMLInputElement>) {
    if (e.key === "Enter") {
      e.preventDefault();
      insertAfter(i);
    } else if (e.key === "Backspace" && value[i] === "" && value.length > 1) {
      e.preventDefault();
      remove(i);
    }
  }

  // Pasting a list (one label per line) fills several rows at once.
  function onPaste(i: number, e: ClipboardEvent<HTMLInputElement>) {
    const lines = e.clipboardData
      .getData("text")
      .split(/\r?\n/)
      .map((l) => l.trim())
      .filter(Boolean);
    if (lines.length < 2) return;
    e.preventDefault();
    const [first, ...rest] = lines;
    const next = [...value];
    next[i] = value[i] ? `${value[i]}${first}` : first;
    onChange([...next.slice(0, i + 1), ...rest, ...next.slice(i + 1)]);
    setFocus(i + rest.length);
  }

  const trimmed = value.map((k) => k.trim());
  const isDuplicate = (i: number) => trimmed[i] !== "" && trimmed.indexOf(trimmed[i]) !== i;
  const filled = trimmed.filter((k, i) => k !== "" && !isDuplicate(i));

  return (
    <div className="keylist">
      <ol>
        {value.map((k, i) => (
          <li key={i}>
            <kbd aria-hidden="true">{i < 9 ? i + 1 : " "}</kbd>
            <input
              ref={(el) => {
                inputs.current[i] = el;
              }}
              aria-label={`Label ${i + 1}`}
              aria-invalid={isDuplicate(i) || undefined}
              value={k}
              maxLength={64}
              placeholder={i === 0 ? "e.g. low" : ""}
              onChange={(e) => set(i, e.target.value)}
              onKeyDown={(e) => onKeyDown(i, e)}
              onPaste={(e) => onPaste(i, e)}
            />
            <button type="button" aria-label={`Remove label ${i + 1}`} onClick={() => remove(i)}>
              ×
            </button>
            {isDuplicate(i) && <span className="error">Already listed</span>}
          </li>
        ))}
      </ol>
      <button type="button" onClick={() => insertAfter(value.length - 1)}>
        + Add label
      </button>
      {filled.length > 0 && (
        <div role="group" aria-label="Raters will see" className="preview">
          <span className="muted">Raters will see:</span>
          {filled.map((k, i) => (
            <span key={k} className="tape preview-key">
              {i < 9 && <kbd>{i + 1}</kbd>}
              {k}
            </span>
          ))}
        </div>
      )}
    </div>
  );
}
