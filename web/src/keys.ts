// isShortcut tells a key pressed for the page from one typed into a field or
// meant for the browser. A tick box takes no letters, so right after ticking
// one the page's keys still work.
export function isShortcut(e: KeyboardEvent): boolean {
  if (e.metaKey || e.ctrlKey || e.altKey) return false;
  return !(e.target as HTMLElement | null)?.closest?.('input:not([type="checkbox"]), textarea, select');
}

// shortcutFor returns the keyboard shortcut for the label key at index, if any.
export function shortcutFor(index: number): string | null {
  return index >= 0 && index < 9 ? String(index + 1) : null;
}
