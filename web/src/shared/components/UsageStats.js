import { useNavigate, useSearchParams } from "react-router-dom";
import { useState, useEffect, useMemo, useCallback, useRef } from "react";
import { FREE_PROVIDERS, AI_PROVIDERS } from "@/shared/constants/providers";

// Keep providers without serviceKinds (default LLM) or with "llm" in serviceKinds
function isLLMProvider(id) {
  const p = AI_PROVIDERS[id];
  if (!p?.serviceKinds) return true;
  return p.serviceKinds.includes("llm");
}
import SegmentedControl from "./SegmentedControl";
import Badge from "./Badge";
import Card from "./Card";
import { cn } from "@/shared/utils/cn";
import OverviewCards from "@/pages/dashboard/usage/components/OverviewCards";
import UsageTable, { fmt, fmtTime } from "@/pages/dashboard/usage/components/UsageTable";
import RequestTelemetryInspector from "@/pages/dashboard/usage/components/RequestTelemetryInspector";
import UsageChart from "@/pages/dashboard/usage/components/UsageChart";

function timeAgo(timestamp) {
  const diff = Math.floor((Date.now() - new Date(timestamp)) / 1000);
  if (diff < 60) return `${diff}s ago`;
  if (diff < 3600) return `${Math.floor(diff / 60)}m ago`;
  if (diff < 86400) return `${Math.floor(diff / 3600)}h ago`;
  return `${Math.floor(diff / 86400)}d ago`;
}

// Auto-update time display every second without re-rendering parent
function TimeAgo({ timestamp }) {
  const [, setTick] = useState(0);
  
  useEffect(() => {
    const timer = setInterval(() => setTick(t => t + 1), 1000);
    return () => clearInterval(timer);
  }, []);
  
  return <>{timeAgo(timestamp)}</>;
}

