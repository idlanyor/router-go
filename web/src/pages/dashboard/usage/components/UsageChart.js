import { useState, useEffect, useCallback, useMemo } from "react";
import PropTypes from "prop-types";
import {
  AreaChart,
  Area,
  XAxis,
  YAxis,
  CartesianGrid,
  Tooltip,
  ResponsiveContainer,
} from "recharts";
import { cn } from "@/shared/utils/cn";

const fmtTokens = (n) => {
  if (n >= 1000000) return `${(n / 1000000).toFixed(1)}M`;
  if (n >= 1000) return `${(n / 1000).toFixed(1)}K`;
  return String(n || 0);
};

const fmtCost = (n) => `$${(n || 0).toFixed(4)}`;

export default function UsageChart({ period = "7d" }) {
  const [data, setData] = useState([]);
  const [loading, setLoading] = useState(true);
  const [viewMode, setViewMode] = useState("tokens");

  const fetchData = useCallback(async () => {
    setLoading(true);
    try {
      const res = await fetch(`/api/usage/chart?period=${period}`);
      if (res.ok) {
        const json = await res.json();
        setData(Array.isArray(json) ? json : []);
      }
    } catch (e) {
      console.error("Failed to fetch chart data:", e);
    } finally {
      setLoading(false);
    }
  }, [period]);

  useEffect(() => {
    fetchData();
  }, [fetchData]);

  const hasData = data.some((d) => (d.tokens || 0) > 0 || (d.cost || 0) > 0);

  const totalPeriodMetric = useMemo(() => {
    if (!data || !data.length) return 0;
    return data.reduce(
      (acc, curr) =>
        acc + (viewMode === "tokens" ? curr.tokens || 0 : curr.cost || 0),
      0
    );
  }, [data, viewMode]);

  return (
    <div
      className={cn(
        "flex min-w-0 flex-col gap-4 p-4 sm:p-5 rounded-ic-card transition-all",
        "border border-ic-border",
        "bg-surface",
        ""
      )}
    >
      {/* Header Bar */}
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex items-center gap-3">
          <div className="flex items-center justify-center size-8 rounded-ic-control bg-primary/10 text-primary border border-primary/20">
            <span className="material-symbols-outlined text-[18px]">
              show_chart
            </span>
          </div>
          <div>
            <h3 className="text-sm font-bold text-text-main tracking-tight">
              Usage Telemetry Timeline
            </h3>
            <p className="text-xs text-text-muted font-mono">
              Total in period:{" "}
              <span className="font-bold text-primary">
                {viewMode === "tokens"
                  ? `${fmtTokens(totalPeriodMetric)} Tokens`
                  : fmtCost(totalPeriodMetric)}
              </span>
            </p>
          </div>
        </div>

        {/* View Mode Toggle */}
        <div className="flex items-center gap-1 p-1 rounded-ic-control bg-surface-2 border border-border-subtle self-start sm:self-auto">
          <button
            type="button"
            onClick={() => setViewMode("tokens")}
            className={cn(
              "px-3 py-1 text-xs font-bold rounded-ic-control transition-all cursor-pointer",
              " ",
              viewMode === "tokens"
                ? "bg-primary text-white shadow-xs border border-primary/40"
                : "text-text-muted hover:text-text-main"
            )}
          >
            Tokens
          </button>
          <button
            type="button"
            onClick={() => setViewMode("cost")}
            className={cn(
              "px-3 py-1 text-xs font-bold rounded-ic-control transition-all cursor-pointer",
              " ",
              viewMode === "cost"
                ? "bg-primary text-white shadow-xs border border-primary/40"
                : "text-text-muted hover:text-text-main"
            )}
          >
            Est. Cost
          </button>
        </div>
      </div>

      {/* Chart Canvas */}
      {loading ? (
        <div className="h-56 flex flex-col items-center justify-center gap-2 text-text-muted text-xs">
          <span className="material-symbols-outlined text-[24px] animate-spin">
            progress_activity
          </span>
          <span>Loading telemetry...</span>
        </div>
      ) : !hasData ? (
        <div className="h-56 flex flex-col items-center justify-center gap-2 text-text-muted text-xs bg-surface-2/40 rounded-ic-card border border-dashed border-border-subtle">
          <span className="material-symbols-outlined text-[28px] opacity-40">
            bar_chart
          </span>
          <span>No requests recorded for this period ({period})</span>
        </div>
      ) : (
        <div className="w-full h-64 pt-2">
          <ResponsiveContainer width="100%" height="100%">
            <AreaChart
              data={data}
              margin={{ top: 10, right: 12, left: -10, bottom: 0 }}
            >
              <defs>
                <linearGradient id="primaryAreaGrad" x1="0" y1="0" x2="0" y2="1">
                  <stop
                    offset="5%"
                    stopColor="var(--color-primary, #64e6be)"
                    stopOpacity={0.35}
                  />
                  <stop
                    offset="95%"
                    stopColor="var(--color-primary, #64e6be)"
                    stopOpacity={0.0}
                  />
                </linearGradient>
              </defs>
              <CartesianGrid
                strokeDasharray="3 3"
                stroke="var(--color-border-subtle, #2b5264)"
                strokeOpacity={0.25}
                vertical={false}
              />
              <XAxis
                dataKey="label"
                tick={{
                  fontSize: 10,
                  fill: "var(--color-text-muted, #8faab3)",
                  fontFamily: "monospace",
                }}
                tickLine={false}
                axisLine={{
                  stroke: "var(--color-border-subtle, #2b5264)",
                  strokeOpacity: 0.4,
                }}
                interval="preserveStartEnd"
              />
              <YAxis
                tick={{
                  fontSize: 10,
                  fill: "var(--color-text-muted, #8faab3)",
                  fontFamily: "monospace",
                }}
                tickLine={false}
                axisLine={false}
                tickFormatter={viewMode === "tokens" ? fmtTokens : fmtCost}
                width={55}
              />
              <Tooltip
                content={({ active, payload, label }) => {
                  if (!active || !payload || !payload.length) return null;
                  const item = payload[0];
                  return (
                    <div className="rounded-ic-card border-2 border-ic-border bg-surface p-2.5  text-xs font-mono">
                      <p className="text-text-muted text-[10px] uppercase font-bold mb-1">
                        {label}
                      </p>
                      <p className="text-text-main font-bold text-sm flex items-center gap-1.5">
                        <span className="size-2 rounded-full bg-primary inline-block" />
                        {viewMode === "tokens"
                          ? `${fmtTokens(item.value)} Tokens`
                          : fmtCost(item.value)}
                      </p>
                    </div>
                  );
                }}
              />
              <Area
                type="monotone"
                dataKey={viewMode === "tokens" ? "tokens" : "cost"}
                stroke="var(--color-primary, #64e6be)"
                strokeWidth={2.5}
                fill="url(#primaryAreaGrad)"
                dot={false}
                activeDot={{
                  r: 5,
                  stroke: "var(--color-border, #17384a)",
                  strokeWidth: 2,
                  fill: "var(--color-primary, #64e6be)",
                }}
              />
            </AreaChart>
          </ResponsiveContainer>
        </div>
      )}
    </div>
  );
}

UsageChart.propTypes = {
  period: PropTypes.string,
};
