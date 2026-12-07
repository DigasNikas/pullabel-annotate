import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";

// Markdown renders GitLab-flavoured text (MR descriptions, comments) safely:
// raw HTML in the source is dropped, never inserted, and links open on GitLab.
// Images become links: uploads to private projects only load in a browser
// signed in to GitLab, and the app can't send the token with an <img>.
export function Markdown({ text, base }: { text: string; base: string }) {
  const resolve = (url: string) => (url.startsWith("/") ? base.replace(/\/$/, "") + url : url);
  return (
    <div className="markdown">
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        skipHtml
        components={{
          a: ({ href, children }) => (
            <a href={href ? resolve(href) : undefined} target="_blank" rel="noopener noreferrer">
              {children}
            </a>
          ),
          img: ({ src, alt }) => (
            <a href={typeof src === "string" ? resolve(src) : undefined} target="_blank" rel="noopener noreferrer">
              {alt || "image"}
            </a>
          ),
        }}
      >
        {text}
      </ReactMarkdown>
    </div>
  );
}
