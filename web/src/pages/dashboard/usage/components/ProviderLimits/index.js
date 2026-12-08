import { useState, useEffect, useCallback, useRef, useMemo } from "react";
import ProviderIcon from "@/shared/components/ProviderIcon";
import QuotaTable from "./QuotaTable";
import Toggle from "@/shared/components/Toggle";
import Tooltip from "@/shared/components/Tooltip";
import {
  parseQuotaData,
  calculatePercentage,
  filterQuotasByVisibility,
  getHiddenQuotaRows,
  getQuotaVisibilityKey,
  getConnectionLabel,
  getConnectionQuotaRemaining,
  sortVisibleConnections,
  buildLoadingState,
  filterQuotaStateByConnections,
  getConnectionsEmptyMessage,
  getPageSizeLabel,
  getConnectionsPaginationSummary,
  getSafePagination,
  getSafeTotals,
  shouldResetPage,
  getPaginationPageValue,
  getProviderOptions,
  reconcileConnectionsPage,
  getQuotaCache,
  setQuotaCache,
  QUOTA_CACHE_KEY,
  REFRESH_INTERVAL_MS,
  CLAUDE_REFRESH_INTERVAL_MS,
  DEPLETED_QUOTA_THRESHOLD,
  AUTO_REFRESH_STORAGE_KEY,
  CONNECTIONS_PAGE_SIZE,
  ACCOUNT_PAGE_SIZE_OPTIONS,
  ACCOUNT_PAGE_SIZE_MAX,
  ACCOUNT_FILTER_OPTIONS,
  QUOTA_SORT_OPTIONS,
} from "./utils";
import Card from "@/shared/components/Card";
import { ConfirmModal, EditConnectionModal } from "@/shared/components";
import { USAGE_SUPPORTED_PROVIDERS } from "@/shared/constants/providers";
import { useCopyToClipboard } from "@/shared/hooks/useCopyToClipboard";
import { cn } from "@/shared/utils/cn";

// Maps the stored providerSpecificData.authMethod to a human label for Kiro.
// Values come from the Kiro connect flows: builder-id/idc (device code),
// google/github (social), imported (refresh-token paste), api_key (headless).
const KIRO_METHOD_LABELS = {
  "builder-id": "AWS Builder ID",
  idc: "IAM Identity Center",
  google: "Google",
  github: "GitHub",
  imported: "Imported Token",
  api_key: "API Key",
};

const AUTO_PING_SETTINGS_KEYS = {
  claude: "claudeAutoPing",
  codex: "codexAutoPing",
};

const AUTO_PING_TOOLTIPS = {
  claude: "When your 5h quota runs out, auto-sends a request the moment it resets so a new window starts right away.",
  codex: "Auto-starts the next 5h Codex window after reset by sending a tiny gpt-5.5 request. Consumes a small amount of quota.",
};

function kiroMethodLabel(conn) {
  const m = conn.providerSpecificData?.authMethod;
  if (m && KIRO_METHOD_LABELS[m]) return KIRO_METHOD_LABELS[m];
  return conn.authType === "api_key" ? "API Key" : "OAuth";
}

function getConnectionSecondaryLabel(connection) {
  if (connection.name?.trim() && connection.email?.trim() && connection.name.trim() !== connection.email.trim()) {
    return connection.email.trim();
  }

  if (connection.name?.trim() && connection.displayName?.trim() && connection.name.trim() !== connection.displayName.trim()) {
    return connection.displayName.trim();
  }

  return null;
}

// Region is stored for builder-id/idc/api_key flows; social and imported flows
// omit it, so fall back to the region segment of the profileArn
// (arn:aws:codewhisperer:<region>:...).
function kiroRegion(conn) {
  const r = conn.providerSpecificData?.region;
  if (r) return r;
  const arn = conn.providerSpecificData?.profileArn;
  const seg = typeof arn === "string" ? arn.split(":")[3] : "";
  return seg || "";
}

function getCodexResetCreditCount(quota) {
  const value = quota?.raw?.resetCredits?.availableCount;
  const count = typeof value === "number" ? value : Number(value);
  return Number.isFinite(count) ? Math.max(0, count) : 0;
}

function formatCreditDate(value) {
  if (!value) return "N/A";
  const date = new Date(value);
  if (!Number.isFinite(date.getTime())) return "N/A";
  return date.toLocaleString(undefined, {
    month: "short",
    day: "numeric",
    year: "numeric",
    hour: "numeric",
    minute: "2-digit",
  });
}

function formatTimeRemaining(value) {
  if (!value) return "N/A";
  const diffMs = new Date(value).getTime() - Date.now();
  if (!Number.isFinite(diffMs)) return "N/A";
  if (diffMs <= 0) return "Expired";
  const totalHours = Math.ceil(diffMs / (60 * 60 * 1000));
  const days = Math.floor(totalHours / 24);
  const hours = totalHours % 24;
  return days > 0 ? `${days}d ${hours}h` : `${hours}h`;
}

