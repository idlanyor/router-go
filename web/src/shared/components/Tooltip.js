// Hover/focus hint. `hidden` until shown so an off-screen bubble never widens the page.
export default function Tooltip({ text, children, position = "top", color }) {
  const posClass = {
    top: "bottom-full left-1/2 -translate-x-1/2 mb-1.5",
    bottom: "top-full left-1/2 -translate-x-1/2 mt-1.5",
    left: "right-full top-1/2 -translate-y-1/2 mr-1.5",
    right: "left-full top-1/2 -translate-y-1/2 ml-1.5",
  }[position];

  return (
    <span className="relative inline-flex group/tt">
      {children}
      <span
        role="tooltip"
        className={`pointer-events-none absolute ${posClass} z-50 hidden w-max max-w-56 rounded-sm px-2.5 py-1.5 text-xs font-semibold leading-snug text-white shadow-ic-lg group-hover/tt:block group-focus-within/tt:block ${color ? "" : "bg-ic-sidebar"}`}
        style={color ? { backgroundColor: color } : undefined}
      >
        {text}
      </span>
    </span>
  );
}
