import { memo, useContext, useMemo } from "react";
import ReactMarkdown, { defaultUrlTransform, type Components, type Options } from "react-markdown";
import rehypeRaw from "rehype-raw";
import rehypeSanitize from "rehype-sanitize";
import remarkGfm from "remark-gfm";
import { useEmoji } from "../emoji";
import { SessionContext } from "../session";
import { rehypeForge, remarkBreaks, safeHTML } from "./forgeMarkdown";

// Markdown renders forge-flavoured text (MR descriptions, comments) the way
// the forge does, and safely: of the HTML in it, only what safeHTML allows is
// kept, and it's rendered by React, never inserted. Links open on the forge.
// Pictures become links: uploads to private projects only load in a browser
// signed in to GitLab, and the app can't send the token with an <img>.
// It's memoized since a page can show a hundred comments.
const components: Components = {
  a: ({ node: _node, ...props }) =>
    props.href?.startsWith("#") ? <a {...props} /> : <a {...props} target="_blank" rel="noopener noreferrer" />,
};

export const Markdown = memo(function Markdown({ text, base }: { text: string; base: string }) {
  // Links relative to the forge ("/uploads/…") resolve against the project.
  const resolve = (url: string) => defaultUrlTransform(url.startsWith("/") ? base.replace(/\/$/, "") + url : url);
  const cfg = useContext(SessionContext)?.cfg;
  const names = useEmoji(text);
  const plugins = useMemo((): Pick<Options, "remarkPlugins" | "rehypePlugins"> => {
    const links = cfg ? { forge: cfg.forge, forgeURL: cfg.forge_url, projectURL: base } : null;
    return {
      remarkPlugins: !cfg || cfg.forge === "gitlab" ? [remarkGfm] : [remarkGfm, remarkBreaks],
      rehypePlugins: [rehypeRaw, [rehypeSanitize, safeHTML], rehypeForge(links, names)],
    };
  }, [cfg, base, names]);
  return (
    <div className="markdown">
      <ReactMarkdown {...plugins} urlTransform={resolve} components={components}>
        {text}
      </ReactMarkdown>
    </div>
  );
});
