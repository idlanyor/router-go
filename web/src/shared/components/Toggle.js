import { cn } from "@/shared/utils/cn";

const sizes = {
  sm: { track: "w-9 h-5", thumb: "size-4", on: "translate-x-4" },
  md: { track: "w-11 h-6", thumb: "size-5", on: "translate-x-5" },
  lg: { track: "w-14 h-8", thumb: "size-7", on: "translate-x-6" },
};

export default function Toggle({ checked = false, onChange, label, description, disabled = false, size = "md", className }) {
  const s = sizes[size] || sizes.md;
  const toggle = () => { if (!disabled && onChange) onChange(!checked); };
  return (
    <div className={cn("flex items-center gap-3", disabled && "opacity-50", className)}>
      <button
        type="button"
        role="switch"
        aria-checked={checked}
        aria-label={typeof label === "string" ? label : undefined}
        disabled={disabled}
        onClick={toggle}
        className={cn(
          "relative inline-flex shrink-0 items-center rounded-full p-0.5 transition-colors duration-200",
          checked ? "bg-ic-brand" : "bg-ic-surface-3 ring-1 ring-inset ring-ic-border-strong",
          s.track
        )}
      >
        <span className={cn("rounded-full bg-white shadow-ic-xs transition-transform duration-200", s.thumb, checked ? s.on : "translate-x-0")} />
      </button>
      {(label || description) && (
        <button type="button" onClick={toggle} disabled={disabled} className="flex flex-col text-left min-w-0">
          {label && <span className="text-sm font-semibold text-ic-ink">{label}</span>}
          {description && <span className="text-xs text-ic-muted">{description}</span>}
        </button>
      )}
    </div>
  );
}
