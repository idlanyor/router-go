import { Link } from "react-router-dom";
import { useState, useEffect, useMemo } from "react";
import PropTypes from "prop-types";
import { cn } from "@/shared/utils/cn";
import { CardSkeleton, Badge, Button, Toggle, Modal } from "@/shared/components";
import ProviderIcon from "@/shared/components/ProviderIcon";
import { getProviderIconSrc } from "@/shared/utils/providerIcon";
import { OAUTH_PROVIDERS, APIKEY_PROVIDERS } from "@/shared/constants/config";
import {
  FREE_PROVIDERS,
  FREE_TIER_PROVIDERS,
  WEB_COOKIE_PROVIDERS,
  OPENAI_COMPATIBLE_PREFIX,
  ANTHROPIC_COMPATIBLE_PREFIX,
} from "@/shared/constants/providers";
import { getErrorCode, getRelativeTime } from "@/shared/utils";
import { useNotificationStore } from "@/store/notificationStore";
import { useHeaderSearchStore } from "@/store/headerSearchStore";
import ModelAvailabilityBadge from "./components/ModelAvailabilityBadge";
import AddCompatibleModal from "./components/AddCompatibleModal";
import { STATUS_FILTER_OPTIONS, matchesStatusFilter } from "./utils";

function getStatusDisplay(connected, error, errorCode) {
  const parts = [];
  if (connected > 0) parts.push(<Badge key="ok" size="sm" variant="success" dot>{connected} connected</Badge>);
  if (error > 0) parts.push(<Badge key="err" size="sm" variant="danger" dot>{errorCode ? `${error} error · ${errorCode}` : `${error} error`}</Badge>);
  if (parts.length === 0) return <span className="text-xs text-ic-muted">Not connected</span>;
  return parts;
}

function getConnectionErrorTag(connection) {
  if (!connection) return null;

  const explicitType = connection.lastErrorType;
  if (explicitType === "runtime_error") return "RUNTIME";
  if (
    explicitType === "upstream_auth_error" ||
    explicitType === "auth_missing" ||
    explicitType === "token_refresh_failed" ||
    explicitType === "token_expired"
  )
    return "AUTH";
  if (explicitType === "upstream_rate_limited") return "429";
  if (explicitType === "upstream_unavailable") return "5XX";
  if (explicitType === "network_error") return "NET";

  const numericCode = Number(connection.errorCode);
  if (Number.isFinite(numericCode) && numericCode >= 400)
    return String(numericCode);

  const fromMessage = getErrorCode(connection.lastError);
  if (fromMessage === "401" || fromMessage === "403") return "AUTH";
  if (fromMessage && fromMessage !== "ERR") return fromMessage;

  const msg = (connection.lastError || "").toLowerCase();
  if (
    msg.includes("runtime") ||
    msg.includes("not runnable") ||
    msg.includes("not installed")
  )
    return "RUNTIME";
  if (
    msg.includes("invalid api key") ||
    msg.includes("token invalid") ||
    msg.includes("revoked") ||
    msg.includes("unauthorized")
  )
    return "AUTH";

  return "ERR";
}

const APIKEY_INITIAL_VISIBLE = 20;

