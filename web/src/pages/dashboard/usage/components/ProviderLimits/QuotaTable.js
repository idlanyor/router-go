import { useEffect, useMemo, useState } from "react";
import { formatResetTime, getRemainingPercentage } from "./utils";
import { cn } from "@/shared/utils/cn";

const PAGE_SIZE = 10;

/**
 * Format reset time display (Today, 12:00 PM)
 */
function formatResetTimeDisplay(resetTime) {
  if (!resetTime) return null;

  try {
    const date = new Date(resetTime);
    const now = new Date();
    const today = new Date(now.getFullYear(), now.getMonth(), now.getDate());
    const tomorrow = new Date(today);
    tomorrow.setDate(tomorrow.getDate() + 1);

    let dayStr = "";
    if (date >= today && date < tomorrow) {
      dayStr = "Today";
    } else if (date >= tomorrow && date < new Date(tomorrow.getTime() + 24 * 60 * 60 * 1000)) {
      dayStr = "Tomorrow";
    } else {
      dayStr = date.toLocaleDateString("en-US", { month: "short", day: "numeric" });
    }

    const timeStr = date.toLocaleTimeString("en-US", {
      hour: "numeric",
      minute: "2-digit",
      hour12: true,
    });

    return `${dayStr}, ${timeStr}`;
  } catch {
    return null;
  }
}

/**
 * Get color classes based on remaining percentage
 */
function getColorClasses(remainingPercentage) {
  if (remainingPercentage > 70) {
    return {
      text: "text-ic-success",
      bg: "bg-ic-success",
      bgLight: "bg-ic-success/10",
      badge: "bg-ic-success/10 text-ic-success border-ic-success/20",
      dot: "bg-ic-success",
      emoji: "🟢",
    };
  }

  if (remainingPercentage >= 30) {
    return {
      text: "text-ic-warning",
      bg: "bg-ic-warning",
      bgLight: "bg-ic-warning/10",
      badge: "bg-ic-warning/10 text-ic-warning border-ic-warning/20",
      dot: "bg-ic-warning",
      emoji: "🟡",
    };
  }

  return {
    text: "text-ic-danger",
    bg: "bg-ic-danger",
    bgLight: "bg-ic-danger/10",
    badge: "bg-ic-danger/10 text-ic-danger border-ic-danger/20",
    dot: "bg-ic-danger",
    emoji: "🔴",
  };
}

function sortQuotas(quotas, sortMode) {
  if (sortMode === "remaining-asc") {
    return [...quotas].sort((a, b) => a.remaining - b.remaining || a.name.localeCompare(b.name));
  }

  if (sortMode === "remaining-desc") {
    return [...quotas].sort((a, b) => b.remaining - a.remaining || a.name.localeCompare(b.name));
  }

  return quotas;
}

/**
 * Quota Table Component - Table-based display for quota data
 */
