import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import ChatMessage from "./ChatMessage";

const STORAGE = {
  sessions: "basic-chat.sessions",
  active: "basic-chat.activeSessionId",
  model: "basic-chat.model",
  sidebar: "basic-chat.sidebar",
};

const SUGGESTIONS = [
  "Jelaskan error ini dan cara memperbaikinya",
  "Buatkan skrip bash untuk backup database",
  "Review potongan kode berikut",
  "Ringkas teks panjang jadi poin-poin",
];

const createId = () => globalThis.crypto?.randomUUID?.() || `chat_${Date.now()}_${Math.random().toString(16).slice(2)}`;

function readStorage(key, fallback) {
  try {
    const value = localStorage.getItem(key);
    return value === null ? fallback : JSON.parse(value);
  } catch {
    return fallback;
  }
}

function writeStorage(key, value) {
  try {
    localStorage.setItem(key, JSON.stringify(value));
  } catch {
    // Storage can be full (large images) or blocked; the chat keeps working.
  }
}

function loadSessions() {
  const saved = readStorage(STORAGE.sessions, []);
  if (!Array.isArray(saved)) return [];
  return saved
    .filter((session) => session?.id && Array.isArray(session.messages) && session.messages.length > 0)
    .map((session) => ({
      ...session,
      // A reply cut off by a page reload is no longer streaming.
      messages: session.messages.map((m) => {
        if (m.status !== "streaming") return m;
        return m.content ? { ...m, status: "done" } : { ...m, status: "error", error: "Jawaban terputus sebelum selesai." };
      }),
    }));
}

function groupByDate(sessions) {
  const startOfToday = new Date().setHours(0, 0, 0, 0);
  const day = 86400000;
  const groups = [
    { label: "Hari ini", min: startOfToday, items: [] },
    { label: "Kemarin", min: startOfToday - day, items: [] },
    { label: "7 hari terakhir", min: startOfToday - 7 * day, items: [] },
    { label: "Lebih lama", min: -Infinity, items: [] },
  ];
  for (const session of [...sessions].sort((a, b) => new Date(b.updatedAt) - new Date(a.updatedAt))) {
    const time = new Date(session.updatedAt).getTime() || 0;
    groups.find((group) => time >= group.min).items.push(session);
  }
  return groups.filter((group) => group.items.length > 0);
}

function requestContent(message) {
  const images = message.attachments || [];
  if (message.role !== "user" || images.length === 0) return message.content;
  return [
    ...(message.content ? [{ type: "text", text: message.content }] : []),
    ...images.map((image) => ({ type: "image_url", image_url: { url: image.dataUrl } })),
  ];
}

function errorText(data, status) {
  const error = data?.error;
  return (typeof error === "string" ? error : error?.message) || data?.message || `Request gagal (HTTP ${status})`;
}

const fileToDataUrl = (file) => new Promise((resolve, reject) => {
  const reader = new FileReader();
  reader.onload = () => resolve(String(reader.result || ""));
  reader.onerror = () => reject(reader.error);
  reader.readAsDataURL(file);
});

function IconButton({ icon, label, className = "", ...props }) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      className={`grid size-9 shrink-0 place-items-center rounded-lg text-ic-muted transition hover:bg-ic-surface-2 hover:text-ic-ink disabled:opacity-40 ${className}`}
      {...props}
    >
      <span className="material-symbols-outlined text-[20px]">{icon}</span>
    </button>
  );
}

