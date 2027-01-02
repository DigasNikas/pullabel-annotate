import { useEffect, useState } from "react";

// What each emoji is called on a forge: "tada" is 🎉.
export type EmojiNames = Record<string, string>;

// A name between colons, unless it's part of a word, a path or a time.
const NAME = /(?<![\w/]):([a-z0-9_+-]+):(?!\w)/g;

// withEmoji turns ":tada:" into 🎉, and leaves names it doesn't know.
export const withEmoji = (text: string, names: EmojiNames) =>
  text.replace(NAME, (was, name: string) => (Object.hasOwn(names, name) ? names[name] : was));

const none: EmojiNames = {};
let all = none;

// useEmoji returns the names a text needs. There are nearly 2,000, so they
// load the first time a text has one.
export function useEmoji(text: string): EmojiNames {
  const [names, setNames] = useState(all);
  const wanted = names === none && text.search(NAME) >= 0;
  useEffect(() => {
    if (!wanted) return;
    let gone = false;
    import("markdown-it-emoji/lib/data/full.mjs").then(
      (m) => {
        all = m.default;
        if (!gone) setNames(all);
      },
      () => {}, // the name is still readable
    );
    return () => {
      gone = true;
    };
  }, [wanted]);
  return names;
}
