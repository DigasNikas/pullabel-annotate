import { useContext, useMemo } from "react";
import ReactMarkdown, { defaultUrlTransform, type Components } from "react-markdown";
import remarkGfm from "remark-gfm";
import { SessionContext } from "../session";
import { remarkForge } from "./forgeMarkdown";

// Markdown renders forge-flavoured text (MR descriptions, comments) the way
// the forge does, and safely: raw HTML in the source is dropped, never
// inserted; references (#12, !34) and @mentions link to the forge, and links
// open there.
// Images become links: uploads to private projects only load in a browser
// signed in to GitLab, and the app can't send the token with an <img>.
const components: Components = {
  a: ({ href, children }) => (
    <a href={href} target="_blank" rel="noopener noreferrer">
      {children}
    </a>
  ),
  img: ({ src, alt }) => (
    <a href={typeof src === "string" ? src : undefined} target="_blank" rel="noopener noreferrer">
      {alt || "image"}
    </a>
  ),
};

export function Markdown({ text, base }: { text: string; base: string }) {
  // Links relative to the forge ("/uploads/…") resolve against the project.
  const resolve = (url: string) => defaultUrlTransform(url.startsWith("/") ? base.replace(/\/$/, "") + url : url);
  const cfg = useContext(SessionContext)?.cfg;
  const plugins = useMemo(
    () => [remarkGfm, remarkForge(cfg ? { forge: cfg.forge, forgeURL: cfg.forge_url, projectURL: base } : null)],
    [cfg, base],
  );
  return (
    <div className="markdown">
      <ReactMarkdown remarkPlugins={plugins} skipHtml urlTransform={resolve} components={components}>
        {text}
      </ReactMarkdown>
    </div>
  );
}
