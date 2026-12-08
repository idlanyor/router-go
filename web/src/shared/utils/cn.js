import { clsx } from "clsx";
import { extendTailwindMerge } from "tailwind-merge";

// tailwind-merge must know the IrengCloud token names, or it cannot tell
// `text-ic-danger` (a colour) from `text-sm` (a size) and drops overrides.
const IC_COLORS = [
  "ic-bg", "ic-surface", "ic-surface-2", "ic-surface-3", "ic-ink", "ic-ink-soft", "ic-muted",
  "ic-border", "ic-border-strong", "ic-brand", "ic-brand-hover", "ic-on-brand", "ic-brand-text",
  "ic-brand-soft", "ic-accent", "ic-accent-text", "ic-success", "ic-warning", "ic-danger", "ic-info",
  "ic-sidebar", "ic-console-text",
  "bg", "bg-alt", "surface", "surface-2", "surface-3", "sidebar", "border", "border-subtle",
  "text", "text-main", "text-muted", "text-subtle", "primary", "primary-hover", "accent",
  "danger", "success", "warning", "info",
];

const twMerge = extendTailwindMerge({
  extend: {
    theme: {
      color: IC_COLORS,
      radius: ["ic-control", "ic-card", "ic-tile", "brand", "brand-lg"],
      shadow: ["ic-xs", "ic-card", "ic-lg", "ic-brand", "soft", "warm", "elevated", "elev", "focus"],
      font: ["display", "mono"],
    },
  },
});

export function cn(...classes) {
  return twMerge(clsx(classes));
}
