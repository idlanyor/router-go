import { useState } from "react";
import PropTypes from "prop-types";
import ProviderIcon from "@/shared/components/ProviderIcon";
import Drawer from "@/shared/components/Drawer";
import { cn } from "@/shared/utils/cn";

function CollapsibleSection({ title, children, defaultOpen = false, icon = null, badge = null }) {
  const [isOpen, setIsOpen] = useState(defaultOpen);

  return (
    <div className="border border-border/80 rounded-sm overflow-hidden bg-surface">
      <button
        type="button"
        onClick={() => setIsOpen(!isOpen)}
        className="w-full flex items-center justify-between p-3 px-3.5 hover:bg-surface-2 transition text-left cursor-pointer"
      >
        <div className="flex items-center gap-2">
          {icon && <span className="material-symbols-outlined text-primary text-[18px]">{icon}</span>}
          <span className="font-bold text-xs text-text-main ">{title}</span>
          {badge && <span className="text-[10px] font-mono px-1.5 py-0.2 rounded bg-surface-2 text-text-muted border border-border">{badge}</span>}
        </div>
        <span className="material-symbols-outlined text-text-muted text-[18px] transition-transform duration-200" style={{ transform: isOpen ? "rotate(180deg)" : "rotate(0deg)" }}>
          expand_more
        </span>
      </button>
      {isOpen && (
        <div className="p-3.5 pt-1 border-t border-border/40">
          {children}
        </div>
      )}
    </div>
  );
}