function RecentRequests({ requests = [] }) {
  return (
    <div
      className={cn(
        "flex min-w-0 flex-col overflow-hidden rounded-ic-card transition-all",
        "border border-ic-border",
        "bg-surface "
      )}
      style={{ height: 480 }}
    >
      {/* Telemetry Feed Header */}
      <div className="flex items-center justify-between px-4 py-3 border-b border-ic-border bg-surface-2/40 shrink-0">
        <div className="flex items-center gap-2">
          <span className="size-2 rounded-full bg-ic-success animate-pulse" />
          <span className="text-xs font-bold text-text-main">
            Live Request Stream
          </span>
        </div>
        <span className="text-[10px] font-mono font-bold px-1.5 py-0.5 rounded bg-surface border border-border-subtle text-text-muted">
          {requests.length} logged
        </span>
      </div>

      {!requests.length ? (
        <div className="flex-1 flex flex-col items-center justify-center gap-2 text-text-muted text-xs p-6 text-center">
          <span className="material-symbols-outlined text-[24px] opacity-40">
            inbox
          </span>
          <span>Waiting for proxy requests to stream in...</span>
        </div>
      ) : (
        <div className="flex-1 overflow-y-auto custom-scrollbar divide-y divide-border/40">
          {requests.map((r, i) => {
            const ok = !r.status || r.status === "ok" || r.status === "success";
            return (
              <div
                key={i}
                className="flex items-center justify-between gap-3 px-4 py-2.5 hover:bg-surface-2/60 transition-colors text-xs"
              >
                <div className="flex items-center gap-2.5 min-w-0 flex-1">
                  <span
                    className={cn(
                      "size-2 shrink-0 rounded-full",
                      ok ? "bg-ic-success" : "bg-ic-danger"
                    )}
                  />
                  <div className="flex flex-col min-w-0">
                    <span
                      className="font-mono font-bold text-text-main truncate text-[12px]"
                      title={r.model}
                    >
                      {r.model}
                    </span>
                    <span className="text-[10px] text-text-muted truncate">
                      {r.provider || "provider"}
                    </span>
                  </div>
                </div>

                <div className="flex flex-col items-end shrink-0 gap-0.5 font-mono">
                  <div className="text-[11px] font-bold">
                    <span className="text-primary">{fmt(r.promptTokens)}↑</span>{" "}
                    <span className="text-ic-success">
                      {fmt(r.completionTokens)}↓
                    </span>
                  </div>
                  <span className="text-[10px] text-text-muted">
                    <TimeAgo timestamp={r.timestamp} />
                  </span>
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}

function sortData(dataMap, pendingMap = {}, sortBy, sortOrder) {
  return Object.entries(dataMap || {})
    .map(([key, data]) => {
      const totalTokens = (data.promptTokens || 0) + (data.completionTokens || 0);
      const totalCost = data.cost || 0;
      // ponytail: cost split is a token-share allocation of the (rate-accurate)
      // server total, not a per-rate recompute. cached is a subset of prompt, so
      // peel it out of the input share. Upgrade to a stored per-component cost
      // breakdown if exact cached-rate cost display is needed.
      const cachedTokens = data.cachedTokens || 0;
      const nonCachedInput = Math.max(0, (data.promptTokens || 0) - cachedTokens);
      const inputCost = totalTokens > 0 ? nonCachedInput * (totalCost / totalTokens) : 0;
      const cachedCost = totalTokens > 0 ? cachedTokens * (totalCost / totalTokens) : 0;
      const outputCost = totalTokens > 0 ? (data.completionTokens || 0) * (totalCost / totalTokens) : 0;
      return { ...data, key, totalTokens, totalCost, inputCost, cachedCost, outputCost, pending: pendingMap[key] || 0 };
    })
    .sort((a, b) => {
      let valA = a[sortBy];
      let valB = b[sortBy];
      if (typeof valA === "string") valA = valA.toLowerCase();
      if (typeof valB === "string") valB = valB.toLowerCase();
      if (valA < valB) return sortOrder === "asc" ? -1 : 1;
      if (valA > valB) return sortOrder === "asc" ? 1 : -1;
      return 0;
    });
}

function getGroupKey(item, keyField) {
  switch (keyField) {
    case "rawModel": return item.rawModel || "Unknown Model";
    case "accountName": return item.accountName || `Account ${item.connectionId?.slice(0, 8)}...` || "Unknown Account";
    case "keyName": return item.keyName || "Unknown Key";
    case "endpoint": return item.endpoint || "Unknown Endpoint";
    case "clientIp": return item.clientIp || "Unknown";
    default: return item[keyField] || "Unknown";
  }
}

function groupDataByKey(data, keyField) {
  if (!Array.isArray(data)) return [];
  const groups = {};
  data.forEach((item) => {
    const gk = getGroupKey(item, keyField);
    if (!groups[gk]) {
      groups[gk] = {
        groupKey: gk,
        summary: { requests: 0, promptTokens: 0, completionTokens: 0, cachedTokens: 0, totalTokens: 0, cost: 0, inputCost: 0, cachedCost: 0, outputCost: 0, lastUsed: null, pending: 0 },
        items: [],
      };
    }
    const s = groups[gk].summary;
    s.requests += item.requests || 0;
    s.promptTokens += item.promptTokens || 0;
    s.completionTokens += item.completionTokens || 0;
    s.cachedTokens += item.cachedTokens || 0;
    s.totalTokens += item.totalTokens || 0;
    s.cost += item.cost || 0;
    s.inputCost += item.inputCost || 0;
    s.cachedCost += item.cachedCost || 0;
    s.outputCost += item.outputCost || 0;
    s.pending += item.pending || 0;
    if (item.lastUsed && (!s.lastUsed || new Date(item.lastUsed) > new Date(s.lastUsed))) {
      s.lastUsed = item.lastUsed;
    }
    groups[gk].items.push(item);
  });
  return Object.values(groups);
}

const MODEL_COLUMNS = [
  { field: "rawModel", label: "Model" },
  { field: "provider", label: "Provider" },
  { field: "requests", label: "Requests", align: "right" },
  { field: "lastUsed", label: "Last Used", align: "right" },
];

const ACCOUNT_COLUMNS = [
  { field: "rawModel", label: "Model" },
  { field: "provider", label: "Provider" },
  { field: "accountName", label: "Account" },
  { field: "requests", label: "Requests", align: "right" },
  { field: "lastUsed", label: "Last Used", align: "right" },
];

const API_KEY_COLUMNS = [
  { field: "keyName", label: "API Key Name" },
  { field: "rawModel", label: "Model" },
  { field: "provider", label: "Provider" },
  { field: "requests", label: "Requests", align: "right" },
  { field: "lastUsed", label: "Last Used", align: "right" },
];

const CLIENT_IP_COLUMNS = [
  { field: "clientIp", label: "Source IP" },
  { field: "rawModel", label: "Model" },
  { field: "provider", label: "Provider" },
  { field: "requests", label: "Requests", align: "right" },
  { field: "lastUsed", label: "Last Used", align: "right" },
];

const ENDPOINT_COLUMNS = [
  { field: "endpoint", label: "Endpoint" },
  { field: "rawModel", label: "Model" },
  { field: "provider", label: "Provider" },
  { field: "requests", label: "Requests", align: "right" },
  { field: "lastUsed", label: "Last Used", align: "right" },
];

const TABLE_OPTIONS = [
  { value: "model", label: "By Model" },
  { value: "account", label: "By Account" },
  { value: "apiKey", label: "By API Key" },
  { value: "endpoint", label: "By Endpoint" },
  { value: "clientIp", label: "By Source IP" },
];

const PERIODS = [
  { value: "today", label: "Today (Hourly)" },
  { value: "24h", label: "Last 24 Hours" },
  { value: "7d", label: "Last 7 Days" },
  { value: "30d", label: "Last 30 Days" },
  { value: "60d", label: "Last 60 Days" },
  { value: "90d", label: "Last 90 Days" },
  { value: "180d", label: "Last 180 Days" },
  { value: "1y", label: "Last 1 Year" },
  { value: "all", label: "All Time" },
];

export default function UsageStats({ period: periodProp, setPeriod: setPeriodProp, hidePeriodSelector = false } = {}) {
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();

  const sortBy = searchParams.get("sortBy") || "rawModel";
  const sortOrder = searchParams.get("sortOrder") || "asc";

  const [historicalStats, setHistoricalStats] = useState(null);
  const [realtimeStats, setRealtimeStats] = useState({
    activeRequests: [],
    recentRequests: [],
    errorProvider: "",
    pending: {},
  });
  const [loading, setLoading] = useState(true);
  const [fetching, setFetching] = useState(false);
  const [providers, setProviders] = useState([]);
  const [periodLocal, setPeriodLocal] = useState("today");
  const isInitialLoad = useRef(true);
  const hasLoadedStats = useRef(false);
  const period = periodProp ?? periodLocal;
  const setPeriod = setPeriodProp ?? setPeriodLocal;

  // Synced from URL search params
  const tableView = searchParams.get("view") || "model";
  const viewMode = searchParams.get("metric") || "costs";

  const setTableView = useCallback(
    (newView) => {
      const params = new URLSearchParams(searchParams.toString());
      params.set("view", newView);
      navigate(`?${params.toString()}`, { replace: true });
    },
    [searchParams, navigate]
  );

  const setViewMode = useCallback(
    (newMode) => {
      const params = new URLSearchParams(searchParams.toString());
      params.set("metric", newMode);
      navigate(`?${params.toString()}`, { replace: true });
    },
    [searchParams, navigate]
  );

  // Fetch connected providers once, deduplicate by provider type
  // Always include noAuth free providers (e.g. opencode) regardless of connections
  useEffect(() => {
    Promise.all([
      fetch("/api/providers").then((r) => (r.ok ? r.json() : null)),
      fetch("/api/provider-nodes").then((r) => (r.ok ? r.json() : null)),
    ])
      .then(([d, nodesData]) => {
        // Build node name lookup for custom providers
        const nodeNameMap = {};
        for (const node of nodesData?.nodes || []) {
          nodeNameMap[node.id] = node.name;
        }
        const seen = new Set();
        const unique = (d?.connections || [])
          .filter((c) => {
            if (c.isActive === false) return false;
            if (!isLLMProvider(c.provider)) return false;
            if (seen.has(c.provider)) return false;
            seen.add(c.provider);
            return true;
          })
          .map((c) => ({
            ...c,
            nodeName: nodeNameMap[c.provider] || null,
          }));
        const noAuthProviders = Object.values(FREE_PROVIDERS)
          .filter((p) => p.noAuth && !seen.has(p.id) && isLLMProvider(p.id))
          .map((p) => ({ provider: p.id, name: p.name }));
        setProviders([...unique, ...noAuthProviders]);
      })
      .catch(() => {});
  }, []);

  // Fetch filtered stats via REST when period changes
  useEffect(() => {
    // First load: show full spinner; subsequent: show subtle fetching indicator
    if (isInitialLoad.current) {
      isInitialLoad.current = false;
      setLoading(true);
    } else {
      setFetching(true);
    }

		fetch(`/api/usage/stats?period=${period}`)
			.then((r) => (r.ok ? r.json() : null))
			.then((data) => {
				if (data) {
					hasLoadedStats.current = true;
					setHistoricalStats(data);
					setRealtimeStats((prev) => ({
						activeRequests: data.activeRequests || prev.activeRequests,
						recentRequests: data.recentRequests || prev.recentRequests,
						errorProvider: data.errorProvider || prev.errorProvider,
						pending: data.pending || prev.pending,
					}));
				}
			})
      .catch(() => {})
      .finally(() => {
        setLoading(false);
        setFetching(false);
      });
  }, [period]);

  // SSE connection - real-time updates for activeRequests + recentRequests + pending only
  useEffect(() => {
    const es = new EventSource("/api/usage/stream");

    es.onmessage = (e) => {
      try {
        const data = JSON.parse(e.data);
        // Only update ephemeral real-time state, avoiding expensive table re-renders
        setRealtimeStats({
          activeRequests: data.activeRequests || [],
          recentRequests: data.recentRequests || [],
          errorProvider: data.errorProvider || "",
          pending: data.pending || {},
        });
        if (hasLoadedStats.current) setLoading(false);
      } catch (err) {
        console.error("[SSE CLIENT] parse error:", err);
      }
    };

    es.onerror = () => setLoading(false);

    return () => es.close();
  }, []);

  const toggleSort = useCallback((tableType, field) => {
    const params = new URLSearchParams(searchParams.toString());
    if (params.get("sortBy") === field) {
      params.set("sortOrder", params.get("sortOrder") === "asc" ? "desc" : "asc");
    } else {
      params.set("sortBy", field);
      params.set("sortOrder", "asc");
    }
    navigate(`?${params.toString()}`, { replace: true });
  }, [searchParams, navigate]);

  // Compute active table data
  const activeTableConfig = useMemo(() => {
    if (!historicalStats) return null;
    switch (tableView) {
      case "model": {
        const pendingMap = realtimeStats.pending?.byModel || {};
        return {
          columns: MODEL_COLUMNS,
          groupedData: groupDataByKey(
            sortData(historicalStats.byModel, pendingMap, sortBy, sortOrder),
            "rawModel"
          ),
          storageKey: "usage-stats:expanded-models",
          emptyMessage: "No usage recorded yet.",
          renderSummaryCells: (group) => (
            <>
              <td className="px-6 py-3 text-text-muted">—</td>
              <td className="px-6 py-3 text-right">{fmt(group.summary.requests)}</td>
              <td className="px-6 py-3 text-right text-text-muted whitespace-nowrap">
                {fmtTime(group.summary.lastUsed)}
              </td>
            </>
          ),
          renderDetailCells: (item) => (
            <>
              <td
                className={`px-6 py-3 font-medium transition-colors ${
                  item.pending > 0 ? "text-primary" : ""
                }`}
              >
                {item.rawModel}
              </td>
              <td className="px-6 py-3">
                <Badge variant={item.pending > 0 ? "primary" : "neutral"} size="sm">
                  {item.provider}
                </Badge>
              </td>
              <td className="px-6 py-3 text-right">{fmt(item.requests)}</td>
              <td className="px-6 py-3 text-right text-text-muted whitespace-nowrap">
                {fmtTime(item.lastUsed)}
              </td>
            </>
          ),
        };
      }
      case "account": {
        const pendingMap = {};
        if (realtimeStats.pending?.byAccount) {
          Object.entries(historicalStats.byAccount || {}).forEach(
            ([accountKey, data]) => {
              const connPending = realtimeStats.pending.byAccount[data.connectionId];
              if (connPending) {
                const modelKey = data.provider
                  ? `${data.rawModel} (${data.provider})`
                  : data.rawModel;
                pendingMap[accountKey] = connPending[modelKey] || 0;
              }
            }
          );
        }
        return {
          columns: ACCOUNT_COLUMNS,
          groupedData: groupDataByKey(
            sortData(historicalStats.byAccount, pendingMap, sortBy, sortOrder),
            "accountName"
          ),
          storageKey: "usage-stats:expanded-accounts",
          emptyMessage: "No account-specific usage recorded yet.",
          renderSummaryCells: (group) => (
            <>
              <td className="px-6 py-3 text-text-muted">—</td>
              <td className="px-6 py-3 text-text-muted">—</td>
              <td className="px-6 py-3 text-right">{fmt(group.summary.requests)}</td>
              <td className="px-6 py-3 text-right text-text-muted whitespace-nowrap">
                {fmtTime(group.summary.lastUsed)}
              </td>
            </>
          ),
          renderDetailCells: (item) => (
            <>
              <td
                className={`px-6 py-3 font-medium transition-colors ${
                  item.pending > 0 ? "text-primary" : ""
                }`}
              >
                {item.accountName ||
                  `Account ${item.connectionId?.slice(0, 8)}...`}
              </td>
              <td
                className={`px-6 py-3 font-medium transition-colors ${
                  item.pending > 0 ? "text-primary" : ""
                }`}
              >
                {item.rawModel}
              </td>
              <td className="px-6 py-3">
                <Badge variant={item.pending > 0 ? "primary" : "neutral"} size="sm">
                  {item.provider}
                </Badge>
              </td>
              <td className="px-6 py-3 text-right">{fmt(item.requests)}</td>
              <td className="px-6 py-3 text-right text-text-muted whitespace-nowrap">
                {fmtTime(item.lastUsed)}
              </td>
            </>
          ),
        };
      }
      case "apiKey": {
        return {
          columns: API_KEY_COLUMNS,
          groupedData: groupDataByKey(
            sortData(historicalStats.byApiKey, {}, sortBy, sortOrder),
            "keyName"
          ),
          storageKey: "usage-stats:expanded-apikeys",
          emptyMessage: "No API key usage recorded yet.",
          renderSummaryCells: (group) => (
            <>
              <td className="px-6 py-3 text-text-muted">—</td>
              <td className="px-6 py-3 text-text-muted">—</td>
              <td className="px-6 py-3 text-right">{fmt(group.summary.requests)}</td>
              <td className="px-6 py-3 text-right text-text-muted whitespace-nowrap">
                {fmtTime(group.summary.lastUsed)}
              </td>
            </>
          ),
          renderDetailCells: (item) => (
            <>
              <td className="px-6 py-3 font-medium">{item.keyName}</td>
              <td className="px-6 py-3">{item.rawModel}</td>
              <td className="px-6 py-3">
                <Badge variant="neutral" size="sm">
                  {item.provider}
                </Badge>
              </td>
              <td className="px-6 py-3 text-right">{fmt(item.requests)}</td>
              <td className="px-6 py-3 text-right text-text-muted whitespace-nowrap">
                {fmtTime(item.lastUsed)}
              </td>
            </>
          ),
        };
      }
      case "clientIp": {
        return {
          columns: CLIENT_IP_COLUMNS,
          groupedData: groupDataByKey(
            sortData(historicalStats.byClientIp, {}, sortBy, sortOrder),
            "clientIp"
          ),
          storageKey: "usage-stats:expanded-client-ips",
          emptyMessage: "No source IPs recorded yet. Requests are tagged from now on.",
          renderSummaryCells: (group) => (
            <>
              <td className="px-6 py-3 text-text-muted">—</td>
              <td className="px-6 py-3 text-text-muted">—</td>
              <td className="px-6 py-3 text-right">{fmt(group.summary.requests)}</td>
              <td className="px-6 py-3 text-right text-text-muted whitespace-nowrap">
                {fmtTime(group.summary.lastUsed)}
              </td>
            </>
          ),
          renderDetailCells: (item) => (
            <>
              <td className="px-6 py-3 font-medium font-mono text-sm">{item.clientIp}</td>
              <td className="px-6 py-3">{item.rawModel}</td>
              <td className="px-6 py-3">
                <Badge variant="neutral" size="sm">
                  {item.provider}
                </Badge>
              </td>
              <td className="px-6 py-3 text-right">{fmt(item.requests)}</td>
              <td className="px-6 py-3 text-right text-text-muted whitespace-nowrap">
                {fmtTime(item.lastUsed)}
              </td>
            </>
          ),
        };
      }
      case "endpoint":
      default: {
        return {
          columns: ENDPOINT_COLUMNS,
          groupedData: groupDataByKey(
            sortData(historicalStats.byEndpoint, {}, sortBy, sortOrder),
            "endpoint"
          ),
          storageKey: "usage-stats:expanded-endpoints",
          emptyMessage: "No endpoint usage recorded yet.",
          renderSummaryCells: (group) => (
            <>
              <td className="px-6 py-3 text-text-muted">—</td>
              <td className="px-6 py-3 text-text-muted">—</td>
              <td className="px-6 py-3 text-right">{fmt(group.summary.requests)}</td>
              <td className="px-6 py-3 text-right text-text-muted whitespace-nowrap">
                {fmtTime(group.summary.lastUsed)}
              </td>
            </>
          ),
          renderDetailCells: (item) => (
            <>
              <td className="px-6 py-3 font-medium font-mono text-sm">
                {item.endpoint}
              </td>
              <td className="px-6 py-3">{item.rawModel}</td>
              <td className="px-6 py-3">
                <Badge variant="neutral" size="sm">
                  {item.provider}
                </Badge>
              </td>
              <td className="px-6 py-3 text-right">{fmt(item.requests)}</td>
              <td className="px-6 py-3 text-right text-text-muted whitespace-nowrap">
                {fmtTime(item.lastUsed)}
              </td>
            </>
          ),
        };
      }
    }
  }, [historicalStats, tableView, sortBy, sortOrder, realtimeStats.pending]);

  if (!historicalStats && !loading) {
    return <div className="text-text-muted">Failed to load usage statistics.</div>;
  }

  const spinner = (
    <div className="flex items-center justify-center py-12 text-text-muted">
      <span className="material-symbols-outlined text-[32px] animate-spin">
        progress_activity
      </span>
    </div>
  );

  return (
    <div className="flex min-w-0 flex-col gap-6">
      {/* Period selector (hidden when controlled by parent) */}
      {!hidePeriodSelector && (
        <div className="flex w-full items-center gap-2 sm:w-auto sm:self-end">
          <div className="grid flex-1 grid-cols-5 items-center gap-1 rounded-sm border border-border bg-bg-subtle p-1 sm:flex sm:flex-none">
            {PERIODS.map((p) => (
              <button
                key={p.value}
                onClick={() => setPeriod(p.value)}
                disabled={fetching}
                className={`rounded-sm px-3 py-1 text-sm font-medium transition-colors ${
                  period === p.value
                    ? "bg-primary text-white shadow-sm"
                    : "text-text-muted hover:bg-bg-hover hover:text-text"
                }`}
              >
                {p.label}
              </button>
            ))}
          </div>
          {fetching && (
            <span className="material-symbols-outlined text-[16px] text-text-muted animate-spin">
              progress_activity
            </span>
          )}
        </div>
      )}

      {/* Overview cards */}
      {loading ? spinner : <OverviewCards stats={historicalStats} />}

      {/* Provider topology + Recent Requests */}
      {loading ? (
        spinner
      ) : (
          <div className="col-span-full">
            <RequestTelemetryInspector
              recentRequests={realtimeStats.recentRequests || []}
              activeRequests={realtimeStats.activeRequests || []}
            />
          </div>
      )}

      {/* Token / Cost chart - sync period */}
      {loading ? spinner : <UsageChart period={period} />}

      {/* Table with unified pills and view mode selector */}
      <div className="flex flex-col gap-3">
        <div className="flex flex-col gap-2.5 sm:flex-row sm:items-center sm:justify-between">
          <SegmentedControl
            options={TABLE_OPTIONS.map((opt) => ({ value: opt.value, label: opt.label }))}
            value={tableView}
            onChange={setTableView}
          />
          <SegmentedControl
            options={[{ value: "costs", label: "Costs", icon: "payments" }, { value: "tokens", label: "Tokens", icon: "token" }]}
            value={viewMode}
            onChange={setViewMode}
            className="self-start sm:self-auto"
          />
        </div>
        {loading
          ? spinner
          : activeTableConfig && (
              <UsageTable
                title=""
                columns={activeTableConfig.columns}
                groupedData={activeTableConfig.groupedData}
                tableType={tableView}
                sortBy={sortBy}
                sortOrder={sortOrder}
                onToggleSort={toggleSort}
                viewMode={viewMode}
                storageKey={activeTableConfig.storageKey}
                renderSummaryCells={activeTableConfig.renderSummaryCells}
                renderDetailCells={activeTableConfig.renderDetailCells}
                emptyMessage={activeTableConfig.emptyMessage}
              />
            )}
      </div>
    </div>
  );
}
