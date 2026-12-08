import { useState } from "react";
import { createPortal } from "react-dom";
import { UPDATER_CONFIG } from "@/shared/constants/config";
import { useCopyToClipboard } from "@/shared/hooks/useCopyToClipboard";
import Button from "../Button";
import { ConfirmModal } from "../Modal";

const INSTALL_CMD = UPDATER_CONFIG.installCmdLatest;

// Update notice + manual install flow: copy the install command, then stop the server.
export function useUpdateFlow(update) {
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [panelOpen, setPanelOpen] = useState(false);
  const [countdown, setCountdown] = useState(0);
  const [disconnected, setDisconnected] = useState(false);
  const { copied, copy } = useCopyToClipboard(2000);

  const copyAndShutdown = async () => {
    try { await navigator.clipboard.writeText(INSTALL_CMD); } catch { /* clipboard blocked */ }
    copy(INSTALL_CMD);
    let remaining = UPDATER_CONFIG.shutdownCountdownSec;
    setCountdown(remaining);
    const timer = setInterval(() => {
      remaining -= 1;
      setCountdown(remaining);
      if (remaining <= 0) {
        clearInterval(timer);
        fetch("/api/version/shutdown", { method: "POST" }).catch(() => {});
        setDisconnected(true);
      }
    }, 1000);
  };

  const ui = (
    <>
      <ConfirmModal
        isOpen={confirmOpen}
        onClose={() => setConfirmOpen(false)}
        onConfirm={() => { setConfirmOpen(false); setPanelOpen(true); }}
        title="Update IrengRouter"
        message={`Show the install command for v${update?.latestVersion || ""}? You copy it, the server stops, and you run it in a terminal.`}
        confirmText="Show command"
        variant="primary"
      />
      {(panelOpen || disconnected) && createPortal(
        <div className="fixed inset-0 z-[90] flex items-end sm:items-center justify-center bg-slate-950/70 sm:p-6">
          <div className="w-full sm:max-w-lg rounded-t-ic-tile sm:rounded-ic-tile bg-ic-sidebar text-ic-console-text p-5 sm:p-6 pb-[max(1.25rem,env(safe-area-inset-bottom))] sheet-up sm:pop-in">
            <div className="flex items-center gap-3 mb-4">
              <div className="grid place-items-center size-11 rounded-full bg-ic-brand/25 text-violet-300">
                <span className="material-symbols-outlined">system_update_alt</span>
              </div>
              <div className="min-w-0">
                <h2 className="text-lg font-bold text-white">Update to v{update?.latestVersion}</h2>
                <p className="text-xs text-slate-400">
                  {disconnected
                    ? "Server stopped. Paste the command into a terminal."
                    : countdown > 0
                      ? `Command copied. Server stops in ${countdown}s…`
                      : "Copy the command; the server stops so the installer can replace it."}
                </p>
              </div>
            </div>
            <pre className="whitespace-pre-wrap break-all rounded-ic-control bg-white/5 px-3 py-2.5 text-[13px] text-violet-200 mb-4">{INSTALL_CMD}</pre>
            <ol className="text-[13px] text-slate-300 space-y-1 list-decimal list-inside mb-5">
              <li>Tap <strong className="text-white">Copy &amp; shut down</strong>.</li>
              <li>Paste the command into a terminal and run it.</li>
              <li>Start <code className="text-emerald-300">9router</code> again.</li>
            </ol>
            {disconnected ? (
              <Button fullWidth onClick={() => globalThis.location.reload()}>Reload page</Button>
            ) : (
              <div className="flex gap-2">
                <Button variant="ghost" className="text-slate-200 hover:bg-white/10 hover:text-white" onClick={() => { setPanelOpen(false); setCountdown(0); }} disabled={countdown > 0}>
                  Cancel
                </Button>
                <Button fullWidth onClick={copyAndShutdown} disabled={countdown > 0}>
                  {copied ? "Copied — shutting down…" : countdown > 0 ? `Shutting down in ${countdown}s` : "Copy & shut down"}
                </Button>
              </div>
            )}
          </div>
        </div>,
        document.body
      )}
    </>
  );

  return { open: () => setConfirmOpen(true), ui, installCmd: INSTALL_CMD };
}