export default function RequestTelemetryInspector({ recentRequests = [], activeRequests = [] }) {
  const [selectedReq, setSelectedReq] = useState(null);
  const [fullDetail, setFullDetail] = useState(null);
  const [loadingDetail, setLoadingDetail] = useState(false);

  const formatTokens = (n) => (n ? Number(n).toLocaleString() : "0");

  const formatTime = (ts) => {
    if (!ts) return "";
    const d = new Date(ts);
    return d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" });
  };

  const handleSelectReq = async (req) => {
    setSelectedReq(req);
    setFullDetail(null);

    // If request has an ID, fetch the full payload details (request, providerRequest, providerResponse, response)
    const detailId = req.id;
    if (detailId) {
      setLoadingDetail(true);
      try {
        const res = await fetch(`/api/usage/request-details/${detailId}`);
        if (res.ok) {
          const data = await res.json();
          setFullDetail(data);
        }
      } catch {
        // fallback
      } finally {
        setLoadingDetail(false);
      }
    }
  };

  const current = fullDetail || selectedReq;

  return (
    <div
      className={cn(
        "flex min-w-0 flex-col overflow-hidden rounded-ic-card transition-all",
        "border border-ic-border",
        "bg-surface "
      )}
      style={{ height: 480 }}
    >
      {/* Header */}
      <div className="flex items-center justify-between px-4 py-3 border-b border-ic-border bg-surface-2/40 shrink-0">
        <div className="flex items-center gap-2">
          <span className="material-symbols-outlined text-primary text-[20px]">monitor_heart</span>
          <span className="text-xs font-bold text-text-main">
            Live Request & Payload Inspector
          </span>
          {activeRequests.length > 0 && (
            <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-sm bg-ic-success/10 text-ic-success font-mono text-[10px] font-bold animate-pulse">
              <span className="size-1.5 rounded-full bg-ic-success" />
              {activeRequests.length} active
            </span>
          )}
        </div>
        <span className="hidden sm:inline text-[11px] font-mono text-text-muted">
          Click request to inspect full Prompt & Completion
        </span>
      </div>

      {/* Requests Stream List */}
      <div className="flex-1 overflow-y-auto divide-y divide-border/60 custom-scrollbar">
        {recentRequests.length === 0 && activeRequests.length === 0 ? (
          <div className="h-full flex flex-col items-center justify-center text-center p-6 text-text-muted">
            <span className="material-symbols-outlined text-3xl mb-2 opacity-50">wifi_tethering_off</span>
            <p className="text-xs">No recent request telemetry recorded in this session.</p>
            <p className="text-[11px] text-text-muted/70 mt-1">
              Send prompts via /v1/chat/completions to see live inspection data.
            </p>
          </div>
        ) : (
          <>
            {/* Active Streaming Requests */}
            {activeRequests.map((req, idx) => (
              <div
                key={`active-${idx}`}
                onClick={() => handleSelectReq({ ...req, status: "streaming" })}
                className="p-3 px-4 flex items-center justify-between gap-3 bg-primary/5 hover:bg-primary/10 transition cursor-pointer"
              >
                <div className="flex items-center gap-2.5 min-w-0">
                  <div className="size-2 rounded-full bg-ic-success animate-ping" />
                  <ProviderIcon providerId={req.provider} size={20} fallbackText={req.provider?.slice(0, 2)} />
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <span className="font-mono text-xs font-bold text-text-main truncate">
                        {req.model}
                      </span>
                      <span className="text-[10px] font-mono px-1.5 py-0.2 rounded bg-ic-success/20 text-ic-success font-semibold">
                        Streaming ({req.count || 1})
                      </span>
                    </div>
                    <span className="text-[10px] font-mono text-text-muted">
                      Account: {req.account || "default"}
                    </span>
                  </div>
                </div>
                <span className="text-[11px] font-mono text-primary font-bold">IN PROGRESS</span>
              </div>
            ))}

            {/* Completed Requests */}
            {recentRequests.map((req, idx) => {
              const isErr = req.status === "error";
              return (
                <div
                  key={`req-${idx}`}
                  onClick={() => handleSelectReq(req)}
                  className="p-3 px-4 flex items-center justify-between gap-3 hover:bg-surface-2/60 transition cursor-pointer"
                >
                  <div className="flex items-center gap-3 min-w-0">
                    <span
                      className={cn(
                        "size-2 rounded-full shrink-0",
                        isErr ? "bg-ic-danger" : "bg-ic-success"
                      )}
                    />
                    <ProviderIcon providerId={req.provider} size={20} fallbackText={req.provider?.slice(0, 2)} />
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <span className="font-mono text-xs font-semibold text-text-main truncate">
                          {req.model}
                        </span>
                        <span className="text-[10px] font-mono px-1.5 py-0.2 rounded bg-surface-2 text-text-muted border border-border">
                          {req.provider}
                        </span>
                      </div>
                      <div className="flex items-center gap-2 text-[10px] font-mono text-text-muted mt-0.5">
                        <span>in: {formatTokens(req.promptTokens)}</span>
                        <span>•</span>
                        <span>out: {formatTokens(req.completionTokens)}</span>
                        {req.apiKeyName && (
                          <>
                            <span>•</span>
                            <span className="truncate" title="API Key">key: {req.apiKeyName}</span>
                          </>
                        )}
                        {req.clientIp && (
                          <>
                            <span>•</span>
                            <span className="truncate" title="Source IP">from {req.clientIp}</span>
                          </>
                        )}
                        {req.latency?.totalMs && (
                          <>
                            <span>•</span>
                            <span>{req.latency.totalMs}ms</span>
                          </>
                        )}
                      </div>
                    </div>
                  </div>

                  <div className="flex flex-col items-end shrink-0 gap-0.5">
                    <span
                      className={cn(
                        "text-[10px] font-mono font-bold uppercase",
                        isErr ? "text-ic-danger" : "text-ic-success"
                      )}
                    >
                      {req.status || "OK"}
                    </span>
                    <span className="text-[10px] font-mono text-text-muted">
                      {formatTime(req.timestamp)}
                    </span>
                  </div>
                </div>
              );
            })}
          </>
        )}
      </div>

      {/* Comprehensive Telemetry Drawer */}
      <Drawer
        isOpen={Boolean(selectedReq)}
        onClose={() => {
          setSelectedReq(null);
          setFullDetail(null);
        }}
        title="Request & Response Inspector"
        width="xl"
      >
        {current && (
          <div className="space-y-4 p-5 text-xs">
            {/* Overview Summary */}
            <div className="p-4 rounded-sm bg-surface-2 border border-border space-y-2.5">
              <div className="flex items-center justify-between">
                <span className="text-text-muted font-medium">Model:</span>
                <span className="font-mono font-bold text-text-main text-sm">{current.model}</span>
              </div>
              <div className="flex items-center justify-between">
                <span className="text-text-muted font-medium">Upstream Provider:</span>
                <span className="font-mono font-bold text-primary">{current.provider || "N/A"}</span>
              </div>
              <div className="flex items-center justify-between">
                <span className="text-text-muted font-medium">Status:</span>
                <span
                  className={cn(
                    "font-mono font-bold uppercase px-2 py-0.5 rounded text-[11px]",
                    current.status === "error"
                      ? "bg-ic-danger/10 text-ic-danger border border-ic-danger/20"
                      : "bg-ic-success/10 text-ic-success border border-ic-success/20"
                  )}
                >
                  {current.status}
                </span>
              </div>
              <div className="flex items-center justify-between">
                <span className="text-text-muted font-medium">API Key:</span>
                <span className="font-mono font-bold text-text-main">{current.apiKeyName || selectedReq?.apiKeyName || "-"}</span>
              </div>
              <div className="flex items-center justify-between">
                <span className="text-text-muted font-medium">Source IP:</span>
                <span className="font-mono text-text-main">{current.clientIp || selectedReq?.clientIp || "Unknown"}</span>
              </div>
              <div className="flex items-center justify-between">
                <span className="text-text-muted font-medium">Timestamp:</span>
                <span className="font-mono text-text-main">
                  {current.timestamp ? new Date(current.timestamp).toLocaleString() : "Active stream"}
                </span>
              </div>
            </div>

            {/* Token & Latency Metrics */}
            <div className="p-4 rounded-sm bg-surface-2 border border-border space-y-3">
              <h4 className="font-bold text-text-main text-xs flex items-center gap-1.5">
                <span className="material-symbols-outlined text-[16px] text-primary">analytics</span>
                Usage & Performance
              </h4>
              <div className="grid grid-cols-2 sm:grid-cols-4 gap-2 pt-1 font-mono">
                <div className="p-2.5 rounded-sm bg-surface border border-border">
                  <span className="text-[10px] text-text-muted block">Prompt Tokens</span>
                  <span className="text-sm font-bold text-text-main">
                    {formatTokens(current.promptTokens || current.tokens?.prompt_tokens)}
                  </span>
                </div>
                <div className="p-2.5 rounded-sm bg-surface border border-border">
                  <span className="text-[10px] text-text-muted block">Completion Tokens</span>
                  <span className="text-sm font-bold text-text-main">
                    {formatTokens(current.completionTokens || current.tokens?.completion_tokens)}
                  </span>
                </div>
                <div className="p-2.5 rounded-sm bg-surface border border-border">
                  <span className="text-[10px] text-text-muted block">Cached Tokens</span>
                  <span className="text-sm font-bold text-ic-warning">
                    {formatTokens(current.cachedTokens || current.tokens?.cached_tokens)}
                  </span>
                </div>
                <div className="p-2.5 rounded-sm bg-surface border border-border">
                  <span className="text-[10px] text-text-muted block">Total Latency</span>
                  <span className="text-sm font-bold text-text-main">
                    {current.latency?.totalMs || current.latency?.total ? `${current.latency.totalMs || current.latency.total}ms` : "-"}
                  </span>
                </div>
              </div>
            </div>

            {/* 1. Client Request (Input Prompt / Messages) */}
            <CollapsibleSection
              title="1. Client Request (Messages / Prompt)"
              defaultOpen={true}
              icon="chat"
              badge={current.request?.body?.messages ? `${current.request.body.messages.length} messages` : null}
            >
              {current.request?.body?.messages ? (
                <div className="space-y-2 mt-2">
                  {current.request.body.messages.map((m, i) => (
                    <div key={i} className="p-3 rounded-sm bg-surface-2 border border-border/80 text-xs">
                      <span className="font-bold font-mono text-[10px] px-1.5 py-0.5 rounded bg-surface border border-border text-primary mr-2">
                        {m.role}
                      </span>
                      <pre className="font-sans whitespace-pre-wrap text-text-main mt-1 text-xs">
                        {typeof m.content === "string" ? m.content : JSON.stringify(m.content, null, 2)}
                      </pre>
                    </div>
                  ))}
                </div>
              ) : current.request ? (
                <pre className="mt-2 p-3 rounded-sm bg-surface-2 border border-border font-mono text-[11px] text-text-main max-h-60 overflow-y-auto custom-scrollbar whitespace-pre-wrap">
                  {JSON.stringify(current.request, null, 2)}
                </pre>
              ) : (
                <p className="text-text-muted italic text-[11px] mt-1">Full request body was not stored for this request.</p>
              )}
            </CollapsibleSection>

            {/* 2. Client Response (Output Completion) */}
            <CollapsibleSection
              title="2. Final Model Response (Completion)"
              defaultOpen={true}
              icon="smart_toy"
            >
              {current.response?.content || current.response?.text ? (
                <div className="mt-2 space-y-2">
                  {current.response?.thinking && (
                    <div className="p-3 rounded-sm bg-ic-warning/10 border border-ic-warning/20 text-xs">
                      <span className="font-bold text-ic-warning text-[10px] block mb-1">
                        Thinking Process
                      </span>
                      <pre className="font-mono text-ic-warning text-xs whitespace-pre-wrap">
                        {current.response.thinking}
                      </pre>
                    </div>
                  )}
                  <div className="p-3 rounded-sm bg-surface-2 border border-border text-xs">
                    <pre className="font-sans whitespace-pre-wrap text-text-main text-xs">
                      {current.response?.content || current.response?.text}
                    </pre>
                  </div>
                </div>
              ) : current.response ? (
                <pre className="mt-2 p-3 rounded-sm bg-surface-2 border border-border font-mono text-[11px] text-text-main max-h-60 overflow-y-auto custom-scrollbar whitespace-pre-wrap">
                  {JSON.stringify(current.response, null, 2)}
                </pre>
              ) : (
                <p className="text-text-muted italic text-[11px] mt-1">Stream response summary completed.</p>
              )}
            </CollapsibleSection>

            {/* 3. Raw Translated Provider Payloads (Optional debug) */}
            {(current.providerRequest || current.providerResponse) && (
              <CollapsibleSection
                title="3. Provider Wire Translation (Debug)"
                defaultOpen={false}
                icon="code"
              >
                <div className="space-y-2 mt-2">
                  {current.providerRequest && (
                    <div>
                      <span className="text-[10px] font-bold text-text-muted uppercase">Provider Outbound:</span>
                      <pre className="p-2.5 rounded-sm bg-ic-surface-2 border border-border font-mono text-[10px] text-text-muted max-h-40 overflow-y-auto">
                        {JSON.stringify(current.providerRequest, null, 2)}
                      </pre>
                    </div>
                  )}
                  {current.providerResponse && (
                    <div>
                      <span className="text-[10px] font-bold text-text-muted uppercase">Provider Raw Inbound:</span>
                      <pre className="p-2.5 rounded-sm bg-ic-surface-2 border border-border font-mono text-[10px] text-text-muted max-h-40 overflow-y-auto">
                        {JSON.stringify(current.providerResponse, null, 2)}
                      </pre>
                    </div>
                  )}
                </div>
              </CollapsibleSection>
            )}

            {loadingDetail && (
              <div className="text-center text-xs text-text-muted py-2 animate-pulse">
                Fetching full trace from database...
              </div>
            )}
          </div>
        )}
      </Drawer>
    </div>
  );
}

RequestTelemetryInspector.propTypes = {
  recentRequests: PropTypes.array,
  activeRequests: PropTypes.array,
};
