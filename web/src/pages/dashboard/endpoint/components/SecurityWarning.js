/** Security warning banner with optional action link */
export default function SecurityWarning({ message, action }) {
  return (
    <div className="flex items-start gap-2.5 rounded-ic-control border border-ic-warning/30 bg-ic-warning/10 px-3 py-2.5">
      <span className="material-symbols-outlined text-[18px] text-ic-warning shrink-0">warning</span>
      <p className="text-[13px] text-ic-ink flex-1">{message}</p>
      {action && (
        <a
          href={action.href}
          className="text-[13px] font-bold text-ic-brand-text underline shrink-0"
          onClick={action.href.startsWith("#") ? (e) => {
            e.preventDefault();
            document.getElementById(action.href.slice(1))?.scrollIntoView({ behavior: "smooth" });
          } : undefined}
        >
          {action.label}
        </a>
      )}
    </div>
  );
}
