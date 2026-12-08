import { cn } from "@/shared/utils/cn";

// Client card: surface + 1px border + radius-xl. Elevation only when asked (overlays, highlights).
const paddings = { none: "", xs: "p-3", sm: "p-4", md: "p-4 sm:p-6", lg: "p-5 sm:p-8" };

export default function Card({
  children,
  title,
  subtitle,
  icon,
  action,
  padding = "md",
  hover = false,
  elev = false,
  className,
  ...props
}) {
  return (
    <div
      className={cn(
        "bg-ic-surface border border-ic-border rounded-ic-card min-w-0",
        elev && "shadow-ic-card",
        hover && "transition-colors hover:border-ic-brand/50 cursor-pointer",
        paddings[padding] ?? paddings.md,
        className
      )}
      {...props}
    >
      {(title || action) && (
        <div className="flex items-start justify-between gap-3 mb-4">
          <div className="flex items-center gap-3 min-w-0">
            {icon && (
              <div className="grid place-items-center size-10 shrink-0 rounded-ic-control bg-ic-brand-soft text-ic-brand-text">
                <span className="material-symbols-outlined text-[20px]">{icon}</span>
              </div>
            )}
            <div className="min-w-0">
              {title && <h3 className="text-base font-bold text-ic-ink leading-tight">{title}</h3>}
              {subtitle && <p className="text-[13px] text-ic-muted mt-0.5">{subtitle}</p>}
            </div>
          </div>
          {action && <div className="shrink-0">{action}</div>}
        </div>
      )}
      {children}
    </div>
  );
}

Card.Section = function CardSection({ children, className, ...props }) {
  return (
    <div className={cn("p-4 rounded-ic-control bg-ic-surface-2 border border-ic-border", className)} {...props}>
      {children}
    </div>
  );
};

Card.Row = function CardRow({ children, className, ...props }) {
  return (
    <div className={cn("py-3 border-b border-ic-border last:border-b-0", className)} {...props}>
      {children}
    </div>
  );
};

Card.ListItem = function CardListItem({ children, actions, className, ...props }) {
  return (
    <div
      className={cn("group flex items-center justify-between gap-3 py-3 border-b border-ic-border last:border-b-0", className)}
      {...props}
    >
      <div className="flex-1 min-w-0">{children}</div>
      {/* Always visible: touch screens have no hover */}
      {actions && <div className="flex items-center gap-1 shrink-0">{actions}</div>}
    </div>
  );
};