function ModelPicker({ models, value, onChange, loading }) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const ref = useRef(null);

  useEffect(() => {
    if (!open) return undefined;
    const close = (event) => {
      if (event.type === "keydown" ? event.key === "Escape" : !ref.current?.contains(event.target)) setOpen(false);
    };
    document.addEventListener("mousedown", close);
    document.addEventListener("keydown", close);
    return () => {
      document.removeEventListener("mousedown", close);
      document.removeEventListener("keydown", close);
    };
  }, [open]);

  const groups = useMemo(() => {
    const needle = query.trim().toLowerCase();
    const found = new Map();
    for (const model of models) {
      if (needle && !model.id.toLowerCase().includes(needle)) continue;
      if (!found.has(model.owned_by)) found.set(model.owned_by, []);
      found.get(model.owned_by).push(model.id);
    }
    return [...found];
  }, [models, query]);

  return (
    <div ref={ref} className="relative min-w-0" data-i18n-skip>
      <button
        type="button"
        onClick={() => { setOpen((v) => !v); setQuery(""); }}
        aria-expanded={open}
        className="flex max-w-full items-center gap-1 rounded-lg px-3 py-2 text-[15px] font-semibold text-ic-ink hover:bg-ic-surface-2"
      >
        <span className="truncate">{value || (loading ? "Memuat model…" : "Pilih model")}</span>
        <span className="material-symbols-outlined text-[18px] text-ic-muted">expand_more</span>
      </button>
      {open && (
        <div className="absolute left-0 top-full z-30 mt-1 flex max-h-[min(420px,60dvh)] w-[min(340px,calc(100vw-2rem))] flex-col overflow-hidden rounded-2xl border border-ic-border bg-ic-surface shadow-xl">
          <input
            autoFocus
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder="Cari model"
            className="border-b border-ic-border bg-transparent px-4 py-3 text-sm text-ic-ink outline-none placeholder:text-ic-muted"
          />
          <div className="overflow-y-auto p-1.5">
            {groups.map(([owner, ids]) => (
              <div key={owner}>
                <p className="px-2.5 pb-1 pt-2.5 text-xs font-semibold uppercase tracking-wide text-ic-muted">{owner}</p>
                {ids.map((id) => (
                  <button
                    key={id}
                    type="button"
                    onClick={() => { onChange(id); setOpen(false); }}
                    className="flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-2 text-left text-sm text-ic-ink hover:bg-ic-surface-2"
                  >
                    <span className="truncate">{id.includes("/") ? id.slice(id.indexOf("/") + 1) : id}</span>
                    {id === value && <span className="material-symbols-outlined text-[18px]">check</span>}
                  </button>
                ))}
              </div>
            ))}
            {groups.length === 0 && <p className="px-2.5 py-4 text-sm text-ic-muted">Model tidak ditemukan.</p>}
          </div>
        </div>
      )}
    </div>
  );
}

function Sidebar({ sessions, activeId, onSelect, onNew, onDelete, onClose }) {
  return (
    <div className="flex h-full w-[260px] flex-col border-r border-ic-border bg-ic-surface-2">
      <div className="flex items-center justify-between p-2">
        <IconButton icon="dock_to_right" label="Tutup riwayat" onClick={onClose} />
        <IconButton icon="edit_square" label="Chat baru" onClick={onNew} />
      </div>
      <nav className="flex-1 overflow-y-auto px-2 pb-3" aria-label="Riwayat chat">
        {sessions.length === 0 && <p className="px-3 py-2 text-sm text-ic-muted">Belum ada riwayat.</p>}
        {groupByDate(sessions).map((group) => (
          <div key={group.label} className="mt-3">
            <p className="px-3 pb-1 text-xs font-semibold text-ic-muted">{group.label}</p>
            {group.items.map((session) => (
              <div
                key={session.id}
                className={`group flex items-center rounded-lg ${session.id === activeId ? "bg-ic-surface-3" : "hover:bg-ic-surface-3/60"}`}
              >
                <button type="button" onClick={() => onSelect(session.id)} data-i18n-skip className="min-w-0 flex-1 truncate px-3 py-2 text-left text-sm text-ic-ink">
                  {session.title}
                </button>
                <button
                  type="button"
                  aria-label="Hapus chat"
                  onClick={() => onDelete(session.id)}
                  className="mr-1 grid size-7 shrink-0 place-items-center rounded-md text-ic-muted hover:text-ic-danger lg:opacity-0 lg:group-hover:opacity-100 lg:focus-visible:opacity-100"
                >
                  <span className="material-symbols-outlined text-[17px]">delete</span>
                </button>
              </div>
            ))}
          </div>
        ))}
      </nav>
    </div>
  );
}

