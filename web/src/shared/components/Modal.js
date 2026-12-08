import { useEffect, useId, useRef } from "react";
import { createPortal } from "react-dom";
import { cn } from "@/shared/utils/cn";
import Button from "./Button";

// Below sm the dialog is a bottom sheet (thumb-reachable actions, full width);
// from sm up it is a centred dialog. One component, same API for every caller.
const sizes = { sm: "sm:max-w-sm", md: "sm:max-w-md", lg: "sm:max-w-lg", xl: "sm:max-w-xl", "2xl": "sm:max-w-2xl", full: "sm:max-w-4xl" };

let openCount = 0;

export default function Modal({
  isOpen,
  onClose,
  title,
  description,
  children,
  footer,
  size = "md",
  closeOnOverlay = true,
  className,
  bodyClassName,
}) {
  const titleId = useId();
  const panelRef = useRef(null);
  const closeRef = useRef(onClose);
  closeRef.current = onClose;

  useEffect(() => {
    if (!isOpen) return undefined;
    openCount += 1;
    document.body.style.overflow = "hidden";
    const previous = document.activeElement;
    const onKey = (e) => { if (e.key === "Escape") closeRef.current?.(); };
    document.addEventListener("keydown", onKey);
    requestAnimationFrame(() => panelRef.current?.focus());
    return () => {
      document.removeEventListener("keydown", onKey);
      openCount -= 1;
      if (openCount <= 0) { openCount = 0; document.body.style.overflow = ""; }
      if (previous && typeof previous.focus === "function") previous.focus();
    };
  }, [isOpen]);

  if (!isOpen) return null;

  return createPortal(
    <div className="fixed inset-0 z-[70] flex items-end sm:items-center justify-center sm:p-6">
      <div className="absolute inset-0 bg-slate-950/55 fade-in" onClick={closeOnOverlay ? onClose : undefined} aria-hidden="true" />
      <div
        ref={panelRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby={title ? titleId : undefined}
        tabIndex={-1}
        className={cn(
          "relative flex flex-col w-full max-h-[92dvh] bg-ic-surface text-ic-ink outline-none",
          "rounded-t-ic-tile sm:rounded-ic-tile border-t sm:border border-ic-border shadow-ic-lg",
          "sheet-up sm:animate-none sm:pop-in",
          sizes[size] || sizes.md,
          className
        )}
      >
        <div className="sm:hidden mx-auto mt-2.5 h-1.5 w-10 rounded-full bg-ic-surface-3" aria-hidden="true" />
        {(title || description) && (
          <div className="flex items-start gap-3 px-5 sm:px-6 pt-4 sm:pt-6 pb-3">
            <div className="flex-1 min-w-0">
              {title && <h2 id={titleId} className="text-lg font-bold leading-snug">{title}</h2>}
              {description && <p className="text-[13px] text-ic-muted mt-1">{description}</p>}
            </div>
            <button
              type="button"
              onClick={onClose}
              aria-label="Close"
              className="-mr-2 -mt-1 grid place-items-center size-10 shrink-0 rounded-ic-control text-ic-muted hover:bg-ic-surface-2 hover:text-ic-ink"
            >
              <span className="material-symbols-outlined text-[22px]">close</span>
            </button>
          </div>
        )}
        <div className={cn("flex-1 min-h-0 overflow-y-auto overscroll-contain px-5 sm:px-6 pb-5 sm:pb-6", !title && "pt-5 sm:pt-6", bodyClassName)}>
          {children}
        </div>
        {footer && (
          <div className="flex flex-col-reverse sm:flex-row sm:items-center sm:justify-end gap-2 px-5 sm:px-6 py-4 border-t border-ic-border pb-[max(1rem,env(safe-area-inset-bottom))] sm:pb-4 [&>button]:w-full sm:[&>button]:w-auto">
            {footer}
          </div>
        )}
      </div>
    </div>,
    document.body
  );
}

export function ConfirmModal({
  isOpen,
  onClose,
  onConfirm,
  title = "Confirm",
  message,
  confirmText = "Confirm",
  cancelText = "Cancel",
  variant = "danger",
  loading = false,
}) {
  return (
    <Modal
      isOpen={isOpen}
      onClose={onClose}
      title={title}
      size="sm"
      footer={
        <>
          <Button variant="ghost" onClick={onClose} disabled={loading}>{cancelText}</Button>
          <Button variant={variant} onClick={onConfirm} loading={loading}>{confirmText}</Button>
        </>
      }
    >
      <p className="text-sm text-ic-ink-soft">{message}</p>
    </Modal>
  );
}
