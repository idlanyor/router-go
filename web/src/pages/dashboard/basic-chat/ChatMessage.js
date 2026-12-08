import { memo, useRef, useState } from "react";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import rehypeHighlight from "rehype-highlight";
import { common } from "lowlight";
import dockerfile from "highlight.js/lib/languages/dockerfile";
import nginx from "highlight.js/lib/languages/nginx";
import powershell from "highlight.js/lib/languages/powershell";
import "./highlight.css";

// Only fenced blocks that name a language are coloured; guessing is often wrong.
const REHYPE_PLUGINS = [[rehypeHighlight, { detect: false, languages: { ...common, dockerfile, nginx, powershell } }]];

async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    return false;
  }
}

function CopyButton({ getText, label }) {
  const [copied, setCopied] = useState(false);
  return (
    <button
      type="button"
      onClick={async () => {
        if (await copyText(getText())) {
          setCopied(true);
          setTimeout(() => setCopied(false), 1500);
        }
      }}
      aria-label={label}
      title={label}
      className="flex items-center gap-1 rounded-md px-1.5 py-1 text-xs text-ic-muted hover:bg-ic-surface-3 hover:text-ic-ink"
    >
      <span className="material-symbols-outlined text-[16px]">{copied ? "check" : "content_copy"}</span>
    </button>
  );
}

function CodeBlock({ children }) {
  const ref = useRef(null);
  const language = /language-([\w+-]+)/.exec(children?.props?.className || "")?.[1] || "";
  return (
    <div className="chat-code my-3 overflow-hidden rounded-xl border border-ic-border bg-ic-surface-2">
      <div className="flex items-center justify-between border-b border-ic-border px-3 py-1">
        <span className="text-xs text-ic-muted">{language}</span>
        <CopyButton label="Salin kode" getText={() => ref.current?.textContent || ""} />
      </div>
      <pre ref={ref} className="overflow-x-auto p-3 text-[13px] leading-relaxed [&>code]:!bg-transparent [&>code]:!p-0 [&>code]:!text-[13px]">{children}</pre>
    </div>
  );
}

// Tailwind resets element styles, so each Markdown element is styled here.
// react-markdown does not render raw HTML, so model output cannot inject markup.
const COMPONENTS = {
  pre: CodeBlock,
  code: ({ className, children }) => (
    <code className={className ? "font-mono" : "rounded bg-ic-surface-2 px-1 py-0.5 font-mono text-[0.9em]"}>{children}</code>
  ),
  p: ({ children }) => <p className="my-2.5 leading-7">{children}</p>,
  h1: ({ children }) => <h3 className="mb-2 mt-5 text-xl font-semibold">{children}</h3>,
  h2: ({ children }) => <h3 className="mb-2 mt-5 text-lg font-semibold">{children}</h3>,
  h3: ({ children }) => <h4 className="mb-1.5 mt-4 font-semibold">{children}</h4>,
  ul: ({ children }) => <ul className="my-2.5 list-disc space-y-1 pl-6">{children}</ul>,
  ol: ({ children, start }) => <ol start={start} className="my-2.5 list-decimal space-y-1 pl-6">{children}</ol>,
  li: ({ children }) => <li className="leading-7">{children}</li>,
  a: ({ href, children }) => <a href={href} target="_blank" rel="noreferrer noopener" className="text-ic-accent-text underline">{children}</a>,
  // Remote images would let model output make the browser call arbitrary addresses.
  img: ({ src, alt }) => <a href={src} target="_blank" rel="noreferrer noopener" className="text-ic-accent-text underline">{alt || src}</a>,
  blockquote: ({ children }) => <blockquote className="my-3 border-l-2 border-ic-border-strong pl-3 text-ic-muted">{children}</blockquote>,
  hr: () => <hr className="my-5 border-ic-border" />,
  table: ({ children }) => <div className="my-3 overflow-x-auto"><table className="w-full border-collapse text-sm">{children}</table></div>,
  th: ({ children }) => <th className="border-b border-ic-border-strong px-3 py-2 text-left font-semibold">{children}</th>,
  td: ({ children }) => <td className="border-b border-ic-border px-3 py-2 align-top">{children}</td>,
};

function ChatMessage({ message, onRegenerate }) {
  if (message.role === "user") {
    return (
      <div className="flex flex-col items-end gap-2" data-i18n-skip>
        {message.attachments?.length > 0 && (
          <div className="flex flex-wrap justify-end gap-2">
            {message.attachments.map((image) => (
              <img key={image.id} src={image.dataUrl} alt={image.name} className="max-h-56 max-w-[16rem] rounded-2xl object-cover" />
            ))}
          </div>
        )}
        {message.content && (
          <div className="max-w-[85%] whitespace-pre-wrap break-words rounded-3xl bg-ic-surface-3 px-4 py-2.5 leading-7">
            {message.content}
          </div>
        )}
      </div>
    );
  }

  const streaming = message.status === "streaming";
  return (
    <div className="min-w-0" data-i18n-skip>
      <div className="break-words text-[15px]">
        {message.content && <ReactMarkdown remarkPlugins={[remarkGfm]} rehypePlugins={REHYPE_PLUGINS} components={COMPONENTS}>{message.content}</ReactMarkdown>}
        {streaming && <span aria-label="Sedang menjawab" className="inline-block size-3 animate-pulse rounded-full bg-ic-ink" />}
      </div>
      {message.status === "error" && (
        <p role="alert" className="mt-1 rounded-xl border border-ic-danger/40 bg-ic-danger/10 px-3 py-2 text-sm text-ic-danger">
          {message.error || "Gagal mendapat jawaban."}
        </p>
      )}
      {!streaming && (
        <div className="mt-1 flex items-center gap-1">
          {message.content && <CopyButton label="Salin jawaban" getText={() => message.content} />}
          {onRegenerate && (
            <button type="button" onClick={onRegenerate} aria-label="Buat ulang" title="Buat ulang" className="rounded-md px-1.5 py-1 text-ic-muted hover:bg-ic-surface-3 hover:text-ic-ink">
              <span className="material-symbols-outlined text-[16px]">refresh</span>
            </button>
          )}
          {message.model && <span className="ml-1 text-xs text-ic-muted">{message.model}</span>}
        </div>
      )}
    </div>
  );
}

export default memo(ChatMessage);
