import { cn } from "@/shared/utils/cn";

// Status is a word plus colour, never colour alone: always pass a label.
const variants = {
  default: "bg-ic-surface-2 text-ic-ink-soft border-ic-border",
  primary: "bg-ic-brand-soft text-ic-brand-text border-transparent",
  success: "bg-ic-success/10 text-ic-success border-ic-success/25",
  warning: "bg-ic-warning/10 text-ic-warning border-ic-warning/25",
  error: "bg-ic-danger/10 text-ic-danger border-ic-danger/25",
  danger: "bg-ic-danger/10 text-ic-danger border-ic-danger/25",
  info: "bg-ic-info/10 text-ic-info border-ic-info/25",
};
const dots = {
  default: "bg-ic-muted", primary: "bg-ic-brand", success: "bg-ic-success", warning: "bg-ic-warning",
  error: "bg-ic-danger", danger: "bg-ic-danger", info: "bg-ic-info",
};
const sizes = {
  sm: "h-5 px-2 text-[11px] gap-1",
  md: "h-6 px-2.5 text-xs gap-1.5",
  lg: "h-7 px-3 text-[13px] gap-1.5",
};

export default function Badge({ children, variant = "default", size = "md", dot = false, icon, className }) {
  return (
    <span
      className={cn(
        "inline-flex items-center shrink-0 whitespace-nowrap font-bold rounded-sm border",
        variants[variant] || variants.default,
        sizes[size] || sizes.md,
        className
      )}
    >
      {dot && <span className={cn("size-1.5 rounded-full", dots[variant] || dots.default)} />}
      {icon && <span className="material-symbols-outlined text-[14px]">{icon}</span>}
      {children}
    </span>
  );
}
