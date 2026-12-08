import { useState, useEffect, useRef } from "react";
import { getStatusVariant as getConnectionStatusVariant } from "@/shared/utils/connectionStatus";
import PropTypes from "prop-types";
import { Badge, Toggle, Tooltip } from "@/shared/components";
import CooldownTimer from "./CooldownTimer";

export default function ConnectionRow({ connection, proxyPools, isOAuth, isFirst, isLast, onMoveUp, onMoveDown, onToggleActive, onUpdateProxy, onEdit, onDelete, oneByOneStatus = null, autoPing = null, selected = false, onSelect = null }) {
  const [showProxyDropdown, setShowProxyDropdown] = useState(false);
  const [updatingProxy, setUpdatingProxy] = useState(false);
  const proxyDropdownRef = useRef(null);

  const proxyPoolMap = new Map((proxyPools || []).map((pool) => [pool.id, pool]));
  const boundProxyPoolId = connection.providerSpecificData?.proxyPoolId || null;
  const boundProxyPool = boundProxyPoolId ? proxyPoolMap.get(boundProxyPoolId) : null;
  const hasLegacyProxy = connection.providerSpecificData?.connectionProxyEnabled === true && !!connection.providerSpecificData?.connectionProxyUrl;
  const hasAnyProxy = !!boundProxyPoolId || hasLegacyProxy;
  const proxyDisplayText = boundProxyPool
    ? `Pool: ${boundProxyPool.name}`
    : boundProxyPoolId
      ? `Pool: ${boundProxyPoolId} (inactive/missing)`
      : hasLegacyProxy
        ? `Legacy: ${connection.providerSpecificData?.connectionProxyUrl}`
        : "";
  const autoPingTooltip = autoPing?.provider === "codex"
    ? "Auto-starts the next 5h Codex window after reset by sending a tiny gpt-5.5 request. Consumes a small amount of quota."
    : "When your 5h quota runs out, auto-sends a request the moment it resets so a new window starts right away.";

  let maskedProxyUrl = "";
  if (boundProxyPool?.proxyUrl || connection.providerSpecificData?.connectionProxyUrl) {
    const rawProxyUrl = boundProxyPool?.proxyUrl || connection.providerSpecificData?.connectionProxyUrl;
    try {
      const parsed = new URL(rawProxyUrl);
      maskedProxyUrl = `${parsed.protocol}//${parsed.hostname}${parsed.port ? `:${parsed.port}` : ""}`;
    } catch {
      maskedProxyUrl = rawProxyUrl;
    }
  }

  const noProxyText = boundProxyPool?.noProxy || connection.providerSpecificData?.connectionNoProxy || "";

  let proxyBadgeVariant = "default";
  if (boundProxyPool?.isActive === true) {
    proxyBadgeVariant = "success";
  } else if (boundProxyPoolId || hasLegacyProxy) {
    proxyBadgeVariant = "error";
  }

  // Close dropdown when clicking outside
  useEffect(() => {
    if (!showProxyDropdown) return;
    const handler = (e) => {
      if (proxyDropdownRef.current && !proxyDropdownRef.current.contains(e.target)) {
        setShowProxyDropdown(false);
      }
    };
    document.addEventListener("mousedown", handler);
    return () => document.removeEventListener("mousedown", handler);
  }, [showProxyDropdown]);

  const handleSelectProxy = async (poolId) => {
    setUpdatingProxy(true);
    try {
      await onUpdateProxy(poolId === "__none__" ? null : poolId);
    } finally {
      setUpdatingProxy(false);
      setShowProxyDropdown(false);
    }
  };

  const rowAuthType = connection.authType || (isOAuth ? "oauth" : "apikey");
  const isOAuthConnection = rowAuthType === "oauth";
  const isCookieConnection = rowAuthType === "cookie";
  const authIcon = isCookieConnection ? "cookie" : isOAuthConnection ? "lock" : "key";
  const authLabel = isOAuthConnection ? "OAuth" : isCookieConnection ? "Cookie" : "API Key";
  const displayName = connection.name?.trim()
    || connection.email?.trim()
    || connection.displayName?.trim()
    || (isOAuthConnection ? "OAuth Account" : isCookieConnection ? "Cookie Account" : "API Key");
  const secondaryDisplayName = connection.name?.trim() && connection.email?.trim() && connection.name.trim() !== connection.email.trim()
    ? connection.email.trim()
    : connection.name?.trim() && connection.displayName?.trim() && connection.name.trim() !== connection.displayName.trim()
      ? connection.displayName.trim()
      : null;

  // Use useState + useEffect for impure Date.now() to avoid calling during render
  const [isCooldown, setIsCooldown] = useState(false);

  // Get earliest model lock timestamp (useEffect handles the Date.now() comparison)
  const modelLockUntil = Object.entries(connection)
    .filter(([k]) => k.startsWith("modelLock_"))
    .map(([, v]) => v)
    .filter(v => !!v)
    .sort()[0] || null;

  useEffect(() => {
    const checkCooldown = () => {
      const until = Object.entries(connection)
        .filter(([k]) => k.startsWith("modelLock_"))
        .map(([, v]) => v)
        .filter(v => v && new Date(v).getTime() > Date.now())
        .sort()[0] || null;
      setIsCooldown(!!until);
    };

    checkCooldown();
    const interval = modelLockUntil ? setInterval(checkCooldown, 1000) : null;
    return () => {
      if (interval) clearInterval(interval);
    };
  }, [modelLockUntil]);

  // Determine effective status (override unavailable if cooldown expired)
  const effectiveStatus = (connection.testStatus === "unavailable" && !isCooldown)
    ? "active"  // Cooldown expired u2192 treat as active
    : connection.testStatus;

  const getStatusVariant = () => getConnectionStatusVariant(connection.isActive, effectiveStatus);

  const getOneByOneVariant = () => {
    if (!oneByOneStatus) return "default";
    if (oneByOneStatus.state === "success") return "success";
    if (oneByOneStatus.state === "failed") return "error";
    if (oneByOneStatus.state === "testing") return "primary";
    return "default";
  };

  const getOneByOneLabel = () => {
    if (!oneByOneStatus) return null;
    if (oneByOneStatus.state === "queued") return "queued";
    if (oneByOneStatus.state === "testing") return "testing";
    if (oneByOneStatus.state === "success") return "success";
    if (oneByOneStatus.state === "failed") return oneByOneStatus.error ? `failed: ${oneByOneStatus.error}` : "failed";
    return null;
  };

  const disabled = connection.isActive === false;
  const actionCls = "inline-flex items-center justify-center gap-1.5 h-10 sm:h-9 px-2.5 rounded-ic-control text-[13px] font-bold transition-colors";

  return (
    <div className={`min-w-0 rounded-ic-card border bg-ic-surface lg:flex lg:items-center ${disabled ? "border-dashed border-ic-border-strong" : "border-ic-border"} ${selected ? "ring-2 ring-ic-brand" : ""}`}>
      <div className="flex items-start gap-3 p-3 sm:p-4 lg:min-w-0 lg:flex-1 lg:items-center lg:py-3">
        {onSelect && (
          <input
            type="checkbox"
            checked={!!selected}
            onChange={onSelect}
            aria-label={`Select ${displayName}`}
            className="mt-2.5 size-5 shrink-0 rounded accent-[var(--ic-brand)] lg:mt-0"
          />
        )}
        <span className={`grid place-items-center size-10 shrink-0 rounded-full text-sm font-bold ${disabled ? "bg-ic-surface-2 text-ic-muted" : "bg-ic-brand-soft text-ic-brand-text"}`} title="Priority">
          {connection.priority ?? "–"}
        </span>
        <div className={`min-w-0 flex-1 ${disabled ? "opacity-70" : ""}`}>
          <p className="flex items-center gap-1.5 text-[15px] font-bold text-ic-ink">
            <span className="material-symbols-outlined text-[17px] text-ic-muted">{authIcon}</span>
            <span className="truncate">{displayName}</span>
          </p>
          {secondaryDisplayName && <p className="truncate text-xs text-ic-muted">{secondaryDisplayName}</p>}
          <div className="mt-2 flex min-w-0 flex-wrap items-center gap-1.5">
            <Badge variant={getStatusVariant()} size="sm" dot>
              {disabled ? "Disabled" : (effectiveStatus || "Unknown")}
            </Badge>
            <Badge size="sm">{authLabel}</Badge>
            {hasAnyProxy && <Badge variant={proxyBadgeVariant} size="sm" icon="lan">Proxy</Badge>}
            {isCooldown && !disabled && <CooldownTimer until={modelLockUntil} />}
            {connection.globalPriority && <span className="text-xs text-ic-muted">Auto {connection.globalPriority}</span>}
            {getOneByOneLabel() && <Badge variant={getOneByOneVariant()} size="sm">{getOneByOneLabel()}</Badge>}
          </div>
          {connection.lastError && !disabled && (
            <p className="mt-2 line-clamp-2 break-words rounded-ic-control bg-ic-danger/10 px-2.5 py-1.5 text-xs text-ic-danger" title={connection.lastError}>
              {connection.lastError}
            </p>
          )}
          {hasAnyProxy && (
            <p className="mt-2 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-ic-muted">
              <span className="truncate" title={proxyDisplayText}>{proxyDisplayText}</span>
              {maskedProxyUrl && <code className="truncate rounded bg-ic-surface-2 px-1.5 py-0.5 font-mono text-[11px]">{maskedProxyUrl}</code>}
              {noProxyText && <span className="truncate" title={noProxyText}>no_proxy: {noProxyText}</span>}
            </p>
          )}
        </div>
        <Toggle checked={connection.isActive ?? true} onChange={onToggleActive} />
      </div>

      <div className="flex flex-wrap items-center gap-1 border-t border-ic-border px-2 py-1.5 lg:shrink-0 lg:flex-nowrap lg:border-l lg:border-t-0 lg:py-0 lg:self-stretch">
        <button type="button" onClick={onMoveUp} disabled={isFirst} aria-label="Move up" className={`${actionCls} text-ic-muted hover:bg-ic-surface-2 hover:text-ic-ink disabled:opacity-30`}>
          <span className="material-symbols-outlined text-[20px]">arrow_upward</span>
        </button>
        <button type="button" onClick={onMoveDown} disabled={isLast} aria-label="Move down" className={`${actionCls} text-ic-muted hover:bg-ic-surface-2 hover:text-ic-ink disabled:opacity-30`}>
          <span className="material-symbols-outlined text-[20px]">arrow_downward</span>
        </button>
        <span className="flex-1" />
        {(proxyPools || []).length > 0 && (
          <div className="relative" ref={proxyDropdownRef}>
            <button
              type="button"
              onClick={() => setShowProxyDropdown((v) => !v)}
              disabled={updatingProxy}
              className={`${actionCls} ${hasAnyProxy ? "text-ic-brand-text" : "text-ic-muted hover:text-ic-ink"} hover:bg-ic-surface-2`}
            >
              <span className={`material-symbols-outlined text-[20px] ${updatingProxy ? "animate-spin" : ""}`}>{updatingProxy ? "progress_activity" : "lan"}</span>
              <span className="hidden sm:inline">Proxy</span>
            </button>
            {showProxyDropdown && (
              <div className="absolute right-0 bottom-full sm:bottom-auto sm:top-full z-50 my-1 w-52 max-w-[80vw] overflow-hidden rounded-ic-control border border-ic-border bg-ic-surface py-1 shadow-ic-lg">
                {[{ id: "__none__", name: "No proxy" }, ...(proxyPools || [])].map((pool) => {
                  const on = pool.id === "__none__" ? !boundProxyPoolId : boundProxyPoolId === pool.id;
                  return (
                    <button
                      key={pool.id}
                      type="button"
                      onClick={() => handleSelectProxy(pool.id)}
                      className={`flex w-full items-center justify-between gap-2 px-3 min-h-11 text-left text-sm hover:bg-ic-surface-2 ${on ? "font-bold text-ic-brand-text" : "text-ic-ink"}`}
                    >
                      <span className="truncate">{pool.name}</span>
                      {on && <span className="material-symbols-outlined text-[18px]">check</span>}
                    </button>
                  );
                })}
              </div>
            )}
          </div>
        )}
        {autoPing && (
          <Tooltip text={autoPingTooltip}>
            <button type="button" onClick={() => autoPing.onToggle(!autoPing.on)} aria-pressed={autoPing.on} className={`${actionCls} ${autoPing.on ? "text-ic-brand-text bg-ic-brand-soft" : "text-ic-muted hover:text-ic-ink hover:bg-ic-surface-2"}`}>
              <span className="material-symbols-outlined text-[20px]">bolt</span>
              <span className="hidden sm:inline">Auto-ping</span>
            </button>
          </Tooltip>
        )}
        <button type="button" onClick={onEdit} className={`${actionCls} text-ic-muted hover:bg-ic-surface-2 hover:text-ic-ink`}>
          <span className="material-symbols-outlined text-[20px]">edit</span>
          <span className="hidden sm:inline">Edit</span>
        </button>
        <button type="button" onClick={onDelete} className={`${actionCls} text-ic-danger hover:bg-ic-danger/10`}>
          <span className="material-symbols-outlined text-[20px]">delete</span>
          <span className="hidden sm:inline">Delete</span>
        </button>
      </div>
    </div>
  );
}

