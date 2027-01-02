import { useEmoji, withEmoji } from "../emoji";

// Title shows an MR's title as its forge does: `code` as code, and :tada: as
// its emoji.
export function Title({ text }: { text: string }) {
  const names = useEmoji(text);
  // Every second part was between backticks.
  return text.split(/`([^`]+)`/).map((part, i) => (i % 2 ? <code key={i}>{part}</code> : withEmoji(part, names)));
}
