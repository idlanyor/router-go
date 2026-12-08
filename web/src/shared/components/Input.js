import { cn } from "@/shared/utils/cn";

export const fieldClass = cn(
  "w-full min-h-11 sm:min-h-10 px-3.5 text-base sm:text-sm text-ic-ink bg-ic-surface",
  "rounded-ic-control border border-ic-border-strong",
  "placeholder:text-ic-muted",
  "transition-colors focus:outline-none focus:border-ic-brand focus:ring-2 focus:ring-ic-brand/25",
  "disabled:opacity-60 disabled:bg-ic-surface-2 disabled:cursor-not-allowed"
);

export function FieldLabel({ children, required, htmlFor }) {
  return (
    <label htmlFor={htmlFor} className="text-[13px] font-semibold text-ic-ink-soft">
      {children}
      {required && <span className="text-ic-danger ml-0.5">*</span>}
    </label>
  );
}

export function FieldMessage({ error, hint }) {
  if (error) {
    return (
      <p className="text-xs font-semibold text-ic-danger flex items-center gap-1">
        <span className="material-symbols-outlined text-[15px]">error</span>
        {error}
      </p>
    );
  }
  return hint ? <p className="text-xs text-ic-muted">{hint}</p> : null;
}

export default function Input({
  label,
  type = "text",
  placeholder,
  value,
  onChange,
  error,
  hint,
  icon,
  disabled = false,
  required = false,
  className,
  inputClassName,
  id,
  ...props
}) {
  return (
    <div className={cn("flex flex-col gap-1.5 min-w-0", className)}>
      {label && <FieldLabel required={required} htmlFor={id}>{label}</FieldLabel>}
      <div className="relative">
        {icon && (
          <span className="material-symbols-outlined absolute left-3 top-1/2 -translate-y-1/2 text-[20px] text-ic-muted pointer-events-none">
            {icon}
          </span>
        )}
        <input
          id={id}
          type={type}
          placeholder={placeholder}
          value={value}
          onChange={onChange}
          disabled={disabled}
          aria-invalid={error ? true : undefined}
          className={cn(fieldClass, icon && "pl-10", error && "border-ic-danger focus:border-ic-danger focus:ring-ic-danger/25", inputClassName)}
          {...props}
        />
      </div>
      <FieldMessage error={error} hint={hint} />
    </div>
  );
}
