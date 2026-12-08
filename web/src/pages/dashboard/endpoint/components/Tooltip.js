/** Inline help icon with a tap/hover hint */
export default function Tooltip({ text }) {
  return (
    <span className="relative group inline-flex items-center" tabIndex={0} aria-label={text}>
      <span className="material-symbols-outlined text-[16px] text-ic-muted cursor-help">help</span>
      <span role="tooltip" className="pointer-events-none absolute right-0 top-full mt-1.5 z-50 hidden w-64 max-w-[80vw] rounded-sm bg-ic-sidebar px-2.5 py-1.5 text-xs text-white shadow-ic-lg group-hover:block group-focus:block">
        {text}
      </span>
    </span>
  );
}
