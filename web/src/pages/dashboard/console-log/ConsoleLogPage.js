import { useState, useEffect, useRef } from "react";
import { Button } from "@/shared/components";
import { CONSOLE_LOG_CONFIG } from "@/shared/constants/config";

// The console is always on the dark `sidebar` ground, so use fixed light hues (not theme tokens).
const LOG_LEVEL_COLORS = {
  LOG: "text-ic-console-text",
  INFO: "text-sky-300",
  WARN: "text-amber-300",
  ERROR: "text-red-300",
  DEBUG: "text-violet-300",
};

function colorLine(line) {
  const match = line.match(/\[(\w+)\]/g);
  const levelTag = match ? match[1]?.replace(/\[|\]/g, "") : null;
  const color = LOG_LEVEL_COLORS[levelTag] || (/error|fail/i.test(line) ? "text-red-300" : "text-ic-console-text");
  return <span className={color}>{line}</span>;
}

export default function ConsoleLogPage() {
  const [logs, setLogs] = useState([]);
  const [connected, setConnected] = useState(false);
  const logRef = useRef(null);

  const handleClear = async () => {
    try {
      await fetch("/api/translator/console-logs", { method: "DELETE" });
      // UI cleared via SSE "clear" event
    } catch (err) {
      console.error("Failed to clear console logs:", err);
    }
  };

  useEffect(() => {
    const es = new EventSource("/api/translator/console-logs/stream");

    es.onopen = () => setConnected(true);

    es.onmessage = (e) => {
      const msg = JSON.parse(e.data);
      if (msg.type === "init") {
        setLogs(msg.logs.slice(-CONSOLE_LOG_CONFIG.maxLines));
      } else if (msg.type === "line") {
        setLogs((prev) => {
          const next = [...prev, msg.line];
          return next.length > CONSOLE_LOG_CONFIG.maxLines ? next.slice(-CONSOLE_LOG_CONFIG.maxLines) : next;
        });
      } else if (msg.type === "lines") {
        setLogs((prev) => {
          const next = [...prev, ...msg.lines];
          return next.length > CONSOLE_LOG_CONFIG.maxLines ? next.slice(-CONSOLE_LOG_CONFIG.maxLines) : next;
        });
      } else if (msg.type === "clear") {
        setLogs([]);
      }
    };

    es.onerror = () => setConnected(false);

    return () => es.close();
  }, []);

  // Auto-scroll to bottom on new logs
  useEffect(() => {
    if (!logRef.current) return;
    logRef.current.scrollTop = logRef.current.scrollHeight;
  }, [logs]);

  return (
    <div className="flex flex-col overflow-hidden rounded-ic-card bg-ic-sidebar">
      <div className="flex items-center gap-3 border-b border-white/10 px-4 py-2.5">
        <span className={`inline-flex items-center gap-1.5 rounded-sm px-2.5 h-6 text-[11px] font-bold ${connected ? "bg-emerald-400/15 text-emerald-300" : "bg-white/10 text-slate-400"}`}>
          <span className={`size-1.5 rounded-full ${connected ? "bg-emerald-400" : "bg-slate-500"}`} />
          {connected ? "Live" : "Disconnected"}
        </span>
        <span className="text-xs text-slate-400 tabular-nums">{logs.length} lines</span>
        <span className="flex-1" />
        <Button size="sm" variant="ghost" icon="delete_sweep" className="text-slate-200 hover:bg-white/10 hover:text-white" onClick={handleClear}>
          Clear
        </Button>
      </div>
      <div
        ref={logRef}
        className="h-[calc(100dvh-15rem)] lg:h-[calc(100dvh-14rem)] overflow-y-auto p-3 sm:p-4 font-mono text-xs leading-relaxed break-words"
      >
        {logs.length === 0 ? (
          <span className="text-slate-400">No console logs yet.</span>
        ) : (
          <div className="space-y-0.5">
            {logs.map((line, i) => (
              <div key={i}>{colorLine(line)}</div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