export default function ProviderLimits() {
  const { copied, copy } = useCopyToClipboard();
  const [connections, setConnections] = useState([]);
  const [quotaData, setQuotaData] = useState({});
  const [loading, setLoading] = useState({});
  const [errors, setErrors] = useState({});
  const [autoRefresh, setAutoRefresh] = useState(true);
  const [autoPingMaps, setAutoPingMaps] = useState({ claude: {}, codex: {} });
  const [lastUpdated, setLastUpdated] = useState(null);
  const [hasHydratedAutoRefresh, setHasHydratedAutoRefresh] = useState(false);
  const [refreshingAll, setRefreshingAll] = useState(false);
  const [countdown, setCountdown] = useState(60);
  const [connectionsLoading, setConnectionsLoading] = useState(true);
  const [deletingId, setDeletingId] = useState(null);
  const [togglingId, setTogglingId] = useState(null);
  const [resettingLimitId, setResettingLimitId] = useState(null);
  const [resetConfirmState, setResetConfirmState] = useState(null);
  const [resetCreditsState, setResetCreditsState] = useState(null);
  const [showEditModal, setShowEditModal] = useState(false);
  const [selectedConnection, setSelectedConnection] = useState(null);
  const [proxyPools, setProxyPools] = useState([]);
  const [providerFilter, setProviderFilter] = useState("all");
  const [providerOptions, setProviderOptions] = useState([]);
  const [accountFilter, setAccountFilter] = useState("all");
  const [quotaSortMode, setQuotaSortMode] = useState("default");
  const [quotaVisibility, setQuotaVisibility] = useState({});
  const [expiringFirst, setExpiringFirst] = useState(false);
  const [searchQuery, setSearchQuery] = useState("");
  const [providerMenuOpen, setProviderMenuOpen] = useState(false);
  const [bulkToggling, setBulkToggling] = useState(false);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(CONNECTIONS_PAGE_SIZE);
  const [customPageSizeInput, setCustomPageSizeInput] = useState(
    String(CONNECTIONS_PAGE_SIZE),
  );
  const [pagination, setPagination] = useState({
    page: 1,
    pageSize: CONNECTIONS_PAGE_SIZE,
    total: 0,
    totalPages: 1,
  });
  const [totals, setTotals] = useState({
    eligibleConnections: 0,
    providerFilteredConnections: 0,
  });

  const intervalRef = useRef(null);
  const countdownRef = useRef(null);
  const tickCountRef = useRef(0);

  const fetchConnections = useCallback(
    async (targetPage = page) => {
      try {
        const params = new URLSearchParams({
          page: String(targetPage),
          pageSize: String(pageSize),
          accountStatus: accountFilter,
          sort: "priority",
        });

        if (providerFilter !== "all") {
          params.set("provider", providerFilter);
        }

        const response = await fetch(
          `/api/providers/client?${params.toString()}`,
        );
        if (!response.ok) throw new Error("Failed to fetch connections");

        const data = await response.json();
        const connectionList = data.connections || [];
        const nextPagination = getSafePagination(data.pagination, pageSize);
        const nextTotals = getSafeTotals(data.totals, connectionList.length);

        setConnections(connectionList);
        setProviderOptions(getProviderOptions(data.providerOptions));
        setPagination(nextPagination);
        setTotals(nextTotals);
        setPage(getPaginationPageValue(data.pagination, targetPage));
        return connectionList;
      } catch (error) {
        console.error("Error fetching connections:", error);
        setConnections([]);
        setProviderOptions([]);
        setPagination({ page: 1, pageSize, total: 0, totalPages: 1 });
        setTotals({ eligibleConnections: 0, providerFilteredConnections: 0 });
        return [];
      }
    },
    [accountFilter, expiringFirst, page, pageSize, providerFilter],
  );

  // Fetch quota for a specific connection
  const fetchQuota = useCallback(async (connectionId, provider, { force = false } = {}) => {
    setLoading((prev) => ({ ...prev, [connectionId]: true }));
    setErrors((prev) => ({ ...prev, [connectionId]: null }));

    try {
      console.log(
        `[ProviderLimits] Fetching quota for ${provider} (${connectionId})`,
      );
      const url = `/api/usage/${connectionId}${force ? "?force=1" : ""}`;
      const response = await fetch(url);

      if (!response.ok) {
        const errorData = await response.json().catch(() => ({}));
        const errorMsg = errorData.error || response.statusText;

        // Handle different error types gracefully
        if (response.status === 404) {
          // Connection not found - skip silently
          console.warn(
            `[ProviderLimits] Connection not found for ${provider}, skipping`,
          );
          return;
        }

        if (response.status === 401) {
          // Auth error - show message instead of throwing
          console.warn(
            `[ProviderLimits] Auth error for ${provider}:`,
            errorMsg,
          );
          const quotaEntry = {
            quotas: [],
            message: errorMsg,
          };
          setQuotaData((prev) => ({
            ...prev,
            [connectionId]: quotaEntry,
          }));
          setQuotaCache(connectionId, quotaEntry);
          return;
        }

        throw new Error(`HTTP ${response.status}: ${errorMsg}`);
      }

      const data = await response.json();
      console.log(`[ProviderLimits] Got quota for ${provider}:`, data);

      // Parse quota data using provider-specific parser
      const parsedQuotas = parseQuotaData(provider, data);

      const quotaEntry = {
        quotas: parsedQuotas,
        plan: data.plan || null,
        message: data.message || null,
        raw: data,
      };

      setQuotaData((prev) => ({
        ...prev,
        [connectionId]: quotaEntry,
      }));
      setQuotaCache(connectionId, quotaEntry);
    } catch (error) {
      console.error(
        `[ProviderLimits] Error fetching quota for ${provider} (${connectionId}):`,
        error,
      );
      setErrors((prev) => ({
        ...prev,
        [connectionId]: error.message || "Failed to fetch quota",
      }));
    } finally {
      setLoading((prev) => ({ ...prev, [connectionId]: false }));
    }
  }, []);

  // Refresh quota for a specific provider
  const refreshProvider = useCallback(
    async (connectionId, provider) => {
      await fetchQuota(connectionId, provider, { force: true });
      setLastUpdated(new Date());
    },
    [fetchQuota],
  );

  const handleResetCodexLimit = useCallback(
    async (connectionId, provider) => {
      if (provider !== "codex" || resettingLimitId) return;

      setResettingLimitId(connectionId);
      setErrors((prev) => ({ ...prev, [connectionId]: null }));

      try {
        const response = await fetch(`/api/usage/${connectionId}/codex-reset-credits`, { method: "POST" });
        const result = await response.json().catch(() => ({}));

        if (!response.ok) {
          throw new Error(result.message || result.error || result.code || "Failed to reset Codex limit");
        }

        await fetchQuota(connectionId, provider);
        setLastUpdated(new Date());
      } catch (error) {
        setErrors((prev) => ({ ...prev, [connectionId]: error.message || "Failed to reset Codex limit" }));
      } finally {
        setResettingLimitId(null);
      }
    },
    [fetchQuota, resettingLimitId],
  );

  const handleViewCodexResetCredits = useCallback(async (connection) => {
    setResetCreditsState({ connection, loading: true, error: null, data: null });
    try {
      const response = await fetch(`/api/usage/${connection.id}/codex-reset-credits`, { cache: "no-store" });
      const result = await response.json().catch(() => ({}));
      if (!response.ok) {
        throw new Error(result.error || result.message || "Failed to load Codex reset credits");
      }
      const credits = Array.isArray(result.credits) ? [...result.credits] : [];
      credits.sort((a, b) => {
        const aTime = a.expiresAt ? new Date(a.expiresAt).getTime() : Number.POSITIVE_INFINITY;
        const bTime = b.expiresAt ? new Date(b.expiresAt).getTime() : Number.POSITIVE_INFINITY;
        return aTime - bTime;
      });
      setResetCreditsState({ connection, loading: false, error: null, data: { ...result, credits } });
    } catch (error) {
      setResetCreditsState({ connection, loading: false, error: error.message || "Failed to load Codex reset credits", data: null });
    }
  }, []);

  const handleDeleteConnection = useCallback(
    async (id) => {
      if (!confirm("Delete this connection?")) return;
      setDeletingId(id);
      try {
        const res = await fetch(`/api/providers/${id}`, { method: "DELETE" });
        if (res.ok) {
          setQuotaData((prev) => {
            const next = { ...prev };
            delete next[id];
            return next;
          });
          setLoading((prev) => {
            const next = { ...prev };
            delete next[id];
            return next;
          });
          setErrors((prev) => {
            const next = { ...prev };
            delete next[id];
            return next;
          });

          if (typeof window !== "undefined") {
            try {
              const cache = getQuotaCache();
              if (cache[id]) {
                delete cache[id];
                window.localStorage.setItem(
                  QUOTA_CACHE_KEY,
                  JSON.stringify(cache),
                );
              }
            } catch (e) {
              console.error("Error deleting cache entry:", e);
            }
          }

          await reconcileConnectionsPage(fetchConnections, page);
        }
      } catch (error) {
        console.error("Error deleting connection:", error);
      } finally {
        setDeletingId(null);
      }
    },
    [fetchConnections, page],
  );

  const handleToggleConnectionActive = useCallback(
    async (id, isActive) => {
      setTogglingId(id);
      try {
        const res = await fetch(`/api/providers/${id}`, {
          method: "PUT",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ isActive }),
        });
        if (res.ok) {
          setQuotaData((prev) => {
            const next = { ...prev };
            return next;
          });
          await reconcileConnectionsPage(fetchConnections, page);
        }
      } catch (error) {
        console.error("Error updating connection status:", error);
      } finally {
        setTogglingId(null);
      }
    },
    [fetchConnections, page],
  );

  const handleUpdateConnection = useCallback(
    async (formData) => {
      if (!selectedConnection?.id) return;
      const connectionId = selectedConnection.id;
      const provider = selectedConnection.provider;
      try {
        const res = await fetch(`/api/providers/${connectionId}`, {
          method: "PUT",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(formData),
        });
        if (res.ok) {
          await fetchConnections();
          setShowEditModal(false);
          setSelectedConnection(null);
          if (USAGE_SUPPORTED_PROVIDERS.includes(provider)) {
            await fetchQuota(connectionId, provider);
          }
        }
      } catch (error) {
        console.error("Error saving connection:", error);
      }
    },
    [selectedConnection, fetchConnections, fetchQuota],
  );

  useEffect(() => {
    let cancelled = false;
    fetch("/api/proxy-pools?isActive=true", { cache: "no-store" })
      .then((res) => res.json())
      .then((data) => {
        if (!cancelled && data?.proxyPools) {
          setProxyPools(data.proxyPools);
        }
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, []);

  const refreshAll = useCallback(async (force = false) => {
    if (refreshingAll) return;

    setRefreshingAll(true);
    setCountdown(60);

    // Throttle Claude: poll its quota every Nth auto-tick (manual force bypasses)
    const tick = (tickCountRef.current += 1);
    const claudeEvery = Math.round(CLAUDE_REFRESH_INTERVAL_MS / REFRESH_INTERVAL_MS);
    const shouldFetch = (conn) =>
      force || conn.provider !== "claude" || tick % claudeEvery === 0;

    try {
      const visibleConnections = await fetchConnections(page);

      setLoading(buildLoadingState(visibleConnections));
      setErrors((prev) =>
        filterQuotaStateByConnections(prev, visibleConnections),
      );
      setQuotaData((prev) =>
        filterQuotaStateByConnections(prev, visibleConnections),
      );

      await Promise.all(
        visibleConnections
          .filter(shouldFetch)
          .map((conn) => fetchQuota(conn.id, conn.provider)),
      );

      setLastUpdated(new Date());
    } catch (error) {
      console.error("Error refreshing all providers:", error);
    } finally {
      setRefreshingAll(false);
    }
  }, [refreshingAll, fetchConnections, fetchQuota, page]);

  useEffect(() => {
    const initializeData = async () => {
      setConnectionsLoading(true);
      const visibleConnections = await fetchConnections(page);
      setConnectionsLoading(false);

      // Always fetch fresh quota on mount, no cache display
      setLoading(buildLoadingState(visibleConnections));
      setErrors((prev) =>
        filterQuotaStateByConnections(prev, visibleConnections),
      );
      setQuotaData((prev) =>
        filterQuotaStateByConnections(prev, visibleConnections),
      );

      await Promise.all(
        visibleConnections.map((conn) => fetchQuota(conn.id, conn.provider)),
      );
      setLastUpdated(new Date());
    };

    initializeData();
  }, [fetchConnections, fetchQuota, page]);

  useEffect(() => {
    if (typeof window === "undefined") return;
    const stored = window.localStorage.getItem(AUTO_REFRESH_STORAGE_KEY);
    setAutoRefresh(stored === null ? true : stored === "true");
    setHasHydratedAutoRefresh(true);
  }, []);

  // Persist auto-refresh preference
  useEffect(() => {
    if (typeof window === "undefined" || !hasHydratedAutoRefresh) return;
    window.localStorage.setItem(AUTO_REFRESH_STORAGE_KEY, String(autoRefresh));
  }, [autoRefresh, hasHydratedAutoRefresh]);

  // Load auto-ping per-connection maps
  useEffect(() => {
    fetch("/api/settings", { cache: "no-store" })
      .then((r) => (r.ok ? r.json() : {}))
      .then((s) => {
        setAutoPingMaps({
          claude: s?.claudeAutoPing?.connections || {},
          codex: s?.codexAutoPing?.connections || {},
        });
        setQuotaVisibility(s?.quotaVisibility || {});
      })
      .catch(() => {});
  }, []);

  const toggleAutoPing = useCallback(async (connectionId, provider, on) => {
    const settingsKey = AUTO_PING_SETTINGS_KEYS[provider];
    if (!settingsKey) return;

    const previous = autoPingMaps;
    const nextProviderMap = { ...(autoPingMaps[provider] || {}), [connectionId]: on };
    const nextMaps = { ...autoPingMaps, [provider]: nextProviderMap };
    setAutoPingMaps(nextMaps);
    try {
      const r = await fetch("/api/settings", { cache: "no-store" });
      const s = r.ok ? await r.json() : {};
      const cfg = { ...(s[settingsKey] || {}), connections: nextProviderMap };
      await fetch("/api/settings", {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ [settingsKey]: cfg }),
      });
    } catch {
      setAutoPingMaps(previous);
    }
  }, [autoPingMaps]);

  const updateQuotaVisibility = useCallback(async (nextVisibility, previousVisibility) => {
    setQuotaVisibility(nextVisibility);
    try {
      const response = await fetch("/api/settings", {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ quotaVisibility: nextVisibility }),
      });
      if (!response.ok) throw new Error("Failed to update quota visibility");
    } catch (error) {
      console.error("Error updating quota visibility:", error);
      setQuotaVisibility(previousVisibility);
    }
  }, []);

  const handleHideQuota = useCallback((provider, quota) => {
    const key = getQuotaVisibilityKey(quota);
    if (!provider || !key) return;

    const previous = quotaVisibility;
    const providerVisibility = previous[provider] || {};
    const hidden = new Set(providerVisibility.hidden || []);
    hidden.add(key);
    if (provider === "antigravity") {
      if (key === "gemini") {
        for (const k of hidden) {
          if (k.startsWith("gemini-") && !k.includes("image")) hidden.delete(k);
        }
      } else if (key === "claude") {
        for (const k of hidden) {
          if (k.startsWith("claude-")) hidden.delete(k);
        }
      }
    }
    const next = {
      ...previous,
      [provider]: {
        ...providerVisibility,
        hidden: [...hidden],
      },
    };
    updateQuotaVisibility(next, previous);
  }, [quotaVisibility, updateQuotaVisibility]);

  const handleShowQuota = useCallback((provider, quota) => {
    const key = getQuotaVisibilityKey(quota);
    if (!provider || !key) return;

    const previous = quotaVisibility;
    const providerVisibility = previous[provider] || {};
    const hidden = new Set(providerVisibility.hidden || []);
    hidden.delete(key);
    if (provider === "antigravity") {
      if (key === "gemini") {
        for (const k of hidden) {
          if (k.startsWith("gemini-") && !k.includes("image")) hidden.delete(k);
        }
      } else if (key === "claude") {
        for (const k of hidden) {
          if (k.startsWith("claude-")) hidden.delete(k);
        }
      }
    }
    const next = {
      ...previous,
      [provider]: {
        ...providerVisibility,
        hidden: [...hidden],
      },
    };
    updateQuotaVisibility(next, previous);
  }, [quotaVisibility, updateQuotaVisibility]);

  // Auto-refresh interval
  useEffect(() => {
    if (!hasHydratedAutoRefresh || !autoRefresh) {
      if (intervalRef.current) {
        clearInterval(intervalRef.current);
        intervalRef.current = null;
      }
      if (countdownRef.current) {
        clearInterval(countdownRef.current);
        countdownRef.current = null;
      }
      return;
    }

    // Main refresh interval
    intervalRef.current = setInterval(() => {
      refreshAll();
    }, REFRESH_INTERVAL_MS);

    // Countdown interval
    countdownRef.current = setInterval(() => {
      setCountdown((prev) => {
        if (prev <= 1) return 60;
        return prev - 1;
      });
    }, 1000);

    return () => {
      if (intervalRef.current) clearInterval(intervalRef.current);
      if (countdownRef.current) clearInterval(countdownRef.current);
    };
  }, [autoRefresh, refreshAll, hasHydratedAutoRefresh]);

  // Pause auto-refresh when tab is hidden (Page Visibility API)
  useEffect(() => {
    const handleVisibilityChange = () => {
      if (document.hidden) {
        if (intervalRef.current) {
          clearInterval(intervalRef.current);
          intervalRef.current = null;
        }
        if (countdownRef.current) {
          clearInterval(countdownRef.current);
          countdownRef.current = null;
        }
      } else if (autoRefresh && hasHydratedAutoRefresh) {
        // Resume auto-refresh when tab becomes visible
        intervalRef.current = setInterval(() => refreshAll(), REFRESH_INTERVAL_MS);
        countdownRef.current = setInterval(() => {
          setCountdown((prev) => (prev <= 1 ? 60 : prev - 1));
        }, 1000);
      }
    };

    document.addEventListener("visibilitychange", handleVisibilityChange);
    return () => {
      document.removeEventListener("visibilitychange", handleVisibilityChange);
    };
  }, [autoRefresh, refreshAll, hasHydratedAutoRefresh]);

  const sortedConnections = useMemo(
    () =>
      sortVisibleConnections(
        connections,
        quotaData,
        expiringFirst,
        providerFilter,
        quotaSortMode,
      ),
    [connections, quotaData, expiringFirst, providerFilter, quotaSortMode],
  );

  const filteredConnections = useMemo(() => {
    if (!searchQuery.trim()) return sortedConnections;
    const q = searchQuery.toLowerCase();
    return sortedConnections.filter((conn) => {
      const label = getConnectionLabel(conn) || "";
      const secondary = getConnectionSecondaryLabel(conn) || "";
      const provider = conn.provider || "";
      const name = conn.name || "";
      const email = conn.email || "";
      return (
        label.toLowerCase().includes(q) ||
        secondary.toLowerCase().includes(q) ||
        provider.toLowerCase().includes(q) ||
        name.toLowerCase().includes(q) ||
        email.toLowerCase().includes(q)
      );
    });
  }, [sortedConnections, searchQuery]);

  // Connection is depleted when any quota entry hit the threshold
  const isConnectionDepleted = (conn) => {
    const quotas = quotaData[conn.id]?.quotas;
    if (!quotas?.length) return false;
    return quotas.some((q) => {
      if (!q.total || q.total <= 0) return false;
      return calculatePercentage(q.used, q.total) <= DEPLETED_QUOTA_THRESHOLD;
    });
  };

  const bulkSetActive = useCallback(
    async (targetIds, isActive) => {
      if (!targetIds.length || bulkToggling) return;
      setBulkToggling(true);
      try {
        await Promise.all(
          targetIds.map((id) =>
            fetch(`/api/providers/${id}`, {
              method: "PUT",
              headers: { "Content-Type": "application/json" },
              body: JSON.stringify({ isActive }),
            }),
          ),
        );
        await reconcileConnectionsPage(fetchConnections, page);
      } catch (error) {
        console.error("Error bulk toggling connections:", error);
      } finally {
        setBulkToggling(false);
      }
    },
    [bulkToggling, fetchConnections, page],
  );

  const handleDisableDepleted = () => {
    const ids = filteredConnections
      .filter((c) => (c.isActive ?? true) && isConnectionDepleted(c))
      .map((c) => c.id);
    bulkSetActive(ids, false);
  };

  const handleEnableAvailable = () => {
    const ids = filteredConnections
      .filter((c) => !(c.isActive ?? true) && !isConnectionDepleted(c))
      .map((c) => c.id);
    bulkSetActive(ids, true);
  };

  const selectedProviderLabel =
    providerFilter === "all" ? "All providers" : providerFilter;
  const hasEligibleConnections = totals.eligibleConnections > 0;
  const hasVisibleConnections = sortedConnections.length > 0;
  const emptyState = getConnectionsEmptyMessage(
    totals,
    providerFilter,
    accountFilter,
  );
  const connectionsPageSummary = getConnectionsPaginationSummary(pagination);
  const isCustomPageSize = !ACCOUNT_PAGE_SIZE_OPTIONS.includes(pageSize);
  const pageSizeLabel = getPageSizeLabel(pageSize, isCustomPageSize);

  if (!connectionsLoading && !hasEligibleConnections) {
    return (
      <Card padding="lg">
        <div className="text-center py-12">
          <span className="material-symbols-outlined text-[64px] text-text-muted opacity-20">
            cloud_off
          </span>
          <h3 className="mt-4 text-lg font-semibold text-text-primary">
            No Providers Connected
          </h3>
          <p className="mt-2 text-sm text-text-muted max-w-md mx-auto">
            Connect to providers with OAuth to track your API quota limits and
            usage.
          </p>
        </div>
      </Card>
    );
  }

  if (!connectionsLoading && !hasVisibleConnections) {
    return (
      <Card padding="lg">
        <div className="text-center py-12">
          <span className="material-symbols-outlined text-[64px] text-text-muted opacity-20">
            {emptyState.icon}
          </span>
          <h3 className="mt-4 text-lg font-semibold text-text-primary">
            {emptyState.title}
          </h3>
          <p className="mt-2 text-sm text-text-muted max-w-md mx-auto">
            {emptyState.description}
          </p>
        </div>
      </Card>
    );
  }

  return (
    <div className="space-y-6">
      {/* Tactile Control Deck */}
      <div
        className={cn(
          "flex flex-col gap-3.5 p-3.5 sm:p-4 rounded-ic-card transition-all",
          "border border-ic-border",
          "bg-surface",
          ""
        )}
      >
        {/* Row 1: Search + Filters */}
        <div className="flex flex-col md:flex-row md:items-center justify-between gap-3">
          {/* Instant Search Bar */}
          <div className="relative flex-1 max-w-md">
            <span className="material-symbols-outlined absolute left-3 top-1/2 -translate-y-1/2 text-text-muted text-[18px]">
              search
            </span>
            <input
              type="text"
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder="Search account by email, name, or provider..."
              className={cn(
                "w-full pl-9 pr-8 py-1.5 text-xs rounded-ic-control transition-all",
                "border border-border-subtle bg-surface-2/60 text-text-main",
                "focus:outline-none focus:border-primary focus:ring-1 focus:ring-primary/40",
                "placeholder:text-text-muted/60"
              )}
            />
            {searchQuery && (
              <button
                type="button"
                onClick={() => setSearchQuery("")}
                className="absolute right-2.5 top-1/2 -translate-y-1/2 text-text-muted hover:text-text-main cursor-pointer"
              >
                <span className="material-symbols-outlined text-[16px]">close</span>
              </button>
            )}
          </div>

          {/* Filters: Provider Popover + Status Filter + Codex Sort */}
          <div className="flex flex-wrap items-center gap-2">
            {/* Provider Filter */}
            <div className="relative">
              <button
                type="button"
                onClick={() => setProviderMenuOpen((prev) => !prev)}
                className={cn(
                  "flex h-8 items-center justify-between gap-2 rounded-ic-control px-3 text-xs font-bold transition-all cursor-pointer",
                  "border border-ic-border",
                  "bg-surface-2 hover:bg-surface-3 text-text-main",
                  " "
                )}
                aria-haspopup="menu"
                aria-expanded={providerMenuOpen}
                title="Filter quota providers"
              >
                <span className="flex min-w-0 items-center gap-1.5">
                  {providerFilter === "all" ? (
                    <span className="material-symbols-outlined text-[16px] text-text-muted">
                      apps
                    </span>
                  ) : (
                    <ProviderIcon
                      src={`/providers/${providerFilter}.png`}
                      alt={providerFilter}
                      size={18}
                      className="size-[18px] rounded object-contain"
                      fallbackText={providerFilter.slice(0, 2).toUpperCase()}
                    />
                  )}
                  <span className="truncate capitalize">
                    {selectedProviderLabel}
                  </span>
                </span>
                <span className="material-symbols-outlined text-[16px] text-text-muted">
                  expand_more
                </span>
              </button>

              {providerMenuOpen && (
                <>
                  <button
                    type="button"
                    className="fixed inset-0 z-30 bg-transparent cursor-default"
                    aria-label="Close provider filter"
                    onClick={() => setProviderMenuOpen(false)}
                  />
                  <div
                    className={cn(
                      "absolute right-0 sm:left-0 z-40 mt-1.5 w-64 overflow-hidden rounded-ic-card p-1.5 shadow-xl sm:w-72",
                      "border border-ic-border",
                      "bg-surface"
                    )}
                  >
                    <button
                      type="button"
                      onClick={() => {
                        if (shouldResetPage(providerFilter, "all")) {
                          setPage(1);
                        }
                        setProviderFilter("all");
                        setProviderMenuOpen(false);
                      }}
                      className={cn(
                        "flex w-full items-center gap-2.5 rounded-ic-control px-3 py-2 text-left text-xs font-bold transition-colors cursor-pointer",
                        providerFilter === "all"
                          ? "bg-primary text-white shadow-xs"
                          : "text-text-main hover:bg-surface-2"
                      )}
                    >
                      <span className="material-symbols-outlined text-[18px]">
                        apps
                      </span>
                      <span className="font-semibold">All providers</span>
                      {providerFilter === "all" && (
                        <span className="material-symbols-outlined ml-auto text-[18px]">
                          check
                        </span>
                      )}
                    </button>
                    <div className="my-1 h-px bg-border-subtle" />
                    <div className="max-h-64 overflow-y-auto custom-scrollbar pr-1 space-y-0.5">
                      {providerOptions.map((provider) => (
                        <button
                          key={provider}
                          type="button"
                          onClick={() => {
                            if (shouldResetPage(providerFilter, provider)) {
                              setPage(1);
                            }
                            setProviderFilter(provider);
                            setProviderMenuOpen(false);
                          }}
                          className={cn(
                            "flex w-full items-center gap-2.5 rounded-ic-control px-3 py-2 text-left text-xs transition-colors cursor-pointer",
                            providerFilter === provider
                              ? "bg-primary text-white font-bold shadow-xs"
                              : "text-text-main hover:bg-surface-2 font-medium"
                          )}
                        >
                          <ProviderIcon
                            src={`/providers/${provider}.png`}
                            alt={provider}
                            size={20}
                            className="size-5 rounded object-contain"
                            fallbackText={provider.slice(0, 2).toUpperCase()}
                          />
                          <span className="capitalize truncate">
                            {provider}
                          </span>
                          {providerFilter === provider && (
                            <span className="material-symbols-outlined ml-auto text-[18px]">
                              check
                            </span>
                          )}
                        </button>
                      ))}
                    </div>
                  </div>
                </>
              )}
            </div>

            {/* Status Filter */}
            <select
              value={accountFilter}
              onChange={(event) => {
                const nextValue = event.target.value;
                if (shouldResetPage(accountFilter, nextValue)) {
                  setPage(1);
                }
                setAccountFilter(nextValue);
              }}
              className={cn(
                "h-8 rounded-ic-control px-2.5 text-xs font-bold transition-all cursor-pointer",
                "border border-ic-border",
                "bg-surface-2 hover:bg-surface-3 text-text-main focus:outline-none focus:ring-1 focus:ring-primary/50"
              )}
              style={{ colorScheme: "auto" }}
              aria-label="Filter accounts by status"
            >
              {ACCOUNT_FILTER_OPTIONS.map((option) => (
                <option key={option.value} value={option.value}>
                  {option.label}
                </option>
              ))}
            </select>

            {/* Codex Sort Mode */}
            {providerFilter === "codex" && (
              <select
                value={quotaSortMode}
                onChange={(event) => setQuotaSortMode(event.target.value)}
                className={cn(
                  "h-8 rounded-ic-control px-2.5 text-xs font-bold transition-all cursor-pointer",
                  "border border-ic-border",
                  "bg-surface-2 hover:bg-surface-3 text-text-main focus:outline-none focus:ring-1 focus:ring-primary/50"
                )}
                style={{ colorScheme: "auto" }}
                aria-label="Sort Codex quotas by remaining"
              >
                {QUOTA_SORT_OPTIONS.map((option) => (
                  <option key={option.value} value={option.value}>
                    {option.label}
                  </option>
                ))}
              </select>
            )}
          </div>
        </div>

        {/* Row 2: Bulk Operations, Sorting & Live Sync */}
        <div className="flex flex-wrap items-center justify-between gap-2.5 pt-2.5 border-t border-border-subtle/80">
          {/* Left: Expiring First + Bulk Toggles */}
          <div className="flex flex-wrap items-center gap-2">
            {/* Expiring First */}
            <button
              type="button"
              onClick={() => setExpiringFirst((prev) => !prev)}
              aria-pressed={expiringFirst}
              className={cn(
                "flex h-8 items-center gap-1.5 rounded-ic-control px-3 text-xs font-bold transition-all cursor-pointer",
                "border",
                " ",
                expiringFirst
                  ? "border-ic-warning/50 bg-ic-warning/15 text-ic-warning shadow-xs"
                  : "border-border-subtle bg-surface-2/70 text-text-muted hover:text-text-main hover:bg-surface-2"
              )}
              title="Sort accounts by earliest quota reset time"
            >
              <span className="material-symbols-outlined text-[15px]">
                hourglass_top
              </span>
              <span>Expiring first</span>
            </button>

            {/* Bulk: Turn off Empty */}
            <button
              type="button"
              onClick={handleDisableDepleted}
              disabled={bulkToggling}
              className={cn(
                "flex h-8 items-center gap-1.5 rounded-ic-control px-3 text-xs font-bold transition-all cursor-pointer",
                "border border-ic-danger/40 bg-ic-danger/10 text-ic-danger hover:bg-ic-danger/20",
                "disabled:opacity-40 disabled:cursor-not-allowed",
                " "
              )}
              title="Disable connections with depleted quota on the current page"
            >
              <span className="material-symbols-outlined text-[15px]">block</span>
              <span>Turn off Empty</span>
            </button>

            {/* Bulk: Turn on Available */}
            <button
              type="button"
              onClick={handleEnableAvailable}
              disabled={bulkToggling}
              className={cn(
                "flex h-8 items-center gap-1.5 rounded-ic-control px-3 text-xs font-bold transition-all cursor-pointer",
                "border border-ic-success/40 bg-ic-success/10 text-ic-success hover:bg-ic-success/20",
                "disabled:opacity-40 disabled:cursor-not-allowed",
                " "
              )}
              title="Enable connections that still have quota on the current page"
            >
              <span className="material-symbols-outlined text-[15px]">
                check_circle
              </span>
              <span>Turn on Available</span>
            </button>
          </div>

          {/* Right: Live Auto-Refresh + Refresh All */}
          <div className="flex items-center gap-2">
            {/* Auto-refresh toggle */}
            <button
              type="button"
              onClick={() => setAutoRefresh((prev) => !prev)}
              className={cn(
                "flex h-8 items-center gap-1.5 rounded-ic-control px-3 text-xs font-bold transition-all cursor-pointer",
                "border border-border-subtle bg-surface-2 hover:bg-surface-3 text-text-main",
                " "
              )}
              title={autoRefresh ? "Disable auto-refresh" : "Enable auto-refresh"}
            >
              <span
                className={cn(
                  "material-symbols-outlined text-[16px]",
                  autoRefresh ? "text-primary" : "text-text-muted"
                )}
              >
                {autoRefresh ? "sync" : "sync_disabled"}
              </span>
              <span>Auto-refresh</span>
              {autoRefresh && (
                <span className="text-[10px] font-mono text-primary px-1.5 py-0.2 rounded bg-primary/10 border border-primary/20">
                  {countdown}s
                </span>
              )}
            </button>

            {/* Refresh all */}
            <button
              type="button"
              onClick={() => refreshAll(true)}
              disabled={refreshingAll}
              className={cn(
                "flex h-8 items-center justify-center size-8 rounded-ic-control transition-all cursor-pointer",
                "border border-ic-border",
                "bg-surface-2 hover:bg-surface-3 text-text-main disabled:opacity-40 disabled:cursor-not-allowed",
                " "
              )}
              title="Refresh all quotas now"
            >
              <span
                className={cn(
                  "material-symbols-outlined text-[17px]",
                  refreshingAll ? "animate-spin text-primary" : ""
                )}
              >
                refresh
              </span>
            </button>
          </div>
        </div>
      </div>

      {/* Provider cards: 2 columns, compact */}
      {expiringFirst && (
        <div className="rounded-sm border border-ic-warning/20 bg-ic-warning/10 px-3 py-2 text-xs text-ic-warning">
          Expiring-first currently reorders accounts inside the current page.
          Cross-page ordering still follows backend pagination.
        </div>
      )}

      <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
        {filteredConnections.length === 0 && searchQuery ? (
          <div className="col-span-full py-12 text-center text-text-muted rounded-ic-card border border-dashed border-border-subtle bg-surface-2/30">
            <span className="material-symbols-outlined text-[36px] opacity-30">
              search_off
            </span>
            <p className="mt-2 text-sm font-semibold text-text-main">
              No accounts matching &ldquo;{searchQuery}&rdquo;
            </p>
            <button
              type="button"
              onClick={() => setSearchQuery("")}
              className="mt-2 text-xs font-bold text-primary hover:underline cursor-pointer"
            >
              Clear search
            </button>
          </div>
        ) : (
          filteredConnections.map((conn) => {
            const quota = quotaData[conn.id];
            const isLoading = loading[conn.id];
            const error = errors[conn.id];

          // Use table layout for all providers
          const isInactive = conn.isActive === false;
          const isCodex = conn.provider === "codex";
          const resetCreditCount = getCodexResetCreditCount(quota);
          const isResettingLimit = resettingLimitId === conn.id;
          const rowBusy = deletingId === conn.id || togglingId === conn.id || isResettingLimit;
          const rawQuotas = quota?.quotas || [];
          const visibleQuotas = filterQuotasByVisibility(conn.provider, rawQuotas, quotaVisibility);
          const hiddenQuotaRows = getHiddenQuotaRows(conn.provider, rawQuotas, quotaVisibility);

          return (
            <div
              key={conn.id}
              className={cn(
                "group flex flex-col min-w-0 rounded-ic-card transition-all overflow-hidden",
                "border",
                isInactive
                  ? "border-dashed border-border-subtle bg-surface/50 opacity-65"
                  : "border-ic-border bg-surface hover:border-primary/60",
                ""
              )}
            >
              {/* Card Header: Identity & Micro-Actions */}
              <div className="flex items-center justify-between gap-2.5 p-3 sm:p-3.5 border-b border-ic-border bg-surface-2/30">
                {/* Left: Provider Icon + Account Info */}
                <div className="flex items-center gap-2.5 min-w-0">
                  <div
                    className={cn(
                      "w-9 h-9 shrink-0 rounded-ic-control flex items-center justify-center overflow-hidden",
                      "border border-ic-border",
                      "bg-surface"
                    )}
                  >
                    <ProviderIcon
                      src={`/providers/${conn.provider}.png`}
                      alt={conn.provider}
                      size={32}
                      className="size-7 object-contain"
                      fallbackText={
                        conn.provider?.slice(0, 2).toUpperCase() || "PR"
                      }
                    />
                  </div>

                  <div className="flex flex-col min-w-0">
                    <div className="flex items-center gap-1.5">
                      <h3 className="text-xs font-bold uppercase tracking-tight text-text-main">
                        {conn.provider}
                      </h3>
                      {isInactive ? (
                        <span className="text-[9px] font-bold font-mono px-1.5 py-0.2 rounded bg-surface-2 text-text-muted border border-border-subtle">
                          OFF
                        </span>
                      ) : (
                        <span className="size-1.5 rounded-full bg-ic-success inline-block" />
                      )}
                    </div>

                    {getConnectionLabel(conn) && (
                      <p className="text-xs font-semibold text-text-main truncate max-w-[170px] sm:max-w-xs">
                        {getConnectionLabel(conn)}
                      </p>
                    )}

                    {getConnectionSecondaryLabel(conn) && (
                      <p className="text-[10px] font-mono text-text-muted truncate max-w-[170px] sm:max-w-xs">
                        {getConnectionSecondaryLabel(conn)}
                      </p>
                    )}

                    {conn.provider === "kiro" && (
                      <div className="mt-1 flex flex-wrap items-center gap-1">
                        <span className="rounded-sm bg-brand-500/10 px-1.5 py-0.5 text-[10px] font-bold text-brand-600 dark:text-brand-300 border border-brand-500/20">
                          {kiroMethodLabel(conn)}
                        </span>
                        {kiroRegion(conn) && (
                          <span className="rounded-sm bg-ic-info/10 px-1.5 py-0.5 text-[10px] font-bold text-ic-info border border-ic-info/20">
                            {kiroRegion(conn)}
                          </span>
                        )}
                        <span
                          className={cn(
                            "rounded-sm px-1.5 py-0.5 text-[10px] font-bold border",
                            isInactive
                              ? "bg-surface-2 text-text-muted border-border-subtle"
                              : conn.testStatus === "active" || conn.testStatus === "success"
                              ? "bg-ic-success/10 text-ic-success border-ic-success/20"
                              : conn.testStatus === "error" || conn.testStatus === "expired" || conn.testStatus === "unavailable"
                              ? "bg-ic-danger/10 text-ic-danger border-ic-danger/20"
                              : "bg-surface-2 text-text-muted border-border-subtle"
                          )}
                        >
                          {isInactive ? "disabled" : conn.testStatus || "unknown"}
                        </span>
                        {conn.providerSpecificData?.profileArn && (
                          <button
                            type="button"
                            onClick={() => copy(conn.providerSpecificData.profileArn, conn.id)}
                            title={conn.providerSpecificData.profileArn}
                            className="inline-flex max-w-full items-center gap-1 rounded-ic-control border border-border-subtle px-1.5 py-0.5 text-[10px] text-text-muted transition-colors hover:text-primary bg-surface hover:bg-surface-2 cursor-pointer"
                          >
                            <span className="material-symbols-outlined text-[12px]">
                              {copied === conn.id ? "check" : "content_copy"}
                            </span>
                            <code className="truncate font-mono max-w-[120px]">
                              {conn.providerSpecificData.profileArn}
                            </code>
                          </button>
                        )}
                      </div>
                    )}
                  </div>
                </div>

                <div className="shrink-0">
                  <div
                    className="inline-flex items-center"
                    title={
                      (conn.isActive ?? true)
                        ? "Disable connection"
                        : "Enable connection"
                    }
                  >
                    <Toggle
                                            checked={conn.isActive ?? true}
                      disabled={rowBusy}
                      onChange={(nextActive) =>
                        handleToggleConnectionActive(conn.id, nextActive)
                      }
                    />
                  </div>
                </div>
              </div>

              {/* Card Body: Quota Table & Status Feed */}
              <div className="p-3">
                {isLoading ? (
                  <div className="text-center py-6 text-text-muted flex flex-col items-center justify-center gap-1.5">
                    <span className="material-symbols-outlined text-[24px] animate-spin text-primary">
                      progress_activity
                    </span>
                    <span className="text-[11px] font-mono">Fetching quota...</span>
                  </div>
                ) : error ? (
                  <div className="p-3 rounded-ic-card bg-ic-danger/10 border border-ic-danger/20 text-center">
                    <span className="material-symbols-outlined text-[24px] text-ic-danger">
                      error
                    </span>
                    <p className="mt-1 text-xs text-ic-danger font-medium">{error}</p>
                  </div>
                ) : quota?.message ? (
                  <div className="text-center py-5 text-text-muted text-xs">
                    <p>{quota.message}</p>
                  </div>
                ) : (
                  <QuotaTable
                    quotas={visibleQuotas}
                    compact
                    sortMode="default"
                    showSortLabel={
                      conn.provider === "codex" && quotaSortMode !== "default"
                    }
                    onHideQuota={(quotaRow) => handleHideQuota(conn.provider, quotaRow)}
                  />
                )}
                {quota?.message && !error && !isLoading && (
                  <p className="mt-2 px-1 text-[10px] leading-relaxed text-text-muted">
                    {quota.message}
                  </p>
                )}
                {hiddenQuotaRows.length > 0 && (
                  <div className="mt-2 flex min-w-0 items-center gap-1.5 border-t border-border-subtle pt-2 text-[10px] text-text-muted">
                    <span className="material-symbols-outlined shrink-0 text-[14px]">
                      visibility_off
                    </span>
                    <span className="shrink-0 font-bold">Hidden:</span>
                    <div className="flex min-w-0 flex-1 items-center gap-1 overflow-x-auto whitespace-nowrap pb-1 custom-scrollbar">
                      {hiddenQuotaRows.map((quotaRow) => (
                        <button
                          key={getQuotaVisibilityKey(quotaRow)}
                          type="button"
                          onClick={() => handleShowQuota(conn.provider, quotaRow)}
                          className="shrink-0 rounded-ic-control border border-border-subtle bg-surface-2 px-2 py-0.5 text-[10px] font-semibold transition-colors hover:bg-surface-3 hover:text-text-main cursor-pointer"
                          title="Show this quota row"
                        >
                          {quotaRow.name}
                        </button>
                      ))}
                    </div>
                  </div>
                )}
              </div>
              {/* Card Footer: actions */}
              <div className="mt-auto flex flex-wrap items-center justify-end gap-1.5 border-t border-ic-border px-3 py-2">
                  {isCodex && (
                    <>
                      <Tooltip
                        text={
                          resetCreditCount > 0
                            ? `Use one Codex reset credit. Available: ${resetCreditCount}`
                            : "No Codex reset credits available"
                        }
                      >
                        <button
                          type="button"
                          onClick={() => setResetConfirmState({ connection: conn, resetCreditCount })}
                          disabled={resetCreditCount <= 0 || isLoading || rowBusy}
                          aria-label={
                            resetCreditCount > 0
                              ? `Use one Codex reset credit. ${resetCreditCount} available.`
                              : "No Codex reset credits available"
                          }
                          className={cn(
                            "flex h-10 sm:h-9 min-w-10 items-center justify-center gap-1 rounded-ic-control border px-2.5 text-[13px] font-bold transition-colors",
                            " ",
                            resetCreditCount > 0
                              ? "border-primary/40 bg-primary/10 text-primary hover:bg-primary/20"
                              : "border-border-subtle bg-surface text-text-muted opacity-60 cursor-not-allowed"
                          )}
                        >
                          <span className={cn("material-symbols-outlined text-[14px]", isResettingLimit ? "animate-spin" : "")}>
                            {isResettingLimit ? "progress_activity" : "restart_alt"}
                          </span>
                          <span>{resetCreditCount}</span>
                        </button>
                      </Tooltip>
                      <Tooltip text="View Codex reset credit expiry">
                        <button
                          type="button"
                          onClick={() => handleViewCodexResetCredits(conn)}
                          disabled={isLoading || rowBusy}
                          aria-label="View Codex reset credit expiry"
                          className="flex size-10 sm:size-9 items-center justify-center rounded-ic-control border border-border-subtle text-text-muted transition-colors hover:bg-surface-2 hover:text-text-main cursor-pointer"
                        >
                          <span className="material-symbols-outlined text-[19px]">schedule</span>
                        </button>
                      </Tooltip>
                    </>
                  )}
                  {AUTO_PING_SETTINGS_KEYS[conn.provider] && conn.authType === "oauth" && (
                    <Tooltip text={AUTO_PING_TOOLTIPS[conn.provider]}>
                      <button
                        type="button"
                        onClick={() => toggleAutoPing(conn.id, conn.provider, !(autoPingMaps[conn.provider]?.[conn.id] === true))}
                        aria-label="Toggle auto-ping"
                        className={cn(
                          "flex size-10 sm:size-9 items-center justify-center rounded-ic-control border transition-colors cursor-pointer",
                          autoPingMaps[conn.provider]?.[conn.id] === true
                            ? "border-primary/40 bg-primary/10 text-primary"
                            : "border-border-subtle bg-surface text-text-muted hover:text-text-main"
                        )}
                      >
                        <span className="material-symbols-outlined text-[19px]">bolt</span>
                      </button>
                    </Tooltip>
                  )}
                  <Tooltip text="Refresh quota">
                    <button
                      type="button"
                      onClick={() => refreshProvider(conn.id, conn.provider)}
                      disabled={isLoading || rowBusy}
                      aria-label="Refresh quota"
                      className="flex size-10 sm:size-9 items-center justify-center rounded-ic-control border border-border-subtle bg-surface text-text-muted hover:text-text-main hover:bg-surface-2 transition-colors cursor-pointer disabled:opacity-40"
                    >
                      <span
                        className={cn(
                          "material-symbols-outlined text-[19px]",
                          isLoading ? "animate-spin text-primary" : ""
                        )}
                      >
                        refresh
                      </span>
                    </button>
                  </Tooltip>
                  <Tooltip text="Edit connection">
                    <button
                      type="button"
                      onClick={() => {
                        setSelectedConnection(conn);
                        setShowEditModal(true);
                      }}
                      disabled={rowBusy}
                      aria-label="Edit connection"
                      className="flex size-10 sm:size-9 items-center justify-center rounded-ic-control border border-border-subtle bg-surface text-text-muted hover:text-primary hover:bg-surface-2 transition-colors cursor-pointer disabled:opacity-40"
                    >
                      <span className="material-symbols-outlined text-[19px]">
                        edit
                      </span>
                    </button>
                  </Tooltip>
                  <Tooltip text="Delete connection">
                    <button
                      type="button"
                      onClick={() => handleDeleteConnection(conn.id)}
                      disabled={rowBusy}
                      aria-label="Delete connection"
                      className="flex size-10 sm:size-9 items-center justify-center rounded-ic-control border border-border-subtle bg-surface text-text-muted hover:text-ic-danger hover:border-ic-danger/30 hover:bg-ic-danger/10 transition-colors cursor-pointer disabled:opacity-40"
                    >
                      <span
                        className={cn(
                          "material-symbols-outlined text-[19px]",
                          deletingId === conn.id ? "animate-pulse" : ""
                        )}
                      >
                        delete
                      </span>
                    </button>
                  </Tooltip>
              </div>
            </div>
          );
        })
      )}
      </div>

      {/* Pagination Footer */}
      <div className={cn(
        "rounded-ic-card p-3 sm:p-3.5 transition-all",
        "border border-ic-border",
        "bg-surface",
        ""
      )}>
        <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
          <div className="flex items-center gap-2">
            <span className="text-xs font-semibold text-text-muted">
              {connectionsPageSummary}
            </span>
          </div>

          <div className="flex flex-wrap items-center gap-2.5">
            <div className="flex items-center gap-1.5">
              <select
                value={isCustomPageSize ? "custom" : String(pageSize)}
                onChange={(event) => {
                  const nextValue = event.target.value;
                  if (nextValue === "custom") return;
                  const nextPageSize = Number.parseInt(nextValue, 10);
                  if (Number.isFinite(nextPageSize)) {
                    setPage(1);
                    setPageSize(nextPageSize);
                    setCustomPageSizeInput(String(nextPageSize));
                  }
                }}
                className={cn(
                  "h-8 rounded-ic-control px-2.5 text-xs font-bold transition-all cursor-pointer",
                  "border border-border-subtle",
                  "bg-surface-2 hover:bg-surface-3 text-text-main focus:outline-none focus:ring-1 focus:ring-primary/50"
                )}
                style={{ colorScheme: "auto" }}
                aria-label="Accounts per page"
              >
                {ACCOUNT_PAGE_SIZE_OPTIONS.map((option) => (
                  <option key={option} value={String(option)}>
                    {option} / page
                  </option>
                ))}
                <option value="custom">Custom</option>
              </select>

              {isCustomPageSize && (
                <input
                  type="number"
                  min="1"
                  max={String(ACCOUNT_PAGE_SIZE_MAX)}
                  inputMode="numeric"
                  value={customPageSizeInput}
                  onChange={(event) => setCustomPageSizeInput(event.target.value)}
                  onBlur={() => {
                    const parsedValue = Number.parseInt(customPageSizeInput, 10);
                    if (!Number.isFinite(parsedValue)) {
                      setCustomPageSizeInput(String(pageSize));
                      return;
                    }
                    const nextPageSize = Math.min(ACCOUNT_PAGE_SIZE_MAX, Math.max(1, parsedValue));
                    setPage(1);
                    setPageSize(nextPageSize);
                    setCustomPageSizeInput(String(nextPageSize));
                  }}
                  onKeyDown={(event) => {
                    if (event.key !== "Enter") return;
                    const parsedValue = Number.parseInt(customPageSizeInput, 10);
                    if (!Number.isFinite(parsedValue)) {
                      setCustomPageSizeInput(String(pageSize));
                      return;
                    }
                    const nextPageSize = Math.min(ACCOUNT_PAGE_SIZE_MAX, Math.max(1, parsedValue));
                    setPage(1);
                    setPageSize(nextPageSize);
                    setCustomPageSizeInput(String(nextPageSize));
                  }}
                  className={cn(
                    "h-8 w-18 rounded-ic-control px-2 text-xs font-mono font-bold transition-all",
                    "border border-border-subtle",
                    "bg-surface-2 text-text-main focus:outline-none focus:border-primary"
                  )}
                  aria-label="Custom accounts per page"
                  placeholder="Custom"
                />
              )}
            </div>

            <div className="flex items-center gap-1">
              <span className="text-xs font-mono font-bold text-text-muted px-2">
                Page {pagination.page} / {pagination.totalPages}
              </span>

              <button
                type="button"
                onClick={() => setPage(1)}
                disabled={
                  pagination.page <= 1 || connectionsLoading || refreshingAll
                }
                className={cn(
                  "flex h-8 items-center rounded-ic-control px-2.5 text-xs font-bold transition-all cursor-pointer",
                  "border border-border-subtle",
                  "bg-surface-2 hover:bg-surface-3 text-text-main disabled:cursor-not-allowed disabled:opacity-40",
                  " "
                )}
              >
                First
              </button>
              <button
                type="button"
                onClick={() =>
                  setPage((currentPage) => Math.max(1, currentPage - 1))
                }
                disabled={
                  pagination.page <= 1 || connectionsLoading || refreshingAll
                }
                className={cn(
                  "flex h-8 w-8 items-center justify-center rounded-ic-control transition-all cursor-pointer",
                  "border border-border-subtle",
                  "bg-surface-2 hover:bg-surface-3 text-text-main disabled:cursor-not-allowed disabled:opacity-40",
                  " "
                )}
                aria-label="Previous accounts page"
              >
                <span className="material-symbols-outlined text-[16px]">
                  chevron_left
                </span>
              </button>
              <button
                type="button"
                onClick={() =>
                  setPage((currentPage) =>
                    Math.min(pagination.totalPages, currentPage + 1),
                  )
                }
                disabled={
                  pagination.page >= pagination.totalPages ||
                  connectionsLoading ||
                  refreshingAll
                }
                className={cn(
                  "flex h-8 w-8 items-center justify-center rounded-ic-control transition-all cursor-pointer",
                  "border border-border-subtle",
                  "bg-surface-2 hover:bg-surface-3 text-text-main disabled:cursor-not-allowed disabled:opacity-40",
                  " "
                )}
                aria-label="Next accounts page"
              >
                <span className="material-symbols-outlined text-[16px]">
                  chevron_right
                </span>
              </button>
              <button
                type="button"
                onClick={() => setPage(pagination.totalPages)}
                disabled={
                  pagination.page >= pagination.totalPages ||
                  connectionsLoading ||
                  refreshingAll
                }
                className={cn(
                  "flex h-8 items-center rounded-ic-control px-2.5 text-xs font-bold transition-all cursor-pointer",
                  "border border-border-subtle",
                  "bg-surface-2 hover:bg-surface-3 text-text-main disabled:cursor-not-allowed disabled:opacity-40",
                  " "
                )}
              >
                Last
              </button>
            </div>
          </div>
        </div>
      </div>

      <ConfirmModal
        isOpen={Boolean(resetConfirmState)}
        onClose={() => {
          if (!resettingLimitId) setResetConfirmState(null);
        }}
        onConfirm={async () => {
          const connection = resetConfirmState?.connection;
          if (!connection) return;
          await handleResetCodexLimit(connection.id, connection.provider);
          setResetConfirmState(null);
        }}
        title="Reset Codex limit?"
        message={`Use 1 Codex reset credit for ${getConnectionLabel(resetConfirmState?.connection || {}) || "this account"}. This cannot be undone. Remaining credits: ${resetConfirmState?.resetCreditCount ?? 0}.`}
        confirmText="Reset limit"
        cancelText="Cancel"
        variant="danger"
        loading={Boolean(resettingLimitId)}
      />

      {resetCreditsState && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 px-4 backdrop-blur-sm">
          <div className="w-full max-w-2xl overflow-hidden rounded-sm border border-ic-border bg-ic-surface shadow-2xl ring-1 ring-black/10 dark:ring-white/10">
            <div className="flex items-start justify-between gap-3 border-b border-ic-border bg-ic-surface-2 px-4 py-3 dark:bg-white/[0.04]">
              <div className="min-w-0">
                <h3 className="text-base font-semibold text-text-primary">Codex Reset Credit Expiry</h3>
                <p className="mt-0.5 truncate text-xs text-text-muted">
                  {getConnectionLabel(resetCreditsState.connection) || "Codex account"}
                </p>
              </div>
              <button
                type="button"
                onClick={() => setResetCreditsState(null)}
                className="flex h-8 w-8 items-center justify-center rounded-sm text-text-muted transition-colors hover:bg-ic-surface-2 hover:text-text-primary "
                aria-label="Close reset credit expiry modal"
              >
                <span className="material-symbols-outlined text-[18px]">close</span>
              </button>
            </div>

            <div className="max-h-[70vh] overflow-auto bg-ic-surface p-4 ">
              {resetCreditsState.loading ? (
                <div className="flex items-center justify-center gap-2 py-10 text-sm text-text-muted">
                  <span className="material-symbols-outlined animate-spin text-[20px]">progress_activity</span>
                  Loading reset credits...
                </div>
              ) : resetCreditsState.error ? (
                <div className="rounded-sm border border-ic-danger/20 bg-ic-danger/10 px-3 py-2 text-sm text-ic-danger">
                  {resetCreditsState.error}
                </div>
              ) : resetCreditsState.data?.credits?.length ? (
                <div className="space-y-3">
                  <div className="flex items-center justify-between rounded-sm border border-ic-border bg-ic-surface-2 px-3 py-2 text-xs text-text-muted dark:bg-white/[0.03]">
                    <span>{resetCreditsState.data.credits.length} reset credit{resetCreditsState.data.credits.length === 1 ? "" : "s"}</span>
                    <span>{resetCreditsState.data.availableCount ?? 0} available</span>
                  </div>
                  <div className="overflow-x-auto rounded-sm border border-ic-border">
                    <table className="w-full min-w-[560px] text-left text-sm">
                      <thead className="bg-ic-surface-2 text-xs text-text-muted dark:bg-white/[0.04]">
                        <tr>
                          <th className="px-3 py-2 font-medium">Status</th>
                          <th className="px-3 py-2 font-medium">Granted At</th>
                          <th className="px-3 py-2 font-medium">Expires At</th>
                          <th className="px-3 py-2 font-medium">Remaining</th>
                        </tr>
                      </thead>
                      <tbody>
                        {resetCreditsState.data.credits.map((credit, index) => (
                          <tr key={`${credit.status}-${credit.expiresAt || index}`} className="border-t border-ic-border">
                            <td className="px-3 py-2">
                              <span className="rounded-sm bg-primary/10 px-2 py-0.5 text-xs font-medium text-primary">
                                {credit.status || "unknown"}
                              </span>
                            </td>
                            <td className="px-3 py-2 text-text-muted">{formatCreditDate(credit.grantedAt)}</td>
                            <td className="px-3 py-2 text-text-primary">{formatCreditDate(credit.expiresAt)}</td>
                            <td className="px-3 py-2 font-medium text-text-primary">{formatTimeRemaining(credit.expiresAt)}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                </div>
              ) : (
                <div className="rounded-sm border border-ic-border bg-ic-surface-2 px-3 py-8 text-center text-sm text-text-muted dark:bg-white/[0.03]">
                  No reset credit details returned for this account.
                </div>
              )}
            </div>
          </div>
        </div>
      )}

      <EditConnectionModal
        isOpen={showEditModal}
        connection={selectedConnection}
        proxyPools={proxyPools}
        onSave={handleUpdateConnection}
        onClose={() => {
          setShowEditModal(false);
          setSelectedConnection(null);
        }}
      />
    </div>
  );
}
