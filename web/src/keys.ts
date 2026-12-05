// shortcutFor returns the keyboard shortcut for the label key at index, if any.
export function shortcutFor(index: number): string | null {
  return index >= 0 && index < 9 ? String(index + 1) : null;
}
