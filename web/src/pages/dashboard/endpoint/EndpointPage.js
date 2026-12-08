import { useState, useEffect, useRef, useCallback } from "react";
import PropTypes from "prop-types";
import { Card, Button, IconButton, Badge, Input, Modal, CardSkeleton, Toggle, ConfirmModal, ModelSelectModal } from "@/shared/components";
import { useCopyToClipboard } from "@/shared/hooks/useCopyToClipboard";
import {
  TUNNEL_BENEFITS,
  TUNNEL_PING_INTERVAL_MS,
  TUNNEL_PING_MAX_MS,
  STATUS_POLL_FAST_MS,
  REACHABLE_MISS_THRESHOLD,
  CLIENT_PING_FAST_MS,
} from "./endpointConstants";
import { clientPingUrl, clientPingAny } from "./endpointPing";
import StatusAlert from "./components/StatusAlert";
import Tooltip from "./components/Tooltip";
import SecurityWarning from "./components/SecurityWarning";

const getModelValue = (item) => {
  if (!item) return "";
  if (typeof item === "string") return item;
  return item.value || item.id || item.name || "";
};

export default function APIPageClient({ machineId }) {
  const [keys, setKeys] = useState([]);
  const [loading, setLoading] = useState(true);
  const [showAddModal, setShowAddModal] = useState(false);
  const [newKeyName, setNewKeyName] = useState("");
  const [newKeyEndpointScope, setNewKeyEndpointScope] = useState("all");
  const [newKeyModelScope, setNewKeyModelScope] = useState("all");
  const [newKeyModels, setNewKeyModels] = useState([]);
  const [showModelSelectModal, setShowModelSelectModal] = useState(false);

  // Scoping state for Edit Key
  const [editingKey, setEditingKey] = useState(null);
  const [editKeyName, setEditKeyName] = useState("");
  const [editKeyEndpointScope, setEditKeyEndpointScope] = useState("all");
  const [editKeyModelScope, setEditKeyModelScope] = useState("all");
  const [editKeyModels, setEditKeyModels] = useState([]);
  const [showEditModelSelectModal, setShowEditModelSelectModal] = useState(false);
  const [editSaving, setEditSaving] = useState(false);

  // Provider and alias data for ModelSelectModal
  const [activeProviders, setActiveProviders] = useState([]);
  const [modelAliases, setModelAliases] = useState({});

  const [createdKey, setCreatedKey] = useState(null);
  const [confirmState, setConfirmState] = useState(null);

  const [requireApiKey, setRequireApiKey] = useState(false);
  const [requireLogin, setRequireLogin] = useState(true);
  const [hasPassword, setHasPassword] = useState(true);
 const [tunnelDashboardAccess, setTunnelDashboardAccess] = useState(false);

 // Cloudflare Tunnel state
  const [tunnelChecking, setTunnelChecking] = useState(true);
  const [tunnelEnabled, setTunnelEnabled] = useState(false);
  const [tunnelReachable, setTunnelReachable] = useState(false);
  const [tunnelUrl, setTunnelUrl] = useState("");
  const [tunnelPublicUrl, setTunnelPublicUrl] = useState("");
  const [tunnelLoading, setTunnelLoading] = useState(false);
  const [tunnelProgress, setTunnelProgress] = useState("");
  const [tunnelStatus, setTunnelStatus] = useState(null);
  const [showEnableTunnelModal, setShowEnableTunnelModal] = useState(false);
  const [showDisableTunnelModal, setShowDisableTunnelModal] = useState(false);

  // Tailscale state
  const [tsEnabled, setTsEnabled] = useState(false);
  const [tsReachable, setTsReachable] = useState(false);
  const [tsUrl, setTsUrl] = useState("");
  const [tsLoading, setTsLoading] = useState(false);
  const [tsProgress, setTsProgress] = useState("");
  const [tsStatus, setTsStatus] = useState(null);
  const [tsAuthUrl, setTsAuthUrl] = useState("");
  const [tsAuthLabel, setTsAuthLabel] = useState("");
  const [tsInstalled, setTsInstalled] = useState(null); // null=checking, true/false
  const [tsInstalling, setTsInstalling] = useState(false);
  const [tsInstallLog, setTsInstallLog] = useState([]);
  const [tsSudoPassword, setTsSudoPassword] = useState("");
  const [tsConnecting, setTsConnecting] = useState(false);
  const [showTsModal, setShowTsModal] = useState(false);
  const [showDisableTsModal, setShowDisableTsModal] = useState(false);
  const tsLogRef = useRef(null);

  // Debounce reachable=false: server may briefly return false during background refresh.
  // Only flip UI to "reconnecting" after N consecutive misses to avoid spinner flicker.
  const tunnelMissRef = useRef(0);
  const tsMissRef = useRef(0);
  // Browser-side reachable cache (independent of backend DNS quirks)
  const tunnelClientReachableRef = useRef(false);
  const tsClientReachableRef = useRef(false);
  // Track whether reachable=true was ever observed in this session.
  // Distinguishes "Checking..." (initial cold cache) from "Reconnecting..." (lost connection).
  const tunnelEverReachableRef = useRef(false);
  const tsEverReachableRef = useRef(false);
  const [tunnelEverReachable, setTunnelEverReachable] = useState(false);
  const [tsEverReachable, setTsEverReachable] = useState(false);

  // API key visibility toggle state
  const [visibleKeys, setVisibleKeys] = useState(new Set());

  // Client-side local/remote detection (UI hint only, not a security gate)
  const [isRemoteHost, setIsRemoteHost] = useState(false);
  useEffect(() => {
    if (typeof window !== "undefined")
      setIsRemoteHost(!["localhost", "127.0.0.1", "::1"].includes(window.location.hostname));
  }, []);

  const { copied, copy } = useCopyToClipboard();

  // Security gate: block remote exposure while dashboard uses default password or login is off.
  const isLoginUnsafe = !requireLogin || !hasPassword;
  const unsafeReason = !requireLogin
    ? "Enable \"Require login\" and set a custom password before activating the tunnel."
    : "Change the default dashboard password before activating the tunnel.";

  // Auto-scroll install log
  useEffect(() => {
    if (tsLogRef.current) tsLogRef.current.scrollTop = tsLogRef.current.scrollHeight;
  }, [tsInstallLog]);

  useEffect(() => {
    fetchData();
    loadSettings();
  }, []);

  // Status poll: only while degraded (not yet reachable). Stop once healthy to avoid spam.
  // Visibility re-check: refresh once when tab becomes visible.
  useEffect(() => {
    const anyEnabled = tunnelEnabled || tsEnabled;
    if (!anyEnabled) return;
    const tunnelHealthy = !tunnelEnabled || tunnelReachable;
    const tsHealthy = !tsEnabled || tsReachable;
    const allHealthy = tunnelHealthy && tsHealthy;
    const onVisible = () => { if (!document.hidden) syncTunnelStatus(); };
    document.addEventListener("visibilitychange", onVisible);
    if (allHealthy) return () => document.removeEventListener("visibilitychange", onVisible);
    const timer = setInterval(() => { if (!document.hidden) syncTunnelStatus(); }, STATUS_POLL_FAST_MS);
    return () => {
      clearInterval(timer);
      document.removeEventListener("visibilitychange", onVisible);
    };
  }, [tunnelEnabled, tsEnabled, tunnelReachable, tsReachable]);

  // Browser-side periodic ping: probes tunnel/tailscale URLs directly so UI stays
  // "reachable" even when backend DNS (1.1.1.1) hiccups on *.ts.net or *.trycloudflare.com.
  // Adaptive: slow when healthy, fast when degraded; pause when tab hidden.
  useEffect(() => {
    const probeBoth = async () => {
      if (document.hidden) return;
      if (tunnelEnabled && (tunnelUrl || tunnelPublicUrl)) {
        const ok = await clientPingAny(tunnelPublicUrl, tunnelUrl);
        tunnelClientReachableRef.current = ok;
        if (ok) { tunnelMissRef.current = 0; setTunnelReachable(true); if (!tunnelEverReachableRef.current) { tunnelEverReachableRef.current = true; setTunnelEverReachable(true); } }
        else { tunnelMissRef.current += 1; if (tunnelMissRef.current >= REACHABLE_MISS_THRESHOLD) setTunnelReachable(false); }
      } else {
        tunnelClientReachableRef.current = false;
      }
      if (tsEnabled && tsUrl) {
        const ok = await clientPingUrl(tsUrl);
        tsClientReachableRef.current = ok;
        if (ok) { tsMissRef.current = 0; setTsReachable(true); if (!tsEverReachableRef.current) { tsEverReachableRef.current = true; setTsEverReachable(true); } }
        else { tsMissRef.current += 1; if (tsMissRef.current >= REACHABLE_MISS_THRESHOLD) setTsReachable(false); }
      } else {
        tsClientReachableRef.current = false;
      }
    };
    const anyEnabled = (tunnelEnabled && (tunnelUrl || tunnelPublicUrl)) || (tsEnabled && tsUrl);
    if (!anyEnabled) return;
    probeBoth();
    const tunnelHealthy = !tunnelEnabled || tunnelReachable;
    const tsHealthy = !tsEnabled || tsReachable;
    if (tunnelHealthy && tsHealthy) return;
    const id = setInterval(probeBoth, CLIENT_PING_FAST_MS);
    return () => clearInterval(id);
  }, [tunnelEnabled, tunnelUrl, tunnelPublicUrl, tsEnabled, tsUrl, tunnelReachable, tsReachable]);

  // Client-side reachable only (server no longer probes; watchdog handles backend health).
  // Miss-debounce: only flip to false after N consecutive misses.
  const updateReachable = useCallback((_unused, clientRef, missRef, setter, everRef, everSetter) => {
    const reachable = clientRef.current;
    if (reachable) {
      missRef.current = 0;
      setter(true);
      if (!everRef.current) {
        everRef.current = true;
        everSetter(true);
      }
    } else {
      missRef.current += 1;
      if (missRef.current >= REACHABLE_MISS_THRESHOLD) setter(false);
    }
  }, []);

  // Trust user intent (settingsEnabled): UI stays "enabled" while watchdog restarts process
  const syncTunnelStatus = async () => {
    try {
      const statusRes = await fetch("/api/tunnel/status", { cache: "no-store" });
      if (!statusRes.ok) return;
      const data = await statusRes.json();
      const tEnabled = data.tunnel?.settingsEnabled ?? data.tunnel?.enabled ?? false;
      const tUrl = data.tunnel?.tunnelUrl || "";
      setTunnelUrl(tUrl);
      setTunnelPublicUrl(data.tunnel?.publicUrl || "");
      setTunnelEnabled(tEnabled);
      updateReachable(null, tunnelClientReachableRef, tunnelMissRef, setTunnelReachable, tunnelEverReachableRef, setTunnelEverReachable);

      const tsEn = data.tailscale?.settingsEnabled ?? data.tailscale?.enabled ?? false;
      const tsUrlVal = data.tailscale?.tunnelUrl || "";
      setTsUrl(tsUrlVal);
      setTsEnabled(tsEn);
      updateReachable(null, tsClientReachableRef, tsMissRef, setTsReachable, tsEverReachableRef, setTsEverReachable);
    } catch { /* ignore poll errors */ }
  };

  const loadSettings = async () => {
    setTunnelChecking(true);
    try {
      const [settingsRes, statusRes] = await Promise.all([
        fetch("/api/settings"),
        fetch("/api/tunnel/status", { cache: "no-store" })
      ]);
      if (settingsRes.ok) {
        const data = await settingsRes.json();
        setRequireApiKey(data.requireApiKey || false);
        setRequireLogin(data.requireLogin !== false);
        setHasPassword(data.hasPassword || false);
        setTunnelDashboardAccess(data.tunnelDashboardAccess || false);
      }
      if (statusRes.ok) {
        const data = await statusRes.json();
        const tEnabled = data.tunnel?.settingsEnabled ?? data.tunnel?.enabled ?? false;
        const tUrl = data.tunnel?.tunnelUrl || "";
        setTunnelUrl(tUrl);
        setTunnelPublicUrl(data.tunnel?.publicUrl || "");
        setTunnelEnabled(tEnabled);
        updateReachable(null, tunnelClientReachableRef, tunnelMissRef, setTunnelReachable, tunnelEverReachableRef, setTunnelEverReachable);

        const tsEn = data.tailscale?.settingsEnabled ?? data.tailscale?.enabled ?? false;
        const tsUrlVal = data.tailscale?.tunnelUrl || "";
        setTsUrl(tsUrlVal);
        setTsEnabled(tsEn);
        updateReachable(null, tsClientReachableRef, tsMissRef, setTsReachable, tsEverReachableRef, setTsEverReachable);
      }
    } catch (error) {
      console.log("Error loading settings:", error);
    } finally {
      setTunnelChecking(false);
    }
  };

  const handleTunnelDashboardAccess = async (value) => {
    try {
      const res = await fetch("/api/settings", {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ tunnelDashboardAccess: value }),
      });
      if (res.ok) setTunnelDashboardAccess(value);
    } catch (error) {
      console.log("Error updating tunnelDashboardAccess:", error);
    }
  };

  const handleRequireApiKey = async (value) => {
    try {
      const res = await fetch("/api/settings", {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ requireApiKey: value }),
      });
      if (res.ok) setRequireApiKey(value);
    } catch (error) {
      console.log("Error updating requireApiKey:", error);
    }
  };

  const fetchData = async () => {
    try {
      const fetchKeys = async () => {
        const res = await fetch("/api/keys");
        if (!res.ok) return [];
        const data = await res.json();
        return data.keys || [];
      };

      const [existingKeys, providersRes, aliasesRes] = await Promise.all([
        fetchKeys(),
        fetch("/api/providers").catch(() => null),
        fetch("/api/models/alias").catch(() => null),
      ]);

      let existing = existingKeys;
      // Auto-provision a default key for first-time users so the endpoint works out of the box.
      if (existing.length === 0) {
        try {
          const createRes = await fetch("/api/keys", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ name: "Default Key" }),
          });
          if (createRes.ok) existing = await fetchKeys();
        } catch { /* fall through to empty render */ }
      }
      setKeys(existing);

      if (providersRes && providersRes.ok) {
        const pData = await providersRes.json();
        setActiveProviders(pData.connections || []);
      }
      if (aliasesRes && aliasesRes.ok) {
        const aData = await aliasesRes.json();
        setModelAliases(aData.aliases || {});
      }
    } catch (error) {
      console.log("Error fetching data:", error);
    } finally {
      setLoading(false);
    }
  };

  // u2500u2500u2500 Cloudflare Tunnel handlers
  // Ping tunnel health until reachable. Race multiple URLs (shortlink + direct) — 1 OK is enough.
  const pingTunnelHealth = async (...urls) => {
    setTunnelLoading(true);
    setTunnelProgress("Waiting for tunnel ready...");
    const targets = urls.filter(Boolean).map((u) => `${u}/api/health`);
    const start = Date.now();
    while (Date.now() - start < TUNNEL_PING_MAX_MS) {
      await new Promise((r) => setTimeout(r, TUNNEL_PING_INTERVAL_MS));
      const ok = await Promise.any(targets.map(async (h) => {
        const p = await fetch(h, { mode: "cors", cache: "no-store" });
        if (p.ok) return true;
        throw new Error("not ready");
      })).catch(() => false);
      if (ok) {
        setTunnelEnabled(true);
        setTunnelLoading(false);
        setTunnelProgress("");
        return true;
      }
      // Every 5 pings (~10s), check if backend process still alive
      if ((Date.now() - start) % 10000 < TUNNEL_PING_INTERVAL_MS) {
        try {
          const statusRes = await fetch("/api/tunnel/status");
          if (statusRes.ok) {
            const status = await statusRes.json();
            if (!status.tunnel?.enabled) {
              setTunnelStatus({ type: "error", message: "Tunnel process stopped unexpectedly." });
              setTunnelLoading(false);
              setTunnelProgress("");
              return false;
            }
          }
        } catch { /* ignore */ }
      }
    }
    setTunnelStatus({ type: "error", message: "Tunnel created but not reachable. Please try again." });
    setTunnelLoading(false);
    setTunnelProgress("");
    return false;
  };

  const handleEnableTunnel = async () => {
    setShowEnableTunnelModal(false);
    setTunnelLoading(true);
    setTunnelStatus(null);
    setTunnelProgress("Creating tunnel...");

    // Poll download progress while enable request is pending
    let polling = true;
    const pollProgress = async () => {
      while (polling) {
        try {
          const r = await fetch("/api/tunnel/status");
          if (r.ok) {
            const s = await r.json();
            if (s.download?.downloading) {
              setTunnelProgress(`Downloading cloudflared... ${s.download.progress}%`);
            } else if (polling) {
              setTunnelProgress("Creating tunnel...");
            }
          }
        } catch { /* ignore */ }
        await new Promise((r) => setTimeout(r, 1000));
      }
    };
    pollProgress();

    try {
      const res = await fetch("/api/tunnel/enable", { method: "POST" });
      polling = false;
      const data = await res.json();
      if (!res.ok) {
        setTunnelStatus({ type: "error", message: data.error || "Failed to enable tunnel" });
        return;
      }

      const url = data.tunnelUrl;
      if (!url) {
        setTunnelStatus({ type: "error", message: "No tunnel URL returned" });
        return;
      }

      setTunnelUrl(url);
      setTunnelPublicUrl(data.publicUrl || "");
      await pingTunnelHealth(data.publicUrl, url);
    } catch (error) {
      setTunnelStatus({ type: "error", message: error.message });
    } finally {
      polling = false;
      setTunnelLoading(false);
      setTunnelProgress("");
    }
  };

  const handleDisableTunnel = async () => {
    setTunnelLoading(true);
    setTunnelStatus(null);
    try {
      const res = await fetch("/api/tunnel/disable", { method: "POST" });
      const data = await res.json();
      if (res.ok) {
        setTunnelEnabled(false);
        setTunnelUrl("");
        setShowDisableTunnelModal(false);
        setTunnelStatus({ type: "success", message: "Tunnel disabled" });
      } else {
        setTunnelStatus({ type: "error", message: data.error || "Failed to disable tunnel" });
      }
    } catch (error) {
      setTunnelStatus({ type: "error", message: error.message });
    } finally {
      setTunnelLoading(false);
    }
  };

  // u2500u2500u2500 Tailscale handlers
  const checkTailscaleInstalled = async () => {
    setTsInstalled(null);
    try {
      const res = await fetch("/api/tunnel/tailscale-check");
      if (res.ok) {
        const data = await res.json();
        setTsInstalled(data.installed);
        return data;
      }
    } catch { /* ignore */ }
    setTsInstalled(false);
    return { installed: false };
  };

  const handleInstallTailscale = async () => {
    setTsInstalling(true);
    setTsStatus(null);
    setTsInstallLog([]);
    try {
      const res = await fetch("/api/tunnel/tailscale-install", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ sudoPassword: tsSudoPassword }),
      });
      setTsSudoPassword("");

      const reader = res.body.getReader();
      const decoder = new TextDecoder();
      let buffer = "";

      while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        buffer += decoder.decode(value, { stream: true });
        const parts = buffer.split("\n\n");
        buffer = parts.pop() || "";
        for (const part of parts) {
          const lines = part.split("\n");
          let event = "progress";
          let data = null;
          for (const line of lines) {
            if (line.startsWith("event: ")) event = line.slice(7).trim();
            if (line.startsWith("data: ")) {
              try { data = JSON.parse(line.slice(6)); } catch { /* skip */ }
            }
          }
          if (!data) continue;
          if (event === "progress") {
            setTsInstallLog((prev) => [...prev.slice(-50), data.message]);
          } else if (event === "done") {
            setTsInstalled(true);
            setTsInstalling(false);
            setShowTsModal(false);
            handleConnectTailscale();
            return;
          } else if (event === "error") {
            setTsStatus({ type: "error", message: data.error || "Install failed" });
          }
        }
      }
    } catch (e) {
      setTsStatus({ type: "error", message: e.message });
    } finally {
      setTsInstalling(false);
    }
  };

  // Ping Tailscale health until reachable
  const pingTsHealth = async (url) => {
    setTsProgress("Waiting for Tailscale ready...");
    const healthUrl = `${url}/api/health`;
    const start = Date.now();
    while (Date.now() - start < TUNNEL_PING_MAX_MS) {
      await new Promise((r) => setTimeout(r, TUNNEL_PING_INTERVAL_MS));
      try {
        const ping = await fetch(healthUrl, { mode: "no-cors", cache: "no-store" });
        if (ping.ok || ping.type === "opaque") return true;
      } catch { /* not ready yet */ }
    }
    return false;
  };

  // Show inline login button instead of auto-opening popup (browsers block popups
  // opened after async work because the user gesture is lost).
  const requestUserAuth = (url, label) => {
    setTsAuthUrl(url);
    setTsAuthLabel(label);
  };

  const clearUserAuth = () => {
    setTsAuthUrl("");
    setTsAuthLabel("");
  };

  const handleConnectTailscale = async () => {
    setShowTsModal(false);
    setTsConnecting(true);
    setTsLoading(true);
    setTsStatus(null);
    setTsProgress("Connecting...");
    clearUserAuth();
    try {
      const res = await fetch("/api/tunnel/tailscale-enable", { method: "POST" });
      const data = await res.json();

      if (res.ok && data.success) {
        setTsUrl(data.tunnelUrl || "");
        const reachable = await pingTsHealth(data.tunnelUrl);
        setTsEnabled(true);
        setTsStatus(reachable ? null : { type: "warning", message: "Connected but not reachable yet." });
        return;
      }

      if (data.needsLogin && data.authUrl) {
        requestUserAuth(data.authUrl, "Open Login Page");
        setTsProgress("Login required — click \"Open Login Page\" to continue");
        for (let i = 0; i < 40; i++) {
          await new Promise((r) => setTimeout(r, 3000));
          try {
            const r2 = await fetch("/api/tunnel/tailscale-check");
            if (r2.ok) {
              const check = await r2.json();
              if (check.loggedIn) {
                clearUserAuth();
                setTsProgress("Starting funnel...");
                const res2 = await fetch("/api/tunnel/tailscale-enable", { method: "POST" });
                const data2 = await res2.json();
                if (res2.ok && data2.success) {
                  setTsUrl(data2.tunnelUrl || "");
                  const ok2 = await pingTsHealth(data2.tunnelUrl);
                  setTsEnabled(true);
                  setTsStatus(ok2 ? null : { type: "warning", message: "Connected but not reachable yet." });
                } else if (data2.funnelNotEnabled && data2.enableUrl) {
                  await pollFunnelEnable(data2.enableUrl);
                } else {
                  setTsStatus({ type: "error", message: data2.error || "Failed to start funnel" });
                }
                return;
              }
            }
          } catch { /* retry */ }
        }
        clearUserAuth();
        setTsStatus({ type: "error", message: "Login timed out. Please try again." });
        return;
      }

      if (data.funnelNotEnabled && data.enableUrl) {
        await pollFunnelEnable(data.enableUrl);
        return;
      }

      setTsStatus({ type: "error", message: data.error || "Failed to connect" });
    } catch (error) {
      setTsStatus({ type: "error", message: error.message });
    } finally {
      setTsLoading(false);
      setTsConnecting(false);
      setTsProgress("");
      clearUserAuth();
    }
  };

  const pollFunnelEnable = async (enableUrl) => {
    requestUserAuth(enableUrl, "Open Funnel Settings");
    setTsProgress("Click \"Open Funnel Settings\" to enable Funnel...");
    for (let i = 0; i < 40; i++) {
      await new Promise((r) => setTimeout(r, 3000));
      try {
        const res = await fetch("/api/tunnel/tailscale-enable", { method: "POST" });
        const data = await res.json();
        if (res.ok && data.success) {
          clearUserAuth();
          setTsUrl(data.tunnelUrl || "");
          const ok3 = await pingTsHealth(data.tunnelUrl);
          setTsEnabled(true);
          setTsStatus(ok3 ? null : { type: "warning", message: "Connected but not reachable yet." });
          return;
        }
        if (data.funnelNotEnabled) continue;
        if (data.error) {
          clearUserAuth();
          setTsStatus({ type: "error", message: data.error });
          return;
        }
      } catch { /* retry */ }
    }
    clearUserAuth();
    setTsStatus({ type: "error", message: "Timed out waiting for Funnel to be enabled." });
  };

  const handleDisableTailscale = async () => {
    setTsLoading(true);
    setTsStatus(null);
    try {
      const res = await fetch("/api/tunnel/tailscale-disable", { method: "POST" });
      const data = await res.json();
      if (res.ok) {
        setTsEnabled(false);
        setTsUrl("");
        setShowDisableTsModal(false);
        setTsStatus({ type: "success", message: "Tailscale disabled" });
      } else {
        setTsStatus({ type: "error", message: data.error || "Failed to disable Tailscale" });
      }
    } catch (e) {
      setTsStatus({ type: "error", message: e.message });
    } finally {
      setTsLoading(false);
    }
  };

  const handleOpenTsModal = async () => {
    setTsStatus(null);
    setTsInstallLog([]);
    const data = await checkTailscaleInstalled();
    if (data?.installed && data?.hasCachedPassword) {
      handleConnectTailscale();
    } else {
      setShowTsModal(true);
    }
  };

  const handleCreateKey = async () => {
    if (!newKeyName.trim()) return;
    if (newKeyModelScope === "specific" && newKeyModels.length === 0) return;

    try {
      const res = await fetch("/api/keys", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          name: newKeyName.trim(),
          endpointScope: newKeyEndpointScope,
          models: newKeyModelScope === "specific" ? newKeyModels.map(getModelValue).filter(Boolean) : null,
        }),
      });
      const data = await res.json();

      if (res.ok) {
        setCreatedKey(data.key);
        await fetchData();
        setNewKeyName("");
        setNewKeyEndpointScope("all");
        setNewKeyModelScope("all");
        setNewKeyModels([]);
        setShowAddModal(false);
      }
    } catch (error) {
      console.log("Error creating key:", error);
    }
  };

  const handleOpenEditKey = (key) => {
    setEditingKey(key);
    setEditKeyName(key.name || "");
    setEditKeyEndpointScope(key.endpointScope || "all");
    setEditKeyModelScope(Array.isArray(key.models) && key.models.length > 0 ? "specific" : "all");
    setEditKeyModels(Array.isArray(key.models) ? key.models.map(getModelValue).filter(Boolean) : []);
  };

  const handleUpdateKey = async () => {
    if (!editingKey || !editKeyName.trim()) return;
    if (editKeyModelScope === "specific" && editKeyModels.length === 0) return;
    setEditSaving(true);
    try {
      const res = await fetch(`/api/keys/${editingKey.id}`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          name: editKeyName.trim(),
          endpointScope: editKeyEndpointScope,
          models: editKeyModelScope === "specific" ? editKeyModels.map(getModelValue).filter(Boolean) : null,
        }),
      });
      if (res.ok) {
        await fetchData();
        setEditingKey(null);
      }
    } catch (error) {
      console.log("Error updating key:", error);
    } finally {
      setEditSaving(false);
    }
  };

  const handleDeleteKey = async (id) => {
    setConfirmState({
      title: "Delete API Key",
      message: "Delete this API key?",
      onConfirm: async () => {
        setConfirmState(null);
        try {
          const res = await fetch(`/api/keys/${id}`, { method: "DELETE" });
          if (res.ok) {
            setKeys(keys.filter((k) => k.id !== id));
            setVisibleKeys(prev => {
              const next = new Set(prev);
              next.delete(id);
              return next;
            });
          }
        } catch (error) {
          console.log("Error deleting key:", error);
        }
      }
    });
  };

  const handleToggleKey = async (id, isActive) => {
    try {
      const res = await fetch(`/api/keys/${id}`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ isActive }),
      });
      if (res.ok) {
        setKeys(prev => prev.map(k => k.id === id ? { ...k, isActive } : k));
      }
    } catch (error) {
      console.log("Error toggling key:", error);
    }
  };

  const maskKey = (fullKey) => {
    if (!fullKey || fullKey.length <= 10) return fullKey || "";
    return fullKey.slice(0, 6) + "•".repeat(fullKey.length - 10) + fullKey.slice(-4);
  };

  const toggleKeyVisibility = (keyId) => {
    setVisibleKeys(prev => {
      const next = new Set(prev);
      if (next.has(keyId)) next.delete(keyId);
      else next.add(keyId);
      return next;
    });
  };

  const [baseUrl, setBaseUrl] = useState("/v1");

  // Hydration fix: Only access window on client side
  useEffect(() => {
    if (typeof window !== "undefined") {
      setBaseUrl(`${window.location.origin}/v1`);
    }
  }, []);

  if (loading) {
    return (
      <div className="grid gap-4 lg:grid-cols-[minmax(0,1.1fr)_minmax(0,1fr)] lg:gap-6">
        <CardSkeleton />
        <CardSkeleton />
      </div>
    );
  }

  const currentEndpoint = baseUrl;
  const activeKeyCount = keys.filter((k) => k.isActive !== false).length;

  const pauseOrResume = (key, checked) => {
    if (key.isActive && !checked) {
      setConfirmState({
        title: "Pause API Key",
        message: `Pause API key "${key.name}"?\n\nThis key will stop working immediately but can be resumed later.`,
        onConfirm: async () => {
          setConfirmState(null);
          handleToggleKey(key.id, checked);
        },
      });
    } else {
      handleToggleKey(key.id, checked);
    }
  };

  return (
    <div className="grid gap-4 lg:grid-cols-[minmax(0,1.1fr)_minmax(0,1fr)] lg:gap-6 lg:items-start">
      {/* ── Connection: the one thing every client needs ── */}
      <section className="flex flex-col gap-4 lg:sticky lg:top-36">
        <div className="relative overflow-hidden rounded-ic-tile bg-ic-sidebar p-5 sm:p-7 text-white">
          <div className="absolute -right-10 -top-10 size-40 rounded-full bg-ic-brand/40 blur-2xl" aria-hidden="true" />
          <div className="relative">
            <div className="flex items-center gap-2 text-[13px] font-bold text-violet-200">
              <span className="material-symbols-outlined text-[18px]">api</span>
              Base URL
              <span className="ml-auto inline-flex items-center gap-1.5 rounded-sm bg-emerald-400/15 px-2.5 h-6 text-[11px] text-emerald-300">
                <span className="size-1.5 rounded-full bg-emerald-400" />Online
              </span>
            </div>
            <p className="mt-3 font-mono text-[17px] sm:text-xl leading-snug break-all text-white">{currentEndpoint}</p>
            <p className="mt-2 text-[13px] text-slate-400">
              Works with any OpenAI-compatible client. Anthropic and Gemini formats are translated automatically.
            </p>
            <button
              type="button"
              onClick={() => copy(currentEndpoint, "local_url")}
              className="mt-5 inline-flex w-full sm:w-auto items-center justify-center gap-2 h-12 sm:h-11 px-5 rounded-ic-control bg-ic-brand hover:bg-ic-brand-hover text-white text-sm font-bold transition-colors"
            >
              <span className="material-symbols-outlined text-[20px]">{copied === "local_url" ? "check" : "content_copy"}</span>
              {copied === "local_url" ? "Copied" : "Copy base URL"}
            </button>
          </div>
        </div>

        {/* At-a-glance numbers */}
        <div className="grid grid-cols-3 gap-2 sm:gap-3">
          {[
            { label: "Keys", value: keys.length, icon: "key" },
            { label: "Active", value: activeKeyCount, icon: "bolt" },
            { label: "Auth", value: requireApiKey ? "On" : "Off", icon: requireApiKey ? "lock" : "lock_open", warn: !requireApiKey },
          ].map((stat) => (
            <div key={stat.label} className="rounded-ic-card border border-ic-border bg-ic-surface p-3 sm:p-4">
              <span className={`material-symbols-outlined text-[20px] ${stat.warn ? "text-ic-warning" : "text-ic-brand-text"}`}>{stat.icon}</span>
              <p className="mt-1 text-xl sm:text-2xl font-bold text-ic-ink leading-none">{stat.value}</p>
              <p className="mt-1 text-xs text-ic-muted">{stat.label}</p>
            </div>
          ))}
        </div>

        {/* Access policy */}
        <div id="require-api-key" className="rounded-ic-card border border-ic-border bg-ic-surface">
          <div className="flex items-center gap-3 p-4">
            <span className="grid place-items-center size-10 shrink-0 rounded-ic-control bg-ic-brand-soft text-ic-brand-text">
              <span className="material-symbols-outlined text-[20px]">shield_lock</span>
            </span>
            <div className="min-w-0 flex-1">
              <p className="text-sm font-bold text-ic-ink">Require API key</p>
              <p className="text-xs text-ic-muted">Requests without a valid key are rejected</p>
            </div>
            <Toggle checked={requireApiKey} onChange={() => handleRequireApiKey(!requireApiKey)} label={undefined} />
          </div>
          {(tunnelEnabled || tsEnabled) && (
            <div className="flex items-center gap-3 p-4 border-t border-ic-border">
              <span className="grid place-items-center size-10 shrink-0 rounded-ic-control bg-ic-surface-2 text-ic-muted">
                <span className="material-symbols-outlined text-[20px]">public</span>
              </span>
              <div className="min-w-0 flex-1 flex items-center gap-1.5">
                <p className="text-sm font-bold text-ic-ink">Dashboard via tunnel</p>
                <Tooltip text="When enabled, the dashboard can be accessed through your tunnel or Tailscale URL (login still required). When disabled, dashboard access via tunnel/Tailscale is completely blocked." />
              </div>
              <Toggle checked={tunnelDashboardAccess} onChange={() => handleTunnelDashboardAccess(!tunnelDashboardAccess)} />
            </div>
          )}
          {((isRemoteHost && !requireApiKey) || tunnelEnabled || tsEnabled) && (
            <div className="flex flex-col gap-2 p-4 border-t border-ic-border">
              {isRemoteHost && !requireApiKey && <SecurityWarning message="Endpoint is exposed without an API key." />}
              {(tunnelEnabled || tsEnabled) && !requireApiKey && (
                <SecurityWarning message="Require API key is disabled — your endpoint is publicly accessible without authentication." />
              )}
              {(tunnelEnabled || tsEnabled) && (!requireLogin || !hasPassword) && (
                <SecurityWarning
                  message={!requireLogin
                    ? "Require login is disabled — anyone can access your dashboard via tunnel."
                    : "Dashboard uses the default password — change it in Profile settings."}
                  action={{ label: !requireLogin ? "Enable" : "Change password", href: "/dashboard/profile" }}
                />
              )}
            </div>
          )}
        </div>
      </section>

      {/* ── Keys ── */}
      <section className="flex flex-col gap-3 min-w-0">
        <div className="flex items-center justify-between gap-3 pt-2 lg:pt-0">
          <div>
            <h2 className="text-lg font-bold text-ic-ink">API keys</h2>
            <p className="text-xs text-ic-muted">{keys.length} total · {activeKeyCount} active</p>
          </div>
          <Button icon="add" onClick={() => setShowAddModal(true)}>New key</Button>
        </div>

        {keys.length === 0 ? (
          <div className="flex flex-col items-center text-center rounded-ic-card border border-dashed border-ic-border-strong bg-ic-surface px-6 py-12">
            <span className="grid place-items-center size-14 rounded-full bg-ic-brand-soft text-ic-brand-text mb-4">
              <span className="material-symbols-outlined text-[28px]">vpn_key</span>
            </span>
            <p className="font-bold text-ic-ink">No API keys yet</p>
            <p className="text-sm text-ic-muted mt-1 mb-5">Create a key, then paste it into your client with the base URL.</p>
            <Button icon="add" onClick={() => setShowAddModal(true)}>Create first key</Button>
          </div>
        ) : (
          <ul className="flex flex-col gap-3">
            {keys.map((key) => {
              const active = key.isActive !== false;
              const visible = visibleKeys.has(key.id);
              const scopedModels = Array.isArray(key.models) && key.models.length > 0;
              const endpointScope = key.endpointScope === "openai" ? "OpenAI only" : key.endpointScope === "anthropic" ? "Anthropic only" : "All endpoints";
              return (
                <li key={key.id} className={`rounded-ic-card border bg-ic-surface ${active ? "border-ic-border" : "border-dashed border-ic-border-strong"}`}>
                  <div className="flex items-start gap-3 p-4 pb-3">
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-2">
                        <p className="truncate text-[15px] font-bold text-ic-ink">{key.name}</p>
                        <Badge size="sm" dot variant={active ? "success" : "warning"}>{active ? "Active" : "Paused"}</Badge>
                      </div>
                      <div className="mt-2 flex flex-wrap gap-1.5">
                        <Badge size="sm" icon="hub">{endpointScope}</Badge>
                        {scopedModels ? (
                          <span title={`Allowed models:\n${key.models.map(getModelValue).join("\n")}`}>
                            <Badge size="sm" variant="primary" icon="tune">{key.models.length} model{key.models.length > 1 ? "s" : ""}</Badge>
                          </span>
                        ) : (
                          <Badge size="sm" variant="info" icon="all_inclusive">All models</Badge>
                        )}
                      </div>
                    </div>
                    <Toggle checked={key.isActive ?? true} onChange={(checked) => pauseOrResume(key, checked)} />
                  </div>

                  <div className="mx-4 flex items-center gap-1 rounded-ic-control bg-ic-surface-2 pl-3">
                    <code className="min-w-0 flex-1 truncate py-2.5 font-mono text-[13px] text-ic-ink-soft">
                      {visible ? key.key : maskKey(key.key)}
                    </code>
                    <IconButton size="sm" icon={visible ? "visibility_off" : "visibility"} label={visible ? "Hide key" : "Show key"} onClick={() => toggleKeyVisibility(key.id)} />
                    <IconButton size="sm" icon={copied === key.id ? "check" : "content_copy"} label="Copy key" onClick={() => copy(key.key, key.id)} />
                  </div>

                  <div className="flex items-center gap-1 px-2 py-2 mt-2 border-t border-ic-border">
                    <span className="flex-1 px-2 text-xs text-ic-muted">Created {new Date(key.createdAt).toLocaleDateString()}</span>
                    <Button size="sm" variant="ghost" icon="tune" onClick={() => handleOpenEditKey(key)}>Scope</Button>
                    <Button size="sm" variant="ghost" icon="delete" className="text-ic-danger hover:bg-ic-danger/10 hover:text-ic-danger" onClick={() => handleDeleteKey(key.id)}>Delete</Button>
                  </div>
                </li>
              );
            })}
          </ul>
        )}
      </section>

      {/* Add Key Modal */}
      <Modal
        isOpen={showAddModal}
        title="Create API Key"
        closeOnOverlay={false}
        onClose={() => {
          setShowAddModal(false);
          setNewKeyName("");
          setNewKeyEndpointScope("all");
          setNewKeyModelScope("all");
          setNewKeyModels([]);
        }}
      >
        <div className="flex flex-col gap-4">
          <Input
            label="Key Name"
            value={newKeyName}
            onChange={(e) => setNewKeyName(e.target.value)}
            placeholder="e.g. Cursor Pro, Cline Anthropic, NextChat"
          />

          {/* Endpoint Protocol Scope */}
          <div>
            <label className="text-xs font-semibold text-text-muted mb-1.5 block">
              Endpoint Protocol Access
            </label>
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
              <button
                type="button"
                onClick={() => setNewKeyEndpointScope("all")}
                className={`p-2.5 rounded-sm border text-left transition-all flex flex-col gap-1 cursor-pointer ${
                  newKeyEndpointScope === "all"
                    ? "border-primary bg-primary/5 text-text-main shadow-xs"
                    : "border-border bg-surface-2 text-text-muted hover:border-text-muted/40"
                }`}
              >
                <div className="flex items-center gap-1.5">
                  <span className="material-symbols-outlined text-[16px] text-primary">public</span>
                  <span className="text-xs font-semibold">All Endpoints</span>
                </div>
                <span className="text-[10px] opacity-75">OpenAI + Anthropic</span>
              </button>

              <button
                type="button"
                onClick={() => setNewKeyEndpointScope("openai")}
                className={`p-2.5 rounded-sm border text-left transition-all flex flex-col gap-1 cursor-pointer ${
                  newKeyEndpointScope === "openai"
                    ? "border-ic-success bg-ic-success/10 text-ic-success shadow-xs"
                    : "border-border bg-surface-2 text-text-muted hover:border-text-muted/40"
                }`}
              >
                <div className="flex items-center gap-1.5">
                  <span className="material-symbols-outlined text-[16px] text-ic-success">smart_toy</span>
                  <span className="text-xs font-semibold">OpenAI Only</span>
                </div>
                <span className="text-[10px] opacity-75">/v1/chat/completions</span>
              </button>

              <button
                type="button"
                onClick={() => setNewKeyEndpointScope("anthropic")}
                className={`p-2.5 rounded-sm border text-left transition-all flex flex-col gap-1 cursor-pointer ${
                  newKeyEndpointScope === "anthropic"
                    ? "border-ic-warning bg-ic-warning/10 text-ic-warning shadow-xs"
                    : "border-border bg-surface-2 text-text-muted hover:border-text-muted/40"
                }`}
              >
                <div className="flex items-center gap-1.5">
                  <span className="material-symbols-outlined text-[16px] text-ic-warning">psychology</span>
                  <span className="text-xs font-semibold">Anthropic Only</span>
                </div>
                <span className="text-[10px] opacity-75">/v1/messages</span>
              </button>
            </div>
          </div>

          {/* Model Access Scope */}
          <div>
            <label className="text-xs font-semibold text-text-muted mb-1.5 block">
              Model Scope
            </label>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 mb-2">
              <button
                type="button"
                onClick={() => setNewKeyModelScope("all")}
                className={`p-2.5 rounded-sm border text-left transition-all flex flex-col gap-1 cursor-pointer ${
                  newKeyModelScope === "all"
                    ? "border-primary bg-primary/5 text-text-main shadow-xs"
                    : "border-border bg-surface-2 text-text-muted hover:border-text-muted/40"
                }`}
              >
                <div className="flex items-center gap-1.5">
                  <span className="material-symbols-outlined text-[16px] text-primary">all_inclusive</span>
                  <span className="text-xs font-semibold">All Models</span>
                </div>
                <span className="text-[10px] opacity-75">Full access to current & future models</span>
              </button>

              <button
                type="button"
                onClick={() => setNewKeyModelScope("specific")}
                className={`p-2.5 rounded-sm border text-left transition-all flex flex-col gap-1 cursor-pointer ${
                  newKeyModelScope === "specific"
                    ? "border-primary bg-primary/5 text-text-main shadow-xs"
                    : "border-border bg-surface-2 text-text-muted hover:border-text-muted/40"
                }`}
              >
                <div className="flex items-center gap-1.5">
                  <span className="material-symbols-outlined text-[16px] text-ic-brand-text">tune</span>
                  <span className="text-xs font-semibold">Specific Models</span>
                </div>
                <span className="text-[10px] opacity-75">Restrict to selected list ({newKeyModels.length})</span>
              </button>
            </div>

            {newKeyModelScope === "specific" && (
              <div className="p-3 rounded-sm border border-border bg-background flex flex-col gap-2.5">
                <div className="flex items-center justify-between">
                  <span className="text-xs font-medium text-text-muted">
                    {newKeyModels.length} model{newKeyModels.length !== 1 ? "s" : ""} selected
                  </span>
                  <div className="flex items-center gap-2">
                    {newKeyModels.length > 0 && (
                      <button
                        type="button"
                        onClick={() => setNewKeyModels([])}
                        className="text-[11px] text-ic-danger hover:underline cursor-pointer"
                      >
                        Clear
                      </button>
                    )}
                    <Button
                      size="sm"
                      variant="secondary"
                      icon="layers"
                      onClick={() => setShowModelSelectModal(true)}
                    >
                      Select Models
                    </Button>
                  </div>
                </div>

                {newKeyModels.length === 0 ? (
                  <p className="text-xs text-ic-warning bg-ic-warning/10 p-2 rounded border border-ic-warning/20">
                    ⚠️ Please select at least one model, or switch back to &quot;All Models&quot;.
                  </p>
                ) : (
                  <div className="flex flex-wrap gap-1.5 max-h-32 overflow-y-auto p-1 border border-border/50 rounded bg-surface-2/50">
                    {newKeyModels.map((m, idx) => {
                      const displayVal = getModelValue(m);
                      return (
                        <span
                          key={`${displayVal}-${idx}`}
                          className="inline-flex items-center gap-1 px-2 py-1 rounded bg-surface border border-border text-xs font-mono"
                        >
                          <span>{displayVal}</span>
                          <button
                            type="button"
                            onClick={() => setNewKeyModels(newKeyModels.filter((item) => getModelValue(item) !== displayVal))}
                            className="hover:text-ic-danger cursor-pointer"
                          >
                            <span className="material-symbols-outlined text-[14px]">close</span>
                          </button>
                        </span>
                      );
                    })}
                  </div>
                )}
              </div>
            )}
          </div>

          <div className="flex gap-2 mt-2">
            <Button
              onClick={handleCreateKey}
              fullWidth
              disabled={!newKeyName.trim() || (newKeyModelScope === "specific" && newKeyModels.length === 0)}
            >
              Create
            </Button>
            <Button
              onClick={() => {
                setShowAddModal(false);
                setNewKeyName("");
                setNewKeyEndpointScope("all");
                setNewKeyModelScope("all");
                setNewKeyModels([]);
              }}
              variant="ghost"
              fullWidth
            >
              Cancel
            </Button>
          </div>
        </div>
      </Modal>

      {/* Created Key Modal */}
      <Modal
        isOpen={!!createdKey}
        title="API Key Created"
        onClose={() => setCreatedKey(null)}
      >
        <div className="flex flex-col gap-4">
          <div className="bg-ic-warning/10 border border-ic-warning/25 rounded-sm p-4">
            <p className="text-sm text-ic-warning mb-2 font-medium">
              Save this key now!
            </p>
            <p className="text-sm text-ic-warning">
              This is the only time you will see this key. Store it securely.
            </p>
          </div>
          <div className="flex gap-2">
            <Input
              value={createdKey || ""}
              readOnly
              className="flex-1 font-mono text-sm"
            />
            <Button
              variant="secondary"
              icon={copied === "created_key" ? "check" : "content_copy"}
              onClick={() => copy(createdKey, "created_key")}
            >
              {copied === "created_key" ? "Copied!" : "Copy"}
            </Button>
          </div>
          <Button onClick={() => setCreatedKey(null)} fullWidth>
            Done
          </Button>
        </div>
      </Modal>

      {/* Enable Tunnel Modal */}
      <Modal
        isOpen={showEnableTunnelModal}
        title="Enable Tunnel"
        onClose={() => setShowEnableTunnelModal(false)}
      >
        <div className="flex flex-col gap-4">
          <div className="bg-surface-2 border border-border-subtle rounded-sm p-4">
            <div className="flex items-start gap-3">
              <span className="material-symbols-outlined text-primary">cloud_upload</span>
              <div>
                <p className="text-sm text-text-main font-medium mb-1">
                  Cloudflare Tunnel
                </p>
                <p className="text-sm text-text-muted">
                  Expose your local IrengRouter to the internet. No port forwarding, no static IP needed. Share endpoint URL with your team or use it in Cursor, Cline, and other AI tools from anywhere.
                </p>
              </div>
            </div>
          </div>

          <div className="grid grid-cols-2 gap-3">
            {TUNNEL_BENEFITS.map((benefit) => (
              <div key={benefit.title} className="flex flex-col items-center text-center p-3 rounded-sm bg-sidebar/50">
                <span className="material-symbols-outlined text-xl text-primary mb-1">{benefit.icon}</span>
                <p className="text-xs font-semibold">{benefit.title}</p>
                <p className="text-xs text-text-muted">{benefit.desc}</p>
              </div>
            ))}
          </div>

          <p className="text-xs text-text-muted">
            Requires outbound port 7844 (TCP/UDP). Connection may take 10-30s.
          </p>

          <div className="flex gap-2">
            <Button onClick={handleEnableTunnel} fullWidth>
              Start Tunnel
            </Button>
            <Button onClick={() => setShowEnableTunnelModal(false)} variant="ghost" fullWidth>Cancel</Button>
          </div>
        </div>
      </Modal>

      {/* Disable Cloudflare Tunnel Modal */}
      <Modal
        isOpen={showDisableTunnelModal}
        title="Disable Tunnel"
        onClose={() => !tunnelLoading && setShowDisableTunnelModal(false)}
      >
        <div className="flex flex-col gap-4">
          <p className="text-sm text-text-muted">The Cloudflare tunnel will be disconnected. Remote access via tunnel URL will stop working.</p>
          <div className="flex gap-2">
            <Button onClick={handleDisableTunnel} fullWidth disabled={tunnelLoading} variant="danger">
              {tunnelLoading ? "Disabling..." : "Disable"}
            </Button>
            <Button onClick={() => setShowDisableTunnelModal(false)} variant="ghost" fullWidth disabled={tunnelLoading}>Cancel</Button>
          </div>
        </div>
      </Modal>

      {/* Tailscale Modal */}
      <Modal
        isOpen={showTsModal}
        title="Tailscale Funnel"
        onClose={() => { if (!tsInstalling) { setShowTsModal(false); setTsSudoPassword(""); setTsStatus(null); } }}
      >
        <div className="flex flex-col gap-4">
          {/* Checking state */}
          {tsInstalled === null && (
            <p className="text-sm text-text-muted flex items-center gap-2">
              <span className="material-symbols-outlined animate-spin text-sm">progress_activity</span>
              Checking...
            </p>
          )}

          {/* Not installed */}
          {tsInstalled === false && !tsInstalling && (
            <div className="flex flex-col gap-3">
              <p className="text-sm text-text-muted">Tailscale is not installed. Install it to enable Funnel.</p>
              <div className="flex gap-2">
                <Button onClick={handleInstallTailscale} fullWidth>
                  Install Tailscale
                </Button>
                <Button onClick={() => setShowTsModal(false)} variant="ghost" fullWidth>Cancel</Button>
              </div>
            </div>
          )}

          {/* Installing with progress log */}
          {tsInstalling && (
            <div className="flex flex-col gap-2">
              <div className="flex items-center gap-2 text-sm text-text-muted">
                <span className="material-symbols-outlined animate-spin text-sm">progress_activity</span>
                Installing Tailscale...
              </div>
              {tsInstallLog.length > 0 && (
                <div ref={tsLogRef} className="bg-ic-surface-2 rounded p-2 max-h-40 overflow-y-auto font-mono text-xs text-text-muted">
                  {tsInstallLog.map((line, i) => (
                    <div key={i}>{line}</div>
                  ))}
                </div>
              )}
            </div>
          )}

          {/* Installed: show Connect button */}
          {tsInstalled === true && !tsInstalling && (
            <div className="flex flex-col gap-3">
              <div className="flex items-center gap-2 text-sm text-ic-success">
                <span className="material-symbols-outlined text-[16px]">check_circle</span>
                Tailscale installed
              </div>
              <div className="flex gap-2">
                <Button
                  onClick={() => handleConnectTailscale()}
                  fullWidth
                >
                  Connect
                </Button>
                <Button onClick={() => setShowTsModal(false)} variant="ghost" fullWidth>Cancel</Button>
              </div>
            </div>
          )}

          {tsStatus && <StatusAlert status={tsStatus} />}
        </div>
      </Modal>

      {/* Disable Tailscale Modal */}
      <Modal
        isOpen={showDisableTsModal}
        title="Disable Tailscale"
        onClose={() => !tsLoading && setShowDisableTsModal(false)}
      >
        <div className="flex flex-col gap-4">
          <p className="text-sm text-text-muted">Tailscale Funnel will be stopped. Remote access via Tailscale URL will stop working.</p>
          <div className="flex gap-2">
            <Button onClick={handleDisableTailscale} fullWidth disabled={tsLoading} variant="danger">
              {tsLoading ? "Disabling..." : "Disable"}
            </Button>
            <Button onClick={() => setShowDisableTsModal(false)} variant="ghost" fullWidth disabled={tsLoading}>Cancel</Button>
          </div>
        </div>
      </Modal>

      {/* Edit Key Modal */}
      <Modal
        isOpen={!!editingKey}
        title="Edit API Key Scope"
        closeOnOverlay={false}
        onClose={() => setEditingKey(null)}
      >
        <div className="flex flex-col gap-4">
          <Input
            label="Key Name"
            value={editKeyName}
            onChange={(e) => setEditKeyName(e.target.value)}
            placeholder="Production Key"
          />

          {/* Endpoint Protocol Scope */}
          <div>
            <label className="text-xs font-semibold text-text-muted mb-1.5 block">
              Endpoint Protocol Access
            </label>
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
              <button
                type="button"
                onClick={() => setEditKeyEndpointScope("all")}
                className={`p-2.5 rounded-sm border text-left transition-all flex flex-col gap-1 cursor-pointer ${
                  editKeyEndpointScope === "all"
                    ? "border-primary bg-primary/5 text-text-main shadow-xs"
                    : "border-border bg-surface-2 text-text-muted hover:border-text-muted/40"
                }`}
              >
                <div className="flex items-center gap-1.5">
                  <span className="material-symbols-outlined text-[16px] text-primary">public</span>
                  <span className="text-xs font-semibold">All Endpoints</span>
                </div>
                <span className="text-[10px] opacity-75">OpenAI + Anthropic</span>
              </button>

              <button
                type="button"
                onClick={() => setEditKeyEndpointScope("openai")}
                className={`p-2.5 rounded-sm border text-left transition-all flex flex-col gap-1 cursor-pointer ${
                  editKeyEndpointScope === "openai"
                    ? "border-ic-success bg-ic-success/10 text-ic-success shadow-xs"
                    : "border-border bg-surface-2 text-text-muted hover:border-text-muted/40"
                }`}
              >
                <div className="flex items-center gap-1.5">
                  <span className="material-symbols-outlined text-[16px] text-ic-success">smart_toy</span>
                  <span className="text-xs font-semibold">OpenAI Only</span>
                </div>
                <span className="text-[10px] opacity-75">/v1/chat/completions</span>
              </button>

              <button
                type="button"
                onClick={() => setEditKeyEndpointScope("anthropic")}
                className={`p-2.5 rounded-sm border text-left transition-all flex flex-col gap-1 cursor-pointer ${
                  editKeyEndpointScope === "anthropic"
                    ? "border-ic-warning bg-ic-warning/10 text-ic-warning shadow-xs"
                    : "border-border bg-surface-2 text-text-muted hover:border-text-muted/40"
                }`}
              >
                <div className="flex items-center gap-1.5">
                  <span className="material-symbols-outlined text-[16px] text-ic-warning">psychology</span>
                  <span className="text-xs font-semibold">Anthropic Only</span>
                </div>
                <span className="text-[10px] opacity-75">/v1/messages</span>
              </button>
            </div>
          </div>

          {/* Model Access Scope */}
          <div>
            <label className="text-xs font-semibold text-text-muted mb-1.5 block">
              Model Scope
            </label>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 mb-2">
              <button
                type="button"
                onClick={() => setEditKeyModelScope("all")}
                className={`p-2.5 rounded-sm border text-left transition-all flex flex-col gap-1 cursor-pointer ${
                  editKeyModelScope === "all"
                    ? "border-primary bg-primary/5 text-text-main shadow-xs"
                    : "border-border bg-surface-2 text-text-muted hover:border-text-muted/40"
                }`}
              >
                <div className="flex items-center gap-1.5">
                  <span className="material-symbols-outlined text-[16px] text-primary">all_inclusive</span>
                  <span className="text-xs font-semibold">All Models</span>
                </div>
                <span className="text-[10px] opacity-75">Full access to current & future models</span>
              </button>

              <button
                type="button"
                onClick={() => setEditKeyModelScope("specific")}
                className={`p-2.5 rounded-sm border text-left transition-all flex flex-col gap-1 cursor-pointer ${
                  editKeyModelScope === "specific"
                    ? "border-primary bg-primary/5 text-text-main shadow-xs"
                    : "border-border bg-surface-2 text-text-muted hover:border-text-muted/40"
                }`}
              >
                <div className="flex items-center gap-1.5">
                  <span className="material-symbols-outlined text-[16px] text-ic-brand-text">tune</span>
                  <span className="text-xs font-semibold">Specific Models</span>
                </div>
                <span className="text-[10px] opacity-75">Restrict to selected list ({editKeyModels.length})</span>
              </button>
            </div>

            {editKeyModelScope === "specific" && (
              <div className="p-3 rounded-sm border border-border bg-background flex flex-col gap-2.5">
                <div className="flex items-center justify-between">
                  <span className="text-xs font-medium text-text-muted">
                    {editKeyModels.length} model{editKeyModels.length !== 1 ? "s" : ""} selected
                  </span>
                  <div className="flex items-center gap-2">
                    {editKeyModels.length > 0 && (
                      <button
                        type="button"
                        onClick={() => setEditKeyModels([])}
                        className="text-[11px] text-ic-danger hover:underline cursor-pointer"
                      >
                        Clear
                      </button>
                    )}
                    <Button
                      size="sm"
                      variant="secondary"
                      icon="layers"
                      onClick={() => setShowEditModelSelectModal(true)}
                    >
                      Select Models
                    </Button>
                  </div>
                </div>

                {editKeyModels.length === 0 ? (
                  <p className="text-xs text-ic-warning bg-ic-warning/10 p-2 rounded border border-ic-warning/20">
                    ⚠️ Please select at least one model, or switch back to &quot;All Models&quot;.
                  </p>
                ) : (
                  <div className="flex flex-wrap gap-1.5 max-h-32 overflow-y-auto p-1 border border-border/50 rounded bg-surface-2/50">
                    {editKeyModels.map((m, idx) => {
                      const displayVal = getModelValue(m);
                      return (
                        <span
                          key={`${displayVal}-${idx}`}
                          className="inline-flex items-center gap-1 px-2 py-1 rounded bg-surface border border-border text-xs font-mono"
                        >
                          <span>{displayVal}</span>
                          <button
                            type="button"
                            onClick={() => setEditKeyModels(editKeyModels.filter((item) => getModelValue(item) !== displayVal))}
                            className="hover:text-ic-danger cursor-pointer"
                          >
                            <span className="material-symbols-outlined text-[14px]">close</span>
                          </button>
                        </span>
                      );
                    })}
                  </div>
                )}
              </div>
            )}
          </div>

          <div className="flex gap-2 mt-2">
            <Button
              onClick={handleUpdateKey}
              fullWidth
              disabled={!editKeyName.trim() || (editKeyModelScope === "specific" && editKeyModels.length === 0) || editSaving}
            >
              {editSaving ? "Saving..." : "Save Changes"}
            </Button>
            <Button
              onClick={() => setEditingKey(null)}
              variant="ghost"
              fullWidth
              disabled={editSaving}
            >
              Cancel
            </Button>
          </div>
        </div>
      </Modal>

      {/* Model Select Modal for Create Key */}
      {showModelSelectModal && (
        <ModelSelectModal
          isOpen={showModelSelectModal}
          onClose={() => setShowModelSelectModal(false)}
          onSelect={(selected) => {
            const val = getModelValue(selected);
            if (val && !newKeyModels.some((m) => getModelValue(m) === val)) {
              setNewKeyModels([...newKeyModels, val]);
            }
          }}
          onDeselect={(deselected) => {
            const val = getModelValue(deselected);
            setNewKeyModels(newKeyModels.filter((m) => getModelValue(m) !== val));
          }}
          activeProviders={activeProviders}
          modelAliases={modelAliases}
          title="Select Allowed Models"
          addedModelValues={newKeyModels.map(getModelValue)}
          closeOnSelect={false}
        />
      )}

      {/* Model Select Modal for Edit Key */}
      {showEditModelSelectModal && (
        <ModelSelectModal
          isOpen={showEditModelSelectModal}
          onClose={() => setShowEditModelSelectModal(false)}
          onSelect={(selected) => {
            const val = getModelValue(selected);
            if (val && !editKeyModels.some((m) => getModelValue(m) === val)) {
              setEditKeyModels([...editKeyModels, val]);
            }
          }}
          onDeselect={(deselected) => {
            const val = getModelValue(deselected);
            setEditKeyModels(editKeyModels.filter((m) => getModelValue(m) !== val));
          }}
          activeProviders={activeProviders}
          modelAliases={modelAliases}
          title="Select Allowed Models"
          addedModelValues={editKeyModels.map(getModelValue)}
          closeOnSelect={false}
        />
      )}

      <ConfirmModal
        isOpen={!!confirmState}
        onClose={() => setConfirmState(null)}
        onConfirm={confirmState?.onConfirm}
        title={confirmState?.title || "Confirm"}
        message={confirmState?.message}
        variant="danger"
      />
    </div>
  );
}


APIPageClient.propTypes = {
  machineId: PropTypes.string.isRequired,
};
