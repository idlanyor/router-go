import { useEffect } from "react";
import { createPortal } from "react-dom";
import { cn } from "@/shared/utils/cn";

// Full-screen panel on phones; a right-side panel from md up.
const widths = { sm: "md:max-w-[400px]", md: "md:max-w-[500px]", lg: "md:max-w-[640px]", xl: "md:max-w-[820px]", full: "" };

export default function Drawer({ isOpen, onClose, title, children, width = "md", className }) {
  useEffect(() => {
    if (!isOpen) return undefined;
    document.body.style.overflow = "hidden";
    const onKey = (e) => { if (e.key === "Escape") onClose?.(); };
    document.addEventListener("keydown", onKey);
    return () => { document.body.style.overflow = ""; document.removeEventListener("keydown", onKey); };
  }, [isOpen, onClose]);

  if (!isOpen) return null;

  return createPortal(
    <div className="fixed inset-0 z-[70] flex justify-end">
      <div className="absolute inset-0 bg-slate-950/55 fade-in" onClick={onClose} aria-hidden="true" />
      <aside
        role="dialog"
        aria-modal="true"
        className={cn(
          "relative flex flex-col w-full h-full bg-ic-surface md:border-l border-ic-border shadow-ic-lg slide-in-right",
          widths[width] || widths.md,
          className
        )}
      >
        <div className="flex items-center gap-2 h-14 shrink-0 px-2 md:px-4 border-b border-ic-border pt-safe">
          <button
            type="button"
            onClick={onClose}
            aria-label="Close"
            className="grid place-items-center size-10 rounded-ic-control text-ic-muted hover:bg-ic-surface-2 hover:text-ic-ink"
          >
            <span className="material-symbols-outlined text-[22px]">arrow_back</span>
          </button>
          {title && <h2 className="flex-1 min-w-0 truncate text-base font-bold text-ic-ink">{title}</h2>}
        </div>
        <div className="flex-1 overflow-y-auto overscroll-contain p-4 md:p-6 pb-safe">{children}</div>
      </aside>
    </div>,
    document.body
  );
}
