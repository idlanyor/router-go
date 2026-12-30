import { Suspense } from "react";
import { CardSkeleton } from "@/shared/components/Loading";
import ProviderLimits from "../usage/components/ProviderLimits";

export default function QuotaPage() {
  return (
    <Suspense fallback={<CardSkeleton />}>
      <div className="mb-3 flex justify-end">
        <a
          href="/quota"
          target="_blank"
          rel="noreferrer"
          className="inline-flex items-center gap-1.5 text-[13px] font-semibold text-ic-brand-text hover:underline"
        >
          <span className="material-symbols-outlined text-[17px]">public</span>
          <span>Open public page</span>
        </a>
      </div>
      <ProviderLimits />
    </Suspense>
  );
}