export default function BasicChat() {
  const [sessions, setSessions] = useState(loadSessions);
  const [activeId, setActiveId] = useState(() => readStorage(STORAGE.active, ""));
  const [models, setModels] = useState([]);
  const [model, setModel] = useState(() => readStorage(STORAGE.model, ""));
  const [loadingModels, setLoadingModels] = useState(true);
  const [notice, setNotice] = useState("");
  const [draft, setDraft] = useState("");
  const [attachments, setAttachments] = useState([]);
  const [sendingId, setSendingId] = useState("");
  const [sidebarOpen, setSidebarOpen] = useState(() => readStorage(STORAGE.sidebar, window.innerWidth >= 1024));
  const [atBottom, setAtBottom] = useState(true);
  const abortRef = useRef(null);
  const scrollRef = useRef(null);
  const inputRef = useRef(null);
  const fileRef = useRef(null);

  const active = sessions.find((session) => session.id === activeId) || null;
  const messages = active?.messages || [];
  const sending = Boolean(sendingId);
  const canSend = !sending && Boolean(model) && (draft.trim() !== "" || attachments.length > 0);

  useEffect(() => {
    // Streaming updates arrive many times a second, so storage is written once they settle.
    const save = () => writeStorage(STORAGE.sessions, sessions);
    const timer = setTimeout(save, 300);
    window.addEventListener("pagehide", save);
    return () => {
      clearTimeout(timer);
      window.removeEventListener("pagehide", save);
    };
  }, [sessions]);
  useEffect(() => writeStorage(STORAGE.active, activeId), [activeId]);
  useEffect(() => writeStorage(STORAGE.sidebar, sidebarOpen), [sidebarOpen]);
  useEffect(() => { if (model) writeStorage(STORAGE.model, model); }, [model]);
  useEffect(() => () => abortRef.current?.abort(), []);

  useEffect(() => {
    let cancelled = false;
    fetch("/api/dashboard/models", { cache: "no-store" })
      .then(async (response) => {
        const data = await response.json().catch(() => ({}));
        if (!response.ok) throw new Error(errorText(data, response.status));
        if (cancelled) return;
        const list = data.data || [];
        setModels(list);
        setModel((current) => (list.some((m) => m.id === current)
          ? current
          : (list.find((m) => m.id.startsWith("cx/")) || list[0])?.id || ""));
        if (list.length === 0) setNotice("Belum ada model. Hubungkan provider dulu.");
      })
      .catch((error) => { if (!cancelled) setNotice(`Gagal memuat model: ${error.message}`); })
      .finally(() => { if (!cancelled) setLoadingModels(false); });
    return () => { cancelled = true; };
  }, []);

  const scrollToBottom = useCallback((behavior = "auto") => {
    const element = scrollRef.current;
    if (element) element.scrollTo({ top: element.scrollHeight, behavior });
  }, []);

  useEffect(() => { if (atBottom) scrollToBottom(); }, [messages, atBottom, scrollToBottom]);

  useEffect(() => {
    const input = inputRef.current;
    if (!input) return;
    input.style.height = "auto";
    input.style.height = `${Math.min(input.scrollHeight, 200)}px`;
  }, [draft, messages.length]);

  const patchMessage = (sessionId, messageId, patch) => {
    setSessions((all) => all.map((session) => (session.id !== sessionId ? session : {
      ...session,
      updatedAt: new Date().toISOString(),
      messages: session.messages.map((m) => (m.id === messageId ? { ...m, ...patch } : m)),
    })));
  };

  // stream asks for a reply to `history` and writes it into the given assistant message.
  const stream = async (sessionId, replyId, history) => {
    const controller = new AbortController();
    abortRef.current = controller;
    setSendingId(replyId);
    setAtBottom(true);
    let text = "";
    try {
      const response = await fetch("/api/dashboard/chat/completions", {
        method: "POST",
        headers: { "Content-Type": "application/json", Accept: "text/event-stream" },
        body: JSON.stringify({
          model,
          stream: true,
          messages: history.map((m) => ({ role: m.role, content: requestContent(m) })),
        }),
        signal: controller.signal,
      });
      if (!response.ok) throw new Error(errorText(await response.json().catch(() => ({})), response.status));

      const reader = response.body.getReader();
      const decoder = new TextDecoder();
      let buffer = "";
      let finished = false;
      for (;;) {
        const { value, done } = await reader.read();
        buffer += decoder.decode(value, { stream: !done });
        const lines = buffer.split(/\r?\n/);
        buffer = done ? "" : lines.pop();
        for (const line of lines) {
          if (!line.startsWith("data:")) continue;
          const payload = line.slice(5).trim();
          if (payload === "[DONE]") { finished = true; continue; }
          let chunk;
          try { chunk = JSON.parse(payload); } catch { continue; }
          if (chunk.error) throw new Error(errorText(chunk, response.status));
          const choice = chunk.choices?.[0];
          if (choice?.finish_reason) finished = true;
          const piece = choice?.delta?.content || choice?.message?.content || "";
          if (piece) {
            text += piece;
            patchMessage(sessionId, replyId, { content: text });
          }
        }
        if (done) break;
      }
      if (!finished) throw new Error("Jawaban terputus sebelum selesai.");
      patchMessage(sessionId, replyId, { status: "done" });
    } catch (error) {
      if (error.name === "AbortError") {
        patchMessage(sessionId, replyId, { status: "done", content: text });
      } else {
        patchMessage(sessionId, replyId, { status: "error", content: text, error: error.message });
      }
    } finally {
      abortRef.current = null;
      setSendingId("");
    }
  };

  const send = (text = draft) => {
    const content = text.trim();
    if (sending || !model || (!content && attachments.length === 0)) return;
    const now = new Date().toISOString();
    const question = { id: createId(), role: "user", content, attachments, createdAt: now };
    const reply = { id: createId(), role: "assistant", content: "", model, status: "streaming", createdAt: now };
    const sessionId = active?.id || createId();
    const history = [...messages.filter((m) => m.status !== "error"), question];
    setSessions((all) => {
      const next = [...messages, question, reply];
      if (active) return all.map((s) => (s.id === sessionId ? { ...s, messages: next, updatedAt: now } : s));
      const title = content.replace(/\s+/g, " ").slice(0, 48) || "Gambar";
      return [{ id: sessionId, title, createdAt: now, updatedAt: now, messages: next }, ...all];
    });
    setActiveId(sessionId);
    setDraft("");
    setAttachments([]);
    stream(sessionId, reply.id, history);
  };

  const regenerate = () => {
    if (!active || sending || !model) return;
    const index = active.messages.length - 1;
    if (active.messages[index]?.role !== "assistant") return;
    const history = active.messages.slice(0, index).filter((m) => m.status !== "error");
    const reply = { id: createId(), role: "assistant", content: "", model, status: "streaming", createdAt: new Date().toISOString() };
    setSessions((all) => all.map((s) => (s.id === active.id ? { ...s, messages: [...active.messages.slice(0, index), reply] } : s)));
    stream(active.id, reply.id, history);
  };

  const addImages = async (files) => {
    const images = [...files].filter((file) => file.type.startsWith("image/"));
    const read = await Promise.all(images.map(async (file) => ({ id: createId(), name: file.name, dataUrl: await fileToDataUrl(file) })));
    setAttachments((current) => [...current, ...read]);
  };

  const closeOnPhone = () => { if (window.innerWidth < 1024) setSidebarOpen(false); };
  const newChat = () => { setActiveId(""); setDraft(""); setAttachments([]); closeOnPhone(); inputRef.current?.focus(); };
  const selectChat = (id) => { setActiveId(id); setAtBottom(true); closeOnPhone(); };
  const deleteChat = (id) => {
    if (!window.confirm("Hapus chat ini?")) return;
    if (messages.some((m) => m.id === sendingId) && id === activeId) abortRef.current?.abort();
    setSessions((all) => all.filter((s) => s.id !== id));
    if (id === activeId) setActiveId("");
  };

  const claudeSelected = model.startsWith("cc/") || model.startsWith("claude/");

  const composer = (
    <div className="mx-auto w-full max-w-3xl px-3 sm:px-4">
      {claudeSelected && (
        <p className="mb-2 text-center text-xs text-ic-warning">
          Akun Claude OAuth hanya menjawab Claude Code, jadi chat di sini akan ditolak. Pilih model lain.
        </p>
      )}
      <div className="rounded-[26px] border border-ic-border bg-ic-surface p-2 shadow-sm focus-within:border-ic-border-strong">
        {attachments.length > 0 && (
          <div className="flex flex-wrap gap-2 px-2 pb-2 pt-1">
            {attachments.map((image) => (
              <div key={image.id} className="relative">
                <img src={image.dataUrl} alt={image.name} className="size-16 rounded-xl object-cover" />
                <button
                  type="button"
                  aria-label="Hapus gambar"
                  onClick={() => setAttachments((current) => current.filter((a) => a.id !== image.id))}
                  className="absolute -right-1.5 -top-1.5 grid size-5 place-items-center rounded-full bg-ic-ink text-ic-bg"
                >
                  <span className="material-symbols-outlined text-[13px]">close</span>
                </button>
              </div>
            ))}
          </div>
        )}
        <div className="flex items-end gap-1">
          <input ref={fileRef} type="file" accept="image/*" multiple hidden onChange={(e) => { addImages(e.target.files); e.target.value = ""; }} />
          <IconButton icon="add" label="Lampirkan gambar" onClick={() => fileRef.current?.click()} className="!rounded-full" />
          <textarea
            ref={inputRef}
            rows={1}
            value={draft}
            onChange={(event) => setDraft(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing) {
                event.preventDefault();
                send();
              }
            }}
            onPaste={(event) => { if (event.clipboardData.files.length) { event.preventDefault(); addImages(event.clipboardData.files); } }}
            placeholder="Tanya apa saja"
            aria-label="Pesan"
            data-i18n-skip
            className="max-h-[200px] flex-1 resize-none bg-transparent px-1 py-2 text-base text-ic-ink outline-none placeholder:text-ic-muted"
          />
          <button
            type="button"
            aria-label={sending ? "Hentikan" : "Kirim"}
            onClick={sending ? () => abortRef.current?.abort() : () => send()}
            disabled={!sending && !canSend}
            className="grid size-9 shrink-0 place-items-center rounded-full bg-ic-ink text-ic-bg transition disabled:opacity-25"
          >
            <span className="material-symbols-outlined text-[20px]">{sending ? "stop" : "arrow_upward"}</span>
          </button>
        </div>
      </div>
      <p className="py-2 text-center text-xs text-ic-muted">AI bisa salah. Periksa informasi penting.</p>
    </div>
  );

  return (
    <div className="relative flex h-full min-h-0 flex-1 overflow-hidden bg-ic-bg text-ic-ink">
      {sidebarOpen && (
        <>
          <button type="button" aria-label="Tutup riwayat" onClick={() => setSidebarOpen(false)} className="absolute inset-0 z-10 bg-black/40 lg:hidden" />
          <div className="absolute inset-y-0 left-0 z-20 lg:static">
            <Sidebar sessions={sessions} activeId={activeId} onSelect={selectChat} onNew={newChat} onDelete={deleteChat} onClose={() => setSidebarOpen(false)} />
          </div>
        </>
      )}
      <div className="flex min-w-0 flex-1 flex-col">
        <div className="flex shrink-0 items-center gap-1 px-2 py-2">
          {!sidebarOpen && (
            <>
              <IconButton icon="dock_to_right" label="Buka riwayat" onClick={() => setSidebarOpen(true)} />
              <IconButton icon="edit_square" label="Chat baru" onClick={newChat} />
            </>
          )}
          <ModelPicker models={models} value={model} onChange={setModel} loading={loadingModels} />
        </div>
        {notice && <p className="px-4 text-center text-sm text-ic-danger" data-i18n-skip>{notice}</p>}

        {messages.length === 0 ? (
          <div className="flex min-h-0 flex-1 flex-col justify-center overflow-y-auto pb-10">
            <h2 className="mb-6 px-4 text-center text-2xl font-semibold sm:text-3xl">Ada yang bisa dibantu?</h2>
            {composer}
            <div className="mx-auto flex max-w-3xl flex-wrap justify-center gap-2 px-4">
              {SUGGESTIONS.map((text) => (
                <button
                  key={text}
                  type="button"
                  onClick={() => { setDraft(text); inputRef.current?.focus(); }}
                  className="rounded-full border border-ic-border px-3.5 py-2 text-sm text-ic-muted hover:bg-ic-surface-2 hover:text-ic-ink"
                >
                  {text}
                </button>
              ))}
            </div>
          </div>
        ) : (
          <>
            <div className="relative min-h-0 flex-1">
              <div
                ref={scrollRef}
                onScroll={(event) => {
                  const el = event.currentTarget;
                  setAtBottom(el.scrollHeight - el.scrollTop - el.clientHeight < 80);
                }}
                className="h-full overflow-y-auto"
              >
                <div className="mx-auto w-full max-w-3xl space-y-6 px-4 py-4">
                  {messages.map((message, index) => (
                    <ChatMessage
                      key={message.id}
                      message={message}
                      onRegenerate={!sending && index === messages.length - 1 && message.role === "assistant" ? regenerate : null}
                    />
                  ))}
                </div>
              </div>
              {!atBottom && (
                <button
                  type="button"
                  aria-label="Ke pesan terbaru"
                  onClick={() => { setAtBottom(true); scrollToBottom("smooth"); }}
                  className="absolute bottom-3 left-1/2 grid size-9 -translate-x-1/2 place-items-center rounded-full border border-ic-border bg-ic-surface shadow"
                >
                  <span className="material-symbols-outlined text-[20px]">arrow_downward</span>
                </button>
              )}
            </div>
            {composer}
          </>
        )}
      </div>
    </div>
  );
}
