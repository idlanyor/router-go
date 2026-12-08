import { cn } from "@/shared/utils/cn";

// IrengCloud mark on its dark tile. The artwork has white parts, so it always sits
// on #0B0F19, in light and dark themes alike.
export default function BrandMark({ className, markClassName }) {
  return (
    <span className={cn("grid place-items-center rounded-ic-control bg-[#0B0F19] ring-1 ring-white/10", className)}>
      <img src="/brand/irengcloud-mark.svg" alt="" aria-hidden="true" className={cn("w-[72%] h-auto", markClassName)} draggable="false" />
    </span>
  );
}
