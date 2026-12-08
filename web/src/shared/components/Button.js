import { cn } from "@/shared/utils/cn";

// IrengCloud: brand fill for the primary action, borders over shadows, radius-lg controls.
const variants = {
  primary: "bg-ic-brand text-ic-on-brand hover:bg-ic-brand-hover active:bg-ic-brand-hover",
  secondary: "bg-ic-surface-2 text-ic-ink hover:bg-ic-surface-3",
  outline: "border border-ic-border-strong bg-ic-surface text-ic-ink hover:bg-ic-surface-2",
  ghost: "text-ic-ink-soft hover:bg-ic-surface-2 hover:text-ic-ink",
  danger: "bg-ic-danger text-white hover:brightness-95 dark:text-ic-bg",
  success: "bg-ic-success text-white hover:brightness-95 dark:text-ic-bg",
};

// Mobile-first hit targets: md is 44px tall below sm, 40px from sm up.
const sizes = {
  sm: "h-9 sm:h-8 px-3 text-[13px] gap-1.5 rounded-sm",
  md: "h-11 sm:h-10 px-4 text-sm gap-2 rounded-ic-control",
  lg: "h-12 px-5 text-[15px] gap-2 rounded-ic-control",
};

const iconSizes = { sm: "text-[17px]", md: "text-[19px]", lg: "text-[20px]" };

export default function Button({
  children,
  variant = "primary",
  size = "md",
  icon,
  iconRight,
  disabled = false,
  loading = false,
  fullWidth = false,
  className,
  type = "button",
  ...props
}) {
  return (
    <button
      type={type}
      className={cn(
        "inline-flex shrink-0 items-center justify-center font-semibold whitespace-nowrap",
        "transition-colors duration-150 active:scale-[0.98]",
        "disabled:opacity-50 disabled:pointer-events-none",
        variants[variant] || variants.primary,
        sizes[size] || sizes.md,
        fullWidth && "w-full shrink",
        className
      )}
      disabled={disabled || loading}
      {...props}
    >
      {loading ? (
        <span className={cn("material-symbols-outlined animate-spin", iconSizes[size])}>progress_activity</span>
      ) : icon ? (
        <span className={cn("material-symbols-outlined", iconSizes[size])}>{icon}</span>
      ) : null}
      {children}
      {iconRight && !loading && <span className={cn("material-symbols-outlined", iconSizes[size])}>{iconRight}</span>}
    </button>
  );
}

// Square icon-only button with an accessible name.
export function IconButton({ icon, label, variant = "ghost", size = "md", className, badge, ...props }) {
  const box = { sm: "size-9", md: "size-11 sm:size-10", lg: "size-12" }[size] || "size-10";
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      className={cn(
        "relative inline-flex shrink-0 items-center justify-center rounded-ic-control transition-colors active:scale-[0.96]",
        "disabled:opacity-50 disabled:pointer-events-none",
        variants[variant] || variants.ghost,
        box,
        className
      )}
      {...props}
    >
      <span className={cn("material-symbols-outlined", iconSizes[size])}>{icon}</span>
      {badge ? <span className="absolute top-2 right-2 size-2 rounded-full bg-ic-brand ring-2 ring-ic-surface" /> : null}
    </button>
  );
}
