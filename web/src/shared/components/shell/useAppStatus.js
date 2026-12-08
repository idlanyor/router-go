import { useEffect, useState } from "react";

// Shared, fetched once per shell mount: who is signed in, update availability, optional pages.
export function useAppStatus() {
  const [status, setStatus] = useState({ displayName: "", loginMethod: "", update: null, enableTranslator: false });

  useEffect(() => {
    let cancelled = false;
    const merge = (patch) => { if (!cancelled) setStatus((s) => ({ ...s, ...patch })); };

    fetch("/api/auth/status", { cache: "no-store" })
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => d && merge({
        displayName: d.displayName || d.samlName || d.samlEmail || d.oidcName || d.oidcEmail || "",
        loginMethod: d.loginMethod || "",
      }))
      .catch(() => {});
    fetch("/api/version")
      .then((r) => r.json())
      .then((d) => d?.hasUpdate && merge({ update: { ...d, latestVersion: d.latestVersion || d.latest } }))
      .catch(() => {});
    fetch("/api/settings")
      .then((r) => r.json())
      .then((d) => d?.enableTranslator && merge({ enableTranslator: true }))
      .catch(() => {});

    return () => { cancelled = true; };
  }, []);

  return status;
}

export async function logout() {
  try {
    const res = await fetch("/api/auth/logout", { method: "POST" });
    if (res.ok) window.location.assign("/login");
  } catch (err) {
    console.error("Failed to logout:", err);
  }
}