export default function ProvidersPage() {
  const [connections, setConnections] = useState([]);
  const [providerNodes, setProviderNodes] = useState([]);
  const [loading, setLoading] = useState(true);
  const [showAllApikey, setShowAllApikey] = useState(false);
  const [showAddCompatibleModal, setShowAddCompatibleModal] = useState(false);
  const [showAddAnthropicCompatibleModal, setShowAddAnthropicCompatibleModal] =
    useState(false);
  const [testingMode, setTestingMode] = useState(null);
  const [testResults, setTestResults] = useState(null);
  const [statusFilter, setStatusFilter] = useState("all");
  const [categoryTab, setCategoryTab] = useState("all");

  const summaryMetrics = useMemo(() => {
    let connectedAccounts = 0;
    let errorAccounts = 0;
    let disabledAccounts = 0;
    connections.forEach((c) => {
      if (c.isActive === false) {
        disabledAccounts++;
      } else if (c.testStatus === "active" || c.testStatus === "success") {
        connectedAccounts++;
      } else if (
        c.testStatus === "error" ||
        c.testStatus === "expired" ||
        c.testStatus === "unavailable"
      ) {
        errorAccounts++;
      }
    });
    return {
      totalConnections: connections.length,
      connectedAccounts,
      errorAccounts,
      disabledAccounts,
    };
  }, [connections]);

  const notify = useNotificationStore();
  const searchQuery = useHeaderSearchStore((s) => s.query);
  const registerSearch = useHeaderSearchStore((s) => s.register);
  const unregisterSearch = useHeaderSearchStore((s) => s.unregister);

  useEffect(() => {
    registerSearch("Search providers...");
    return () => unregisterSearch();
  }, [registerSearch, unregisterSearch]);

  const matchSearch = (name) => {
    if (!searchQuery.trim()) return true;
    if (!name) return false;
    return name.toLowerCase().includes(searchQuery.trim().toLowerCase());
  };

  const sortByPriority = (entries, authType) =>
    [...entries].sort(([ka, a], [kb, b]) => {
      const pa = a.priority ?? 999;
      const pb = b.priority ?? 999;
      if (pa !== pb) return pa - pb;
      const sa = getProviderStats(ka, authType);
      const sb = getProviderStats(kb, authType);
      const ca = sa.connected > 0 ? 1 : 0;
      const cb = sb.connected > 0 ? 1 : 0;
      if (ca !== cb) return cb - ca;
      return (a.name || "").localeCompare(b.name || "");
    });

  const sortItemsByPriority = (items, authType) =>
    [...items].sort((a, b) => {
      const pa = a.priority ?? 999;
      const pb = b.priority ?? 999;
      if (pa !== pb) return pa - pb;
      const sa = getProviderStats(a.id, authType);
      const sb = getProviderStats(b.id, authType);
      const ca = sa.connected > 0 ? 1 : 0;
      const cb = sb.connected > 0 ? 1 : 0;
      if (ca !== cb) return cb - ca;
      return (a.name || "").localeCompare(b.name || "");
    });

  useEffect(() => {
    const fetchData = async () => {
      try {
        const [connectionsRes, nodesRes] = await Promise.all([
          fetch("/api/providers"),
          fetch("/api/provider-nodes"),
        ]);
        const connectionsData = await connectionsRes.json();
        const nodesData = await nodesRes.json();
        if (connectionsRes.ok)
          setConnections(connectionsData.connections || []);
        if (nodesRes.ok) setProviderNodes(nodesData.nodes || []);
      } catch (error) {
        console.log("Error fetching data:", error);
      } finally {
        setLoading(false);
      }
    };
    fetchData();
  }, []);

  const getProviderStats = (providerId, authType) => {
    const authTypes = Array.isArray(authType) ? authType : [authType];
    const providerConnections = connections.filter(
      (c) => c.provider === providerId && authTypes.includes(c.authType),
    );

    const getEffectiveStatus = (conn) => {
      const isCooldown = Object.entries(conn).some(
        ([k, v]) =>
          k.startsWith("modelLock_") && v && new Date(v).getTime() > Date.now(),
      );
      return conn.testStatus === "unavailable" && !isCooldown
        ? "active"
        : conn.testStatus;
    };

    const connected = providerConnections.filter((c) => {
      const status = getEffectiveStatus(c);
      return status === "active" || status === "success";
    }).length;

    const errorConns = providerConnections.filter((c) => {
      const status = getEffectiveStatus(c);
      return (
        status === "error" || status === "expired" || status === "unavailable"
      );
    });

    const error = errorConns.length;
    const total = providerConnections.length;
    const allDisabled =
      total > 0 && providerConnections.every((c) => c.isActive === false);

    const latestError = errorConns.sort(
      (a, b) => new Date(b.lastErrorAt || 0) - new Date(a.lastErrorAt || 0),
    )[0];
    const errorCode = latestError ? getConnectionErrorTag(latestError) : null;
    const errorTime = latestError?.lastErrorAt
      ? getRelativeTime(latestError.lastErrorAt)
      : null;

    return { connected, error, total, errorCode, errorTime, allDisabled };
  };

  const matchStatus = (stats, isNoAuth) =>
    matchesStatusFilter(statusFilter, stats, isNoAuth);

  // Toggle all connections for a provider on/off. authType may be a single
  // string or an array (kiro counts oauth + api_key/apikey together).
  const handleToggleProvider = async (providerId, authType, newActive) => {
    const authTypes = Array.isArray(authType) ? authType : [authType];
    const matches = (c) =>
      c.provider === providerId && authTypes.includes(c.authType);
    const providerConns = connections.filter(matches);
    setConnections((prev) =>
      prev.map((c) => (matches(c) ? { ...c, isActive: newActive } : c)),
    );
    await Promise.allSettled(
      providerConns.map((c) =>
        fetch(`/api/providers/${c.id}`, {
          method: "PUT",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ isActive: newActive }),
        }),
      ),
    );
  };

  const handleBatchTest = async (mode, providerId = null) => {
    if (testingMode) return;
    setTestingMode(mode === "provider" ? providerId : mode);
    setTestResults(null);
    try {
      const res = await fetch("/api/providers/test-batch", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ mode, providerId }),
      });
      const data = await res.json();
      setTestResults(data);
      if (data.summary) {
        const { passed, failed, total } = data.summary;
        if (failed === 0) notify.success(`All ${total} tests passed`);
        else notify.warning(`${passed}/${total} passed, ${failed} failed`);
      }
    } catch (error) {
      setTestResults({ error: "Test request failed" });
      notify.error("Provider test failed");
    } finally {
      setTestingMode(null);
    }
  };

  const compatibleProviders = providerNodes
    .filter((node) => node.type === "openai-compatible")
    .map((node) => ({
      id: node.id,
      name: node.name || "OpenAI Compatible",
      color: "#10A37F",
      textIcon: "OC",
      apiType: node.apiType,
    }))
    .filter(
      (p) => matchSearch(p.name) && matchStatus(getProviderStats(p.id, "apikey")),
    );

  const anthropicCompatibleProviders = providerNodes
    .filter((node) => node.type === "anthropic-compatible")
    .map((node) => ({
      id: node.id,
      name: node.name || "Anthropic Compatible",
      color: "#D97757",
      textIcon: "AC",
    }))
    .filter(
      (p) => matchSearch(p.name) && matchStatus(getProviderStats(p.id, "apikey")),
    );

  // Dual-auth providers (oauth + apikey) store API keys as authType "apikey"
  // (and sometimes "api_key"). Card stats must count both so totals match detail.
  // kiro has no authModes in registry but accepts both (headless uses "api_key").
  const dualAuthTypes = (info, key) => {
    if (key === "kiro") return ["oauth", "apikey", "api_key"];
    const modes = info?.authModes;
    // Free-tier and API-key providers default to supporting apikey even when the
    // registry entry omits authModes (e.g. cloudflare-ai, byteplus, ollama,
    // vertex) — otherwise their apikey connections are invisible on the grid card.
    if (!Array.isArray(modes)) {
      return key in FREE_TIER_PROVIDERS || key in APIKEY_PROVIDERS
        ? ["oauth", "apikey", "api_key"]
        : "oauth";
    }
    if (!modes.includes("apikey")) return "oauth";
    return ["oauth", "apikey", "api_key"];
  };

  const oauthEntries = sortByPriority(
    Object.entries(OAUTH_PROVIDERS).filter(
      ([key, info]) =>
        !info.hidden &&
        matchSearch(info.name) &&
        matchStatus(getProviderStats(key, dualAuthTypes(info, key)), info.noAuth),
    ),
    "oauth",
  );
  const freeEntries = Object.entries(FREE_PROVIDERS)
    .filter(
      ([key, info]) =>
        !info.hidden &&
        matchSearch(info.name) &&
        matchStatus(getProviderStats(key, dualAuthTypes(info, key)), info.noAuth),
    )
    .sort(([, a], [, b]) => (b.noAuth ? 1 : 0) - (a.noAuth ? 1 : 0));
  // Free Tier cards may be oauth-only (e.g. kimchi) or dual-auth, so count via
  // dualAuthTypes per provider instead of a fixed "apikey" — otherwise oauth
  // connections are invisible here (mismatch with the detail page).
  const freeTierEntries = Object.entries(FREE_TIER_PROVIDERS)
    .filter(
      ([key, info]) =>
        !info.hidden &&
        matchSearch(info.name) &&
        (info.serviceKinds ?? ["llm"]).includes("llm") &&
        matchStatus(getProviderStats(key, dualAuthTypes(info, key)), info.noAuth),
    )
    .sort(([ka, a], [kb, b]) => {
      const pa = a.priority ?? 999;
      const pb = b.priority ?? 999;
      if (pa !== pb) return pa - pb;
      const noAuthDiff = (b.noAuth ? 1 : 0) - (a.noAuth ? 1 : 0);
      if (noAuthDiff !== 0) return noAuthDiff;
      const ca = getProviderStats(ka, dualAuthTypes(a, ka)).connected > 0 ? 0 : 1;
      const cb = getProviderStats(kb, dualAuthTypes(b, kb)).connected > 0 ? 0 : 1;
      if (ca !== cb) return ca - cb;
      return (a.name || "").localeCompare(b.name || "");
    });
  // API Key: connected providers first, then alphabetical by name
  const apikeyEntries = Object.entries(APIKEY_PROVIDERS)
    .filter(
      ([key, info]) =>
        !info.hidden &&
        (info.serviceKinds ?? ["llm"]).includes("llm") &&
        matchSearch(info.name) &&
        matchStatus(getProviderStats(key, "apikey"), info.noAuth),
    )
    .sort(([ka, a], [kb, b]) => {
      const ca = getProviderStats(ka, "apikey").total > 0 ? 0 : 1;
      const cb = getProviderStats(kb, "apikey").total > 0 ? 0 : 1;
      if (ca !== cb) return ca - cb;
      return (a.name || "").localeCompare(b.name || "");
    });
  const isApikeySearching = !!searchQuery.trim() || statusFilter !== "all";
  const visibleApikeyEntries =
    isApikeySearching || showAllApikey
      ? apikeyEntries
      : apikeyEntries.slice(0, APIKEY_INITIAL_VISIBLE);
  const hiddenApikeyCount = apikeyEntries.length - APIKEY_INITIAL_VISIBLE;

  if (loading) {
    return (
      <div className="flex flex-col gap-4">
        <CardSkeleton />
        <CardSkeleton />
      </div>
    );
  }

  const hasAnyResult =
    oauthEntries.length > 0 ||
    freeEntries.length > 0 ||
    freeTierEntries.length > 0 ||
    apikeyEntries.length > 0 ||
    compatibleProviders.length > 0 ||
    anthropicCompatibleProviders.length > 0;

  const customCount = compatibleProviders.length + anthropicCompatibleProviders.length;
  const categories = [
    { id: "all", label: "All", count: oauthEntries.length + apikeyEntries.length + customCount + freeEntries.length + freeTierEntries.length },
    { id: "oauth", label: "OAuth", count: oauthEntries.length },
    { id: "compatible", label: "Custom", count: customCount },
    { id: "apikey", label: "API keys", count: apikeyEntries.length },
    { id: "free", label: "Free", count: freeEntries.length + freeTierEntries.length },
  ];
  const { connectedAccounts, errorAccounts, totalConnections } = summaryMetrics;
  const idleAccounts = Math.max(0, totalConnections - connectedAccounts - errorAccounts);
  const pct = (n) => (totalConnections > 0 ? `${(n / totalConnections) * 100}%` : "0%");

  const testButton = (mode, label) => (
    <Button
      size="sm"
      variant="outline"
      icon={testingMode === mode ? "progress_activity" : "play_arrow"}
      className={testingMode === mode ? "[&>span:first-child]:animate-spin" : ""}
      disabled={!!testingMode}
      onClick={() => handleBatchTest(mode)}
      aria-label={`Test all ${label} connections`}
    >
      {testingMode === mode ? "Testing…" : "Test all"}
    </Button>
  );

  return (
    <div className="flex min-w-0 flex-col gap-5 lg:gap-7">
      {/* ── Fleet health ── */}
      <section className="rounded-ic-card border border-ic-border bg-ic-surface p-4 sm:p-5">
        <div className="flex flex-wrap items-end justify-between gap-x-6 gap-y-3">
          <div>
            <p className="text-xs font-bold text-ic-muted">Accounts routed</p>
            <p className="font-display text-3xl font-bold text-ic-ink leading-tight">{totalConnections}</p>
          </div>
          <dl className="flex gap-5 sm:gap-8">
            <div>
              <dt className="text-xs text-ic-muted">Healthy</dt>
              <dd className="text-lg font-bold text-ic-success">{connectedAccounts}</dd>
            </div>
            <div>
              <dt className="text-xs text-ic-muted">Errors</dt>
              <dd className={cn("text-lg font-bold", errorAccounts > 0 ? "text-ic-danger" : "text-ic-ink")}>{errorAccounts}</dd>
            </div>
            <div>
              <dt className="text-xs text-ic-muted">Custom</dt>
              <dd className="text-lg font-bold text-ic-ink">{customCount}</dd>
            </div>
          </dl>
        </div>
        <div className="mt-4 flex h-2.5 overflow-hidden rounded-full bg-ic-surface-3" role="img" aria-label={`${connectedAccounts} healthy, ${errorAccounts} with errors, ${idleAccounts} idle`}>
          <span className="bg-ic-success" style={{ width: pct(connectedAccounts) }} />
          <span className="bg-ic-danger" style={{ width: pct(errorAccounts) }} />
        </div>
      </section>

      {/* ── Filters ── */}
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div role="tablist" aria-label="Provider category" className="-mx-4 px-4 sm:mx-0 sm:px-0 flex gap-2 overflow-x-auto no-scrollbar">
          {categories.map((tab) => {
            const active = categoryTab === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                role="tab"
                aria-selected={active}
                onClick={() => setCategoryTab(tab.id)}
                className={cn(
                  "inline-flex shrink-0 items-center gap-2 h-10 px-4 rounded-sm border text-[13px] font-bold transition-colors",
                  active ? "border-ic-brand bg-ic-brand text-white" : "border-ic-border-strong bg-ic-surface text-ic-ink-soft hover:bg-ic-surface-2"
                )}
              >
                {tab.label}
                <span className={cn("text-[11px] tabular-nums", active ? "text-violet-100" : "text-ic-muted")}>{tab.count}</span>
              </button>
            );
          })}
        </div>
        <label className="flex items-center gap-2 shrink-0">
          <span className="text-[13px] font-semibold text-ic-muted">Status</span>
          <select
            value={statusFilter}
            onChange={(e) => setStatusFilter(e.target.value)}
            className="h-10 rounded-sm border border-ic-border-strong bg-ic-surface px-4 text-[13px] font-bold text-ic-ink focus:outline-none focus:ring-2 focus:ring-ic-brand/25"
            aria-label="Filter providers by connection status"
          >
            {STATUS_FILTER_OPTIONS.map((option) => (
              <option key={option.value} value={option.value}>{option.label}</option>
            ))}
          </select>
        </label>
      </div>

      {!hasAnyResult && (
        <div className="flex flex-col items-center text-center rounded-ic-card border border-dashed border-ic-border-strong bg-ic-surface px-6 py-12">
          <span className="material-symbols-outlined text-[36px] text-ic-muted mb-2">search_off</span>
          <p className="text-sm font-bold text-ic-ink">No providers match</p>
          <p className="text-[13px] text-ic-muted mt-1">Try another search or category.</p>
        </div>
      )}

      {/* ── Custom endpoints ── */}
      {(categoryTab === "all" || categoryTab === "compatible") && (
        <ProviderGroup
          title="Custom endpoints"
          hint="Your own OpenAI- or Anthropic-compatible base URLs"
          count={customCount}
          actions={
            <>
              <Button size="sm" variant="outline" icon="add" onClick={() => setShowAddAnthropicCompatibleModal(true)}>Anthropic</Button>
              <Button size="sm" icon="add" onClick={() => setShowAddCompatibleModal(true)}>OpenAI</Button>
            </>
          }
          empty={customCount === 0 ? "No custom endpoints yet. Add an OpenAI or Anthropic compatible base URL." : null}
        >
          {[...compatibleProviders, ...anthropicCompatibleProviders].map((info) => (
            <ApiKeyProviderCard
              key={info.id}
              providerId={info.id}
              provider={info}
              stats={getProviderStats(info.id, "apikey")}
              authType="compatible"
              onToggle={(active) => handleToggleProvider(info.id, "apikey", active)}
            />
          ))}
        </ProviderGroup>
      )}

      {/* ── OAuth ── */}
      {(categoryTab === "all" || categoryTab === "oauth") && oauthEntries.length > 0 && (
        <ProviderGroup
          title="Subscription accounts"
          hint="Sign in once; tokens refresh automatically"
          count={oauthEntries.length}
          actions={<><ModelAvailabilityBadge />{testButton("oauth", "OAuth")}</>}
        >
          {oauthEntries.map(([key, info]) => {
            const authTypes = dualAuthTypes(info, key);
            return (
              <ProviderCard
                key={key}
                providerId={key}
                provider={info}
                stats={getProviderStats(key, authTypes)}
                authType="oauth"
                onToggle={(active) => handleToggleProvider(key, authTypes, active)}
              />
            );
          })}
        </ProviderGroup>
      )}

      {/* ── Free ── */}
      {(categoryTab === "all" || categoryTab === "free") && (freeEntries.length > 0 || freeTierEntries.length > 0) && (
        <ProviderGroup
          title="Free tier"
          hint="No-cost providers and free quotas"
          count={freeEntries.length + freeTierEntries.length}
          actions={testButton("free", "free")}
        >
          {freeEntries.map(([key, info]) => {
            // Dual-auth (e.g. kiro): count/toggle oauth + apikey/api_key so the
            // card total matches the provider detail page.
            const freeAuthTypes = dualAuthTypes(info, key);
            return (
              <ProviderCard
                key={key}
                providerId={key}
                provider={info}
                stats={getProviderStats(key, freeAuthTypes)}
                authType="free"
                onToggle={(active) => handleToggleProvider(key, freeAuthTypes, active)}
              />
            );
          })}
          {freeTierEntries.map(([key, info]) => {
            const freeAuthTypes = dualAuthTypes(info, key);
            return (
              <ApiKeyProviderCard
                key={key}
                providerId={key}
                provider={info}
                stats={getProviderStats(key, freeAuthTypes)}
                authType={Array.isArray(freeAuthTypes) ? (freeAuthTypes[0] ?? "apikey") : freeAuthTypes}
                onToggle={(active) => handleToggleProvider(key, freeAuthTypes, active)}
              />
            );
          })}
        </ProviderGroup>
      )}

      {/* ── API key providers ── */}
      {(categoryTab === "all" || categoryTab === "apikey") && apikeyEntries.length > 0 && (
        <ProviderGroup
          title="API key providers"
          hint="Paste a key from the provider's console"
          count={apikeyEntries.length}
          actions={testButton("apikey", "API key")}
          footer={!isApikeySearching && !showAllApikey && hiddenApikeyCount > 0 ? (
            <button
              type="button"
              onClick={() => setShowAllApikey(true)}
              className="flex w-full items-center justify-center gap-2 h-12 text-sm font-bold text-ic-brand-text hover:bg-ic-surface-2"
            >
              Show all {apikeyEntries.length}
              <span className="text-ic-muted font-semibold">(+{hiddenApikeyCount})</span>
              <span className="material-symbols-outlined text-[20px]">expand_more</span>
            </button>
          ) : null}
        >
          {visibleApikeyEntries.map(([key, info]) => (
            <ApiKeyProviderCard
              key={key}
              providerId={key}
              provider={info}
              stats={getProviderStats(key, "apikey")}
              authType="apikey"
              onToggle={(active) => handleToggleProvider(key, "apikey", active)}
            />
          ))}
        </ProviderGroup>
      )}

      <AddCompatibleModal
        variant="openai"
        isOpen={showAddCompatibleModal}
        onClose={() => setShowAddCompatibleModal(false)}
        onCreated={(node) => {
          setProviderNodes((prev) => [...prev, node]);
          setShowAddCompatibleModal(false);
        }}
      />
      <AddCompatibleModal
        variant="anthropic"
        isOpen={showAddAnthropicCompatibleModal}
        onClose={() => setShowAddAnthropicCompatibleModal(false)}
        onCreated={(node) => {
          setProviderNodes((prev) => [...prev, node]);
          setShowAddAnthropicCompatibleModal(false);
        }}
      />

      <Modal isOpen={!!testResults} onClose={() => setTestResults(null)} title="Test results" size="lg">
        {testResults && <ProviderTestResultsView results={testResults} />}
      </Modal>
    </div>
  );
}

