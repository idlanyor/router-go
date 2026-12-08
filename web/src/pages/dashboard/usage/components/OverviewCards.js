import PropTypes from "prop-types";
import { cn } from "@/shared/utils/cn";

const fmt = (n) => new Intl.NumberFormat().format(n || 0);
const fmtCost = (n) => `$${(n || 0).toFixed(2)}`;

export default function OverviewCards({ stats = {} }) {
  const totalRequests = stats?.totalRequests || 0;
  const promptTokens = stats?.totalPromptTokens || 0;
  const cachedTokens = stats?.totalCachedTokens || 0;
  const completionTokens = stats?.totalCompletionTokens || 0;
  const totalCost = stats?.totalCost || 0;

  const totalInputScope = promptTokens + cachedTokens;
  const cacheRatio =
    totalInputScope > 0
      ? ((cachedTokens / totalInputScope) * 100).toFixed(1)
      : "0.0";

  const cards = [
    {
      id: "requests_cache",
      title: "Requests",
      value: fmt(totalRequests),
      icon: "swap_vert",
      subtext: `${fmt(cachedTokens)} cached`,
      badge: `${cacheRatio}% Saved`,
      badgeColor: "bg-ic-info/10 text-ic-info border-ic-info/20",
      valueColor: "text-ic-ink",
      cacheDetail: {
        tokens: cachedTokens,
        ratio: cacheRatio,
      },
    },
    {
      id: "input",
      title: "Input tokens",
      value: fmt(promptTokens),
      icon: "arrow_downward",
      subtext: "Prompt tokens sent",
      badge: "Prompt",
      badgeColor: "bg-ic-brand-soft text-ic-brand-text border-transparent",
      valueColor: "text-ic-ink",
    },
    {
      id: "output",
      title: "Output tokens",
      value: fmt(completionTokens),
      icon: "arrow_upward",
      subtext: "Generated completions",
      badge: "Completions",
      badgeColor: "bg-ic-success/10 text-ic-success border-ic-success/20",
      valueColor: "text-ic-ink",
    },
    {
      id: "cost",
      title: "Est. cost",
      value: `~${fmtCost(totalCost)}`,
      icon: "payments",
      subtext: "Estimated token rate",
      badge: "USD",
      badgeColor: "bg-ic-warning/10 text-ic-warning border-ic-warning/20",
      valueColor: "text-ic-ink",
    },
  ];

  return (
    <div className="grid min-w-0 grid-cols-2 gap-2.5 sm:gap-3 lg:grid-cols-4 lg:gap-4">
      {cards.map((card) => (
        <div key={card.id} className="flex min-w-0 flex-col gap-3 rounded-ic-card border border-ic-border bg-ic-surface p-3.5 sm:p-5">
          <div className="flex items-center gap-2">
            <span className={cn("grid place-items-center size-8 shrink-0 rounded-sm border", card.badgeColor)}>
              <span className="material-symbols-outlined text-[18px]">{card.icon}</span>
            </span>
            <span className="truncate text-xs font-bold text-ic-muted">{card.title}</span>
          </div>
          <div className="min-w-0">
            <p className={cn("truncate font-display text-[22px] sm:text-3xl font-bold leading-tight", card.valueColor)}>{card.value}</p>
            {card.cacheDetail ? (
              <p className="mt-1 flex items-center gap-1 truncate text-xs text-ic-accent-text">
                <span className="material-symbols-outlined text-[14px]">bolt</span>
                {fmt(card.cacheDetail.tokens)} cached
              </p>
            ) : (
              <p className="mt-1 truncate text-xs text-ic-muted">{card.subtext}</p>
            )}
          </div>
        </div>
      ))}
    </div>
  );
}

OverviewCards.propTypes = {
  stats: PropTypes.object,
};
