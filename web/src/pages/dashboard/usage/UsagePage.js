import { useNavigate, useSearchParams } from "react-router-dom";
import { Suspense } from "react";
import { UsageStats, RequestLogger, CardSkeleton, SegmentedControl } from "@/shared/components";
import RequestDetailsTab from "./components/RequestDetailsTab";

export const PERIODS = [
  { value: "today", label: "Today" },
  { value: "24h", label: "24h" },
  { value: "7d", label: "7 days" },
  { value: "30d", label: "30 days" },
  { value: "60d", label: "60 days" },
  { value: "90d", label: "90 days" },
  { value: "180d", label: "6 months" },
  { value: "1y", label: "1 year" },
  { value: "all", label: "All time" },
];

export default function UsagePage() {
  return (
    <Suspense fallback={<CardSkeleton />}>
      <UsageContent />
    </Suspense>
  );
}

function UsageContent() {
  const [searchParams] = useSearchParams();
  const navigate = useNavigate();

  const period = searchParams.get("period") || "today";

  const tabFromUrl = searchParams.get("tab");
  const activeTab =
    tabFromUrl && ["overview", "logs", "details"].includes(tabFromUrl)
      ? tabFromUrl
      : "overview";

  const handleTabChange = (value) => {
    if (value === activeTab) return;
    const params = new URLSearchParams(searchParams);
    params.set("tab", value);
    navigate(`/dashboard/usage?${params.toString()}`, { replace: true });
  };

  const handlePeriodChange = (newPeriod) => {
    if (newPeriod === period) return;
    const params = new URLSearchParams(searchParams);
    params.set("period", newPeriod);
    navigate(`/dashboard/usage?${params.toString()}`, { replace: true });
  };

  return (
    <div className="flex min-w-0 flex-col gap-4 lg:gap-6">
      <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        <SegmentedControl
          options={[
            { value: "overview", label: "Overview", icon: "insights" },
            { value: "details", label: "Request log", icon: "receipt_long" },
          ]}
          value={activeTab}
          onChange={handleTabChange}
          className="w-full lg:w-auto [&>button]:flex-1"
        />
        {activeTab === "overview" && (
          <div role="radiogroup" aria-label="Period" className="-mx-4 px-4 lg:mx-0 lg:px-0 flex gap-2 overflow-x-auto no-scrollbar">
            {PERIODS.map((p) => (
              <button
                key={p.value}
                type="button"
                role="radio"
                aria-checked={period === p.value}
                onClick={() => handlePeriodChange(p.value)}
                className={`shrink-0 h-9 px-3.5 rounded-sm border text-[13px] font-bold transition-colors ${period === p.value ? "border-ic-brand bg-ic-brand text-white" : "border-ic-border-strong bg-ic-surface text-ic-ink-soft hover:bg-ic-surface-2"}`}
              >
                {p.label}
              </button>
            ))}
          </div>
        )}
      </div>

      {activeTab === "overview" && (
        <Suspense fallback={<CardSkeleton />}>
          <UsageStats
            period={period}
            setPeriod={handlePeriodChange}
            hidePeriodSelector
          />
        </Suspense>
      )}
      {activeTab === "logs" && <RequestLogger />}
      {activeTab === "details" && <RequestDetailsTab />}
    </div>
  );
}