export default function QuotaTable({
  quotas = [],
  compact = false,
  sortMode = "default",
  showSortLabel = false,
  onHideQuota = null,
}) {
  const [page, setPage] = useState(1);

  const normalizedQuotas = useMemo(
    () => quotas.map((quota, index) => ({
      ...quota,
      index,
      remaining: getRemainingPercentage(quota),
    })),
    [quotas],
  );

  const sortedQuotas = useMemo(
    () => sortQuotas(normalizedQuotas, sortMode),
    [normalizedQuotas, sortMode],
  );

  const totalPages = Math.max(1, Math.ceil(sortedQuotas.length / PAGE_SIZE));
  const safePage = Math.min(Math.max(1, page), totalPages);

  if (!quotas || quotas.length === 0) {
    return null;
  }

  const currentPageRows = sortedQuotas.slice(
    (safePage - 1) * PAGE_SIZE,
    safePage * PAGE_SIZE,
  );
  const pageStart = sortedQuotas.length === 0 ? 0 : (safePage - 1) * PAGE_SIZE + 1;
  const pageEnd = Math.min(safePage * PAGE_SIZE, sortedQuotas.length);

  const cellPad = compact ? "py-1 px-1.5" : "py-2 px-3";
  const nameText = compact ? "text-[11px]" : "text-sm";
  const sortLabel = "Sorted by account remaining";
  const hasHideAction = typeof onHideQuota === "function";

  return (
    <div className="space-y-1.5">
      <div className="flex items-center justify-between gap-2 px-1 text-[10px] font-mono">
        <div className="text-text-muted font-semibold">
          {sortedQuotas.length} quota{sortedQuotas.length > 1 ? "s" : ""}
        </div>
        {showSortLabel && (
          <div className="rounded-sm border border-border-subtle bg-surface-2 px-2 py-0.5 text-text-muted">
            {sortLabel}
          </div>
        )}
      </div>

      <div className="space-y-1">
        {currentPageRows.map((quota) => {
          const isUnlimited = quota.unlimited === true;
          const colors = getColorClasses(quota.remaining);
          const countdown = formatResetTime(quota.resetAt);
          const resetDisplay = formatResetTimeDisplay(quota.resetAt);
          const recurring = quota.recurring !== false;
          const countdownLabel = recurring ? `in ${countdown}` : `expires ${countdown}`;

          return (
            <div
              key={`${quota.name}-${quota.index}`}
              className={cn(
                "group/row flex items-center gap-2.5 rounded-ic-card transition-all",
                "border border-transparent hover:border-border-subtle hover:bg-surface-2/70",
                compact ? "px-2 py-1.5" : "px-2.5 py-2"
              )}
            >
              {/* Name & Status Dot */}
              <div className="flex w-36 min-w-0 items-center gap-2">
                <span className={cn("size-2 rounded-full shrink-0 shadow-xs", colors.dot)} />
                <span className="text-xs font-semibold text-text-main truncate" title={quota.name}>
                  {quota.name}
                </span>
              </div>

              {/* Progress + Used / Total */}
              <div className="min-w-0 flex-1 space-y-1">
                {!isUnlimited && (
                  <div className="h-2 rounded-full overflow-hidden border border-border-subtle bg-surface-2">
                    <div
                      className={cn("h-full transition-all duration-300 rounded-full", colors.bg)}
                      style={{ width: `${Math.min(quota.remaining, 100)}%` }}
                    />
                  </div>
                )}

                <div className="flex items-center justify-between gap-1 text-[10px] font-mono">
                  <span
                    className="text-text-muted truncate font-medium"
                    title={
                      isUnlimited
                        ? `${quota.used.toLocaleString()} used · Unlimited`
                        : `${quota.used.toLocaleString()} / ${quota.total > 0 ? quota.total.toLocaleString() : "∞"}`
                    }
                  >
                    {isUnlimited
                      ? `${quota.used.toLocaleString()} used`
                      : `${quota.used.toLocaleString()} / ${quota.total > 0 ? quota.total.toLocaleString() : "∞"}`}
                  </span>
                  <span
                    className={cn(
                      "px-1.5 py-0.2 rounded font-bold border",
                      isUnlimited
                        ? "bg-ic-success/10 text-ic-success border-ic-success/20"
                        : colors.badge
                    )}
                  >
                    {isUnlimited ? "Unlimited" : `${quota.remaining}%`}
                  </span>
                </div>
              </div>

              {/* Reset Time Countdown */}
              <div className="min-w-0 shrink">
                {countdown !== "-" || resetDisplay ? (
                  <div
                    className="text-[10px] font-mono font-medium text-text-muted truncate px-1.5 py-0.5 rounded-sm bg-surface-2 border border-border-subtle"
                    title={resetDisplay || ""}
                  >
                    {countdown !== "-" ? countdownLabel : resetDisplay}
                  </div>
                ) : (
                  <div className="text-[10px] text-text-muted/60 italic font-mono">N/A</div>
                )}
              </div>

              {/* Hide Action */}
              {hasHideAction && (
                <button
                  type="button"
                  onClick={() => onHideQuota(quota)}
                  className="opacity-0 group-hover/row:opacity-100 inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-ic-control text-text-muted transition-all hover:bg-surface-3 hover:text-text-main cursor-pointer"
                  title="Hide this quota row"
                  aria-label={`Hide quota ${quota.name}`}
                >
                  <span className="material-symbols-outlined text-[15px]">
                    visibility_off
                  </span>
                </button>
              )}
            </div>
          );
        })}
      </div>

      {totalPages > 1 && (
        <div className="rounded-ic-card border border-border-subtle bg-surface-2/40 p-2">
          <div className="flex items-center justify-between gap-2 text-[10px] font-mono text-text-muted">
            <span>
              Showing {pageStart}-{pageEnd} of {sortedQuotas.length}
            </span>
            <div className="flex items-center gap-1">
              <span className="mr-1">
                {safePage} / {totalPages}
              </span>
              <button
                type="button"
                onClick={() => setPage((currentPage) => Math.max(1, currentPage - 1))}
                disabled={safePage <= 1}
                className="flex h-5 w-5 items-center justify-center rounded border border-border-subtle bg-surface text-text-main hover:bg-surface-3 disabled:opacity-40 cursor-pointer"
                title="Previous page"
              >
                <span className="material-symbols-outlined text-[13px]">chevron_left</span>
              </button>
              <button
                type="button"
                onClick={() => setPage((currentPage) => Math.min(totalPages, currentPage + 1))}
                disabled={safePage >= totalPages}
                className="flex h-5 w-5 items-center justify-center rounded border border-border-subtle bg-surface text-text-main hover:bg-surface-3 disabled:opacity-40 cursor-pointer"
                title="Next page"
              >
                <span className="material-symbols-outlined text-[13px]">chevron_right</span>
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