function ProviderGroup({ title, hint, count, actions, children, empty, footer }) {
  return (
    <section className="flex flex-col gap-3">
      <div className="flex flex-wrap items-end justify-between gap-x-4 gap-y-2">
        <div className="min-w-0">
          <h2 className="text-lg font-bold text-ic-ink">
            {title} <span className="text-sm font-semibold text-ic-muted tabular-nums">{count}</span>
          </h2>
          {hint && <p className="text-[13px] text-ic-muted">{hint}</p>}
        </div>
        {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
      </div>
      {empty ? (
        <div className="flex items-center gap-3 rounded-ic-card border border-dashed border-ic-border-strong bg-ic-surface px-4 py-5 text-[13px] text-ic-muted">
          <span className="material-symbols-outlined text-ic-brand-text">add_link</span>
          {empty}
        </div>
      ) : (
        <div className="overflow-hidden rounded-ic-card border border-ic-border bg-ic-surface">
          <ul className="grid md:grid-cols-2 2xl:grid-cols-3 [&>li]:border-b [&>li]:border-ic-border md:[&>li:nth-child(odd)]:border-r 2xl:[&>li]:border-r-0 2xl:[&>li:not(:nth-child(3n))]:border-r -mb-px">
            {children}
          </ul>
          {footer && <div className="border-t border-ic-border">{footer}</div>}
        </div>
      )}
    </section>
  );
}


function ProviderRow({ providerId, provider, iconSrc, stats, onToggle, extraBadges, statusOverride }) {
  const { connected, error, errorCode, errorTime, allDisabled } = stats;
  return (
    <li className="relative min-w-0">
      <Link
        to={`/dashboard/providers/${providerId}`}
        className={cn("flex items-center gap-3 min-h-[72px] pl-4 pr-3 py-3 transition-colors hover:bg-ic-surface-2", allDisabled && "opacity-60")}
      >
        <span
          className="grid place-items-center size-11 shrink-0 rounded-ic-control border border-ic-border overflow-hidden"
          style={{ backgroundColor: `${provider.color?.length > 7 ? provider.color : (provider.color || "#0284c7") + "14"}` }}
        >
          <ProviderIcon
            src={iconSrc}
            alt=""
            size={30}
            className="object-contain max-w-[28px] max-h-[28px]"
            fallbackText={provider.textIcon || provider.id.slice(0, 2).toUpperCase()}
            fallbackColor={provider.color}
          />
        </span>
        <span className="min-w-0 flex-1">
          <span className="block truncate text-[15px] font-bold text-ic-ink">{provider.name}</span>
          <span className="mt-1 flex min-w-0 flex-wrap items-center gap-1.5">
            {allDisabled ? <Badge size="sm" icon="pause_circle">Disabled</Badge> : (statusOverride || getStatusDisplay(connected, error, errorCode))}
            {!allDisabled && extraBadges}
            {!allDisabled && errorTime && <span className="text-[11px] text-ic-muted">{errorTime}</span>}
          </span>
        </span>
        {/* room for the toggle, which sits outside the link */}
        {stats.total > 0 ? <span className="w-12 shrink-0" aria-hidden="true" /> : (
          <span className="material-symbols-outlined text-[20px] text-ic-muted">chevron_right</span>
        )}
      </Link>
      {stats.total > 0 && (
        <span className="absolute right-3 top-1/2 -translate-y-1/2">
          <Toggle
            size="sm"
            checked={!allDisabled}
            onChange={(next) => onToggle(next)}
            label={undefined}
          />
        </span>
      )}
    </li>
  );
}

function ProviderCard({ providerId, provider, stats, onToggle }) {
  return (
    <ProviderRow
      providerId={providerId}
      provider={provider}
      iconSrc={`/providers/${provider.id}.png`}
      stats={stats}
      onToggle={onToggle}
      statusOverride={provider.noAuth ? <Badge size="sm" variant="success" dot>Ready</Badge> : null}
    />
  );
}

ProviderCard.propTypes = {
  providerId: PropTypes.string.isRequired,
  provider: PropTypes.shape({
    id: PropTypes.string.isRequired,
    name: PropTypes.string.isRequired,
    color: PropTypes.string,
    textIcon: PropTypes.string,
  }).isRequired,
  stats: PropTypes.shape({
    connected: PropTypes.number,
    error: PropTypes.number,
    errorCode: PropTypes.string,
    errorTime: PropTypes.string,
  }).isRequired,
  authType: PropTypes.string,
  onToggle: PropTypes.func,
};

function ApiKeyProviderCard({ providerId, provider, stats, onToggle }) {
  const isCompatible = providerId.startsWith(OPENAI_COMPATIBLE_PREFIX);
  const isAnthropicCompatible = providerId.startsWith(ANTHROPIC_COMPATIBLE_PREFIX);
  const iconSrc = isCompatible && provider.apiType
    ? (provider.apiType === "responses" ? "/providers/oai-r.png" : "/providers/oai-cc.png")
    : isAnthropicCompatible ? "/providers/anthropic-m.png" : getProviderIconSrc(provider.id);
  const extra = isCompatible
    ? <Badge size="sm">{provider.apiType === "responses" ? "Responses" : "Chat"}</Badge>
    : isAnthropicCompatible ? <Badge size="sm">Messages</Badge> : null;
  return <ProviderRow providerId={providerId} provider={provider} iconSrc={iconSrc} stats={stats} onToggle={onToggle} extraBadges={extra} />;
}

ApiKeyProviderCard.propTypes = {
  providerId: PropTypes.string.isRequired,
  provider: PropTypes.shape({
    id: PropTypes.string.isRequired,
    name: PropTypes.string.isRequired,
    color: PropTypes.string,
    textIcon: PropTypes.string,
    apiType: PropTypes.string,
  }).isRequired,
  stats: PropTypes.shape({
    connected: PropTypes.number,
    error: PropTypes.number,
    errorCode: PropTypes.string,
    errorTime: PropTypes.string,
  }).isRequired,
  authType: PropTypes.string,
  onToggle: PropTypes.func,
};

function ProviderTestResultsView({ results }) {
  if (results.error && !results.results) {
    return (
      <div className="text-center py-6">
        <span className="material-symbols-outlined text-ic-danger text-[32px] mb-2 block">
          error
        </span>
        <p className="text-sm text-ic-danger">{results.error}</p>
      </div>
    );
  }

  const { summary, mode } = results;
  const items = results.results || [];
  const modeLabel =
    {
      oauth: "OAuth",
      free: "Free",
      apikey: "API Key",
      provider: "Provider",
      all: "All",
    }[mode] || mode;

  return (
    <div className="flex min-w-0 flex-col gap-3">
      {summary && (
        <div className="flex flex-wrap items-center gap-2 text-xs mb-1 sm:gap-3">
          <span className="text-text-muted">{modeLabel} Test</span>
          <span className="px-2 py-0.5 rounded bg-ic-success/15 text-ic-success font-medium">
            {summary.passed} passed
          </span>
          {summary.failed > 0 && (
            <span className="px-2 py-0.5 rounded bg-ic-danger/15 text-ic-danger font-medium">
              {summary.failed} failed
            </span>
          )}
          <span className="text-text-muted sm:ml-auto">
            {summary.total} tested
          </span>
        </div>
      )}
      {items.map((r, i) => (
        <div
          key={r.connectionId || i}
          className="flex min-w-0 flex-wrap items-center gap-2 rounded-ic-control bg-ic-surface-2 px-3 py-2.5 text-[13px] sm:flex-nowrap"
        >
          <span
            className={`material-symbols-outlined text-[16px] ${r.valid ? "text-ic-success" : "text-ic-danger"}`}
          >
            {r.valid ? "check_circle" : "error"}
          </span>
          <div className="min-w-0 flex-[1_1_160px]">
            <span className="block truncate font-medium sm:inline">
              {r.connectionName}
            </span>
            <span className="block truncate text-text-muted sm:ml-1.5 sm:inline">
              ({r.provider})
            </span>
          </div>
          {r.latencyMs !== undefined && (
            <span className="shrink-0 text-text-muted font-mono tabular-nums">
              {r.latencyMs}ms
            </span>
          )}
          <span
            className={`shrink-0 text-[10px] uppercase font-bold px-1.5 py-0.5 rounded ${
              r.valid
                ? "bg-ic-success/15 text-ic-success"
                : "bg-ic-danger/15 text-ic-danger"
            }`}
          >
            {r.valid ? "OK" : r.diagnosis?.type || "ERROR"}
          </span>
        </div>
      ))}
      {items.length === 0 && (
        <div className="text-center py-4 text-text-muted text-sm">
          No active connections found for this group.
        </div>
      )}
    </div>
  );
}

ProviderTestResultsView.propTypes = {
  results: PropTypes.shape({
    mode: PropTypes.string,
    results: PropTypes.array,
    summary: PropTypes.shape({
      total: PropTypes.number,
      passed: PropTypes.number,
      failed: PropTypes.number,
    }),
    error: PropTypes.string,
  }).isRequired,
};
