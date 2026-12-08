import { cn } from "@/shared/utils/cn";
import { fieldClass, FieldLabel, FieldMessage } from "./Input";

export default function Select({
  label,
  options = [],
  value,
  onChange,
  placeholder = "Select an option",
  error,
  hint,
  disabled = false,
  required = false,
  className,
  selectClassName,
  id,
  ...props
}) {
  return (
    <div className={cn("flex flex-col gap-1.5 min-w-0", className)}>
      {label && <FieldLabel required={required} htmlFor={id}>{label}</FieldLabel>}
      <div className="relative">
        <select
          id={id}
          value={value}
          onChange={onChange}
          disabled={disabled}
          aria-invalid={error ? true : undefined}
          className={cn(fieldClass, "appearance-none pr-10", error && "border-ic-danger", selectClassName)}
          {...props}
        >
          <option value="" disabled>{placeholder}</option>
          {options.map((option) => (
            <option key={option.value} value={option.value}>{option.label}</option>
          ))}
        </select>
        <span className="material-symbols-outlined absolute right-3 top-1/2 -translate-y-1/2 text-[20px] text-ic-muted pointer-events-none">
          expand_more
        </span>
      </div>
      <FieldMessage error={error} hint={hint} />
    </div>
  );
}
