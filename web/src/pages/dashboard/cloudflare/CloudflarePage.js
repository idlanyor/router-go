import { useEffect, useState } from "react";
import Button from "@/shared/components/Button";
import { fieldClass } from "@/shared/components/Input";
import { ConfirmModal } from "@/shared/components/Modal";
import { DNSDialog, GatewayDialog } from "./CloudflareDialogs";

const api = "/api/cloudflare";
const tabs = [
  { id: "dns", label: "Domains & DNS", setup: "Set CF_APITOKEN or IR_CLOUDFLARE_DNS_API_TOKEN on the Go gateway." },
  { id: "aiGateway", label: "AI Gateway", setup: "Set CF_ACCID and a token with AI Gateway permissions on the Go gateway." },
  { id: "workersAI", label: "Workers AI", setup: "Set CF_ACCID and a token with Workers AI permissions on the Go gateway." },
];

async function request(path, { method = "GET", body, signal } = {}) {
  const response = await fetch(api + path, {
    method,
    signal,
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const data = await response.json().catch(() => null);
  if (path === "/status" && (response.status === 404 || (response.ok && !data))) {
    throw new Error("Cloudflare management requires a newer Go gateway. Update the running gateway to use this page.");
  }
  if (!response.ok || !data) {
    throw new Error(data?.error || `Cloudflare request failed (HTTP ${response.status}).`);
  }
  return data;
}

function useCloudflare(path, revision = 0) {
  const [state, setState] = useState(null);
  useEffect(() => {
    const controller = new AbortController();
    request(path, { signal: controller.signal }).then(
      (data) => { if (!controller.signal.aborted) setState({ path, revision, data }); },
      (error) => { if (!controller.signal.aborted) setState({ path, revision, error: error.message }); },
    );
    return () => controller.abort();
  }, [path, revision]);
  return state?.path === path && state.revision === revision ? state : { loading: true };
}

function listPath(path, page, filters = {}) {
  return path + "?" + new URLSearchParams({ page, ...filters });
}

function hasNext(data, page) {
  if (!data) return false;
  const info = data.result_info;
  if (info?.total_pages > 0) return page < info.total_pages;
  if (info?.total_count > 0 && info.per_page > 0) return page * info.per_page < info.total_count;
  return data.result?.length === (info?.per_page || 25);
}

function Pager({ page, next, onChange, label = "Results" }) {
  if (page === 1 && !next) return null;
  return (
    <nav aria-label={label + " pages"} className="flex flex-wrap items-center gap-2">
      <Button variant="outline" size="sm" disabled={page === 1} onClick={() => onChange(page - 1)}>Previous</Button>
      <span className="text-sm text-ic-muted">Page {page}</span>
      <Button variant="outline" size="sm" disabled={!next} onClick={() => onChange(page + 1)}>Next</Button>
    </nav>
  );
}

function Notice({ error, children }) {
  return <p role={error ? "alert" : "status"} className={error ? "text-sm text-ic-danger" : "text-sm text-ic-muted"}>{children}</p>;
}

function Domains() {
  const [page, setPage] = useState(1);
  const [selected, setSelected] = useState("");
  const { data, error, loading } = useCloudflare(listPath("/zones", page));
  const zones = data?.result || [];
  const zone = zones.find((item) => item.id === selected) || zones[0];
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-end gap-4">
        <label className="grid min-w-48 gap-1 text-sm font-semibold">
          Domain
          <select className={fieldClass} value={zone?.id || ""} disabled={!zone} onChange={(event) => setSelected(event.target.value)}>
            {zone ? zones.map((item) => <option key={item.id} value={item.id}>{item.name}</option>) : <option value="">Select a domain</option>}
          </select>
        </label>
        <Pager label="Domains" page={page} next={hasNext(data, page)} onChange={setPage} />
      </div>
      {loading && <Notice>Loading domains…</Notice>}
      {error && <Notice error>{error}</Notice>}
      {data && !zone && <Notice>No domains found.</Notice>}
      {zone && (
        <>
          <Notice>{[zone.status, ...(zone.name_servers || [])].filter(Boolean).join(" · ")}</Notice>
          <ResourceList key={zone.id} kind="dns" zone={zone} path={`/zones/${encodeURIComponent(zone.id)}/dns_records`} />
        </>
      )}
    </div>
  );
}

const resources = {
  dns: {
    label: "DNS records",
    create: "Add record",
    headers: ["Type", "Name", "Value", "TTL", "Proxy"],
    cells: (record) => [record.type, record.name, record.content || (record.data ? JSON.stringify(record.data) : ""), record.ttl === 1 ? "Auto" : record.ttl,
      record.proxiable ? (record.proxied ? "Proxied" : "DNS only") : "—"],
    name: (record) => `${record.name} (${record.type})`,
  },
  aiGateway: {
    label: "AI gateways",
    create: "Create gateway",
    headers: ["Gateway ID", "Authentication", "Cache TTL", "Request logging"],
    cells: (gateway) => [gateway.id, gateway.authentication ? "Required" : "Off", gateway.cache_ttl || "Off", gateway.collect_logs ? "On" : "Off"],
    name: (gateway) => gateway.id,
  },
  workersAI: {
    label: "Workers AI models",
    headers: ["Model", "Task", "Description"],
    cells: (model) => [model.name, model.task?.name || "—", model.description],
  },
};

function ResourceList({ kind, zone, path }) {
  const resource = resources[kind];
  const workers = kind === "workersAI";
  const [page, setPage] = useState(1);
  const [filters, setFilters] = useState({});
  const [revision, setRevision] = useState(0);
  const [editor, setEditor] = useState(null);
  const [deleteItem, setDeleteItem] = useState(null);
  const [busy, setBusy] = useState(false);
  const [feedback, setFeedback] = useState(null);
  const { data, error, loading } = useCloudflare(listPath(path, page, filters), revision);
  const rows = data?.result || [];

  function search(event) {
    event.preventDefault();
    const filters = new FormData(event.currentTarget);
    setFilters({ search: filters.get("search").trim(), ...(workers ? { task: filters.get("task") } : {}) });
    setPage(1);
    setRevision((value) => value + 1);
  }

  async function save(values) {
    setFeedback(null);
    const editing = editor.item;
    const target = editing ? path + "/" + encodeURIComponent(editing.id) : path;
    const method = editing ? (kind === "dns" ? "PATCH" : "PUT") : "POST";
    if (Object.keys(values).length > 0) {
      await request(target, { method, body: values });
      if (!editing) setPage(1);
      setRevision((value) => value + 1);
      setFeedback({ message: "Saved." });
    }
    setEditor(null);
  }

  async function remove() {
    setBusy(true);
    setFeedback(null);
    try {
      await request(path + "/" + encodeURIComponent(deleteItem.id), { method: "DELETE" });
      setFeedback({ message: "Deleted " + resource.name(deleteItem) + "." });
      if (rows.length === 1 && page > 1) setPage(page - 1);
      setRevision((value) => value + 1);
    } catch (error) {
      setFeedback({ error: true, message: error.message });
    } finally {
      setDeleteItem(null);
      setBusy(false);
    }
  }

  async function enable(name) {
    setBusy(true);
    setFeedback(null);
    try {
      const result = await request(path + "/enable", { method: "POST", body: { model: name } });
      setFeedback({ message: "Enabled " + result.model + "." });
    } catch (error) {
      setFeedback({ error: true, message: error.message });
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="space-y-4">
      <form onSubmit={search} className="flex flex-wrap items-end gap-2">
        <label className="grid min-w-40 gap-1 text-sm font-semibold">
          Search
          <input name="search" type="search" maxLength={255} className={fieldClass} />
        </label>
        {workers && (
          <label className="grid gap-1 text-sm font-semibold">
            Task
            <select name="task" className={fieldClass}>
              <option value="">All tasks</option>
              <option>Text Generation</option>
              <option>Text Embeddings</option>
            </select>
          </label>
        )}
        <Button type="submit" variant="outline">Search</Button>
        {resource.create && <Button onClick={() => setEditor({})}>{resource.create}</Button>}
      </form>
      {feedback && <Notice error={feedback.error}>{feedback.message}</Notice>}
      {loading && <Notice>Loading {resource.label.toLowerCase()}…</Notice>}
      {error && <Notice error>{error}</Notice>}
      {data && !rows.length && <Notice>No results found.</Notice>}
      {rows.length > 0 && (
        <div className="overflow-x-auto rounded-ic-card border border-ic-border bg-ic-surface">
          <table className="w-full text-left text-sm" aria-label={resource.label}>
            <thead className="bg-ic-surface-2 text-ic-muted">
              <tr>{[...resource.headers, "Actions"].map((heading) => <th scope="col" className="px-3 py-2" key={heading}>{heading}</th>)}</tr>
            </thead>
            <tbody>
              {rows.map((item) => (
                <tr key={item.id || item.name} className="border-t border-ic-border">
                  {resource.cells(item).map((value, index) => <td className="break-words px-3 py-2" key={resource.headers[index]}>{value}</td>)}
                  <td className="px-3 py-2">
                    {workers ? (
                      ["Text Generation", "Text Embeddings"].includes(item.task?.name)
                        ? <Button variant="outline" size="sm" disabled={busy} onClick={() => enable(item.name)}>Enable in IrengRouter</Button>
                        : "—"
                    ) : (
                      <div className="flex flex-wrap gap-1">
                        <Button variant="ghost" size="sm" onClick={() => setEditor({ item })}>Edit</Button>
                        <Button variant="ghost" size="sm" onClick={() => setDeleteItem(item)}>Delete</Button>
                      </div>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <Pager label={resource.label} page={page} next={hasNext(data, page)} onChange={setPage} />
      {editor && (kind === "dns"
        ? <DNSDialog zone={zone} item={editor.item} onSave={save} onClose={() => setEditor(null)} />
        : <GatewayDialog item={editor.item} onSave={save} onClose={() => setEditor(null)} />)}
      {deleteItem && (
        <ConfirmModal isOpen title="Delete from Cloudflare?" message={resource.name(deleteItem)} confirmText="Delete"
          loading={busy} onConfirm={remove} onClose={() => { if (!busy) setDeleteItem(null); }} />
      )}
    </div>
  );
}

export default function CloudflarePage() {
  const [selected, setSelected] = useState(null);
  const { data, error, loading } = useCloudflare("/status");
  const tab = tabs.find((item) => item.id === selected) || tabs.find((item) => data?.[item.id]) || tabs[0];

  if (loading) return <Notice>Loading Cloudflare settings…</Notice>;
  if (error) return <Notice error>{error}</Notice>;

  return (
    <section aria-label="Cloudflare management" className="space-y-5">
      <nav aria-label="Cloudflare services" className="flex flex-wrap gap-2 border-b border-ic-border pb-3">
        {tabs.map((item) => (
          <Button key={item.id} variant={tab.id === item.id ? "secondary" : "ghost"}
            aria-pressed={tab.id === item.id} onClick={() => setSelected(item.id)}>{item.label}</Button>
        ))}
      </nav>
      {!data[tab.id] ? <Notice>{tab.setup}</Notice> : (
        tab.id === "dns" ? <Domains /> :
          <ResourceList key={tab.id} kind={tab.id} path={tab.id === "aiGateway" ? "/ai/gateways" : "/ai/models"} />
      )}
    </section>
  );
}
