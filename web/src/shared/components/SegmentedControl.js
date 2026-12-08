import { cn } from "@/shared/utils/cn";

// Scrolls horizontally on narrow screens instead of wrapping.
export default function SegmentedControl({ options = [], value, onChange, size = "md", className }) {
  const sizes = { sm: "h-8 text-xs px-3", md: "h-9 text-[13px] px-3.5", lg: "h-11 text-sm px-4" };
  return (
    <div role="tablist" className={cn("inline-flex max-w-full items-center gap-1 p-1 rounded-ic-control bg-ic-surface-2 border border-ic-border overflow-x-auto no-scrollbar", className)}>
      {options.map((option) => {
        const active = value === option.value;
        return (
          <button
            key={option.value}
            type="button"
            role="tab"
            aria-selected={active}
            onClick={() => onChange(option.value)}
            className={cn(
              "shrink-0 inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-sm font-bold transition-colors",
              sizes[size] || sizes.md,
              active ? "bg-ic-surface text-ic-brand-text shadow-ic-xs ring-1 ring-ic-border" : "text-ic-muted hover:text-ic-ink"
            )}
          >
            {option.icon && <span className="material-symbols-outlined text-[17px]">{option.icon}</span>}
            {option.label}
          </button>
        );
      })}
    </div>
  );
}