ConnectionRow.propTypes = {
  connection: PropTypes.shape({
    id: PropTypes.string,
    name: PropTypes.string,
    email: PropTypes.string,
    displayName: PropTypes.string,
    modelLockUntil: PropTypes.string,
    testStatus: PropTypes.string,
    isActive: PropTypes.bool,
    lastError: PropTypes.string,
    priority: PropTypes.number,
    globalPriority: PropTypes.number,
  }).isRequired,
  proxyPools: PropTypes.arrayOf(PropTypes.shape({
    id: PropTypes.string,
    name: PropTypes.string,
    proxyUrl: PropTypes.string,
    noProxy: PropTypes.string,
    isActive: PropTypes.bool,
  })),
  isOAuth: PropTypes.bool.isRequired,
  isFirst: PropTypes.bool.isRequired,
  isLast: PropTypes.bool.isRequired,
  onMoveUp: PropTypes.func.isRequired,
  onMoveDown: PropTypes.func.isRequired,
  onToggleActive: PropTypes.func.isRequired,
  onUpdateProxy: PropTypes.func,
  onEdit: PropTypes.func.isRequired,
  onDelete: PropTypes.func.isRequired,
  selected: PropTypes.bool,
  onSelect: PropTypes.func,
  oneByOneStatus: PropTypes.shape({
    state: PropTypes.string,
    error: PropTypes.string,
  }),
  autoPing: PropTypes.shape({
    on: PropTypes.bool,
    onToggle: PropTypes.func,
    provider: PropTypes.string,
  }),
};
