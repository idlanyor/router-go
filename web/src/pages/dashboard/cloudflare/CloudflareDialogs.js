import { useId, useState } from "react";
import Button from "@/shared/components/Button";
import { fieldClass } from "@/shared/components/Input";
import Modal from "@/shared/components/Modal";

const basicTypes = ["A", "AAAA", "CNAME", "MX", "TXT", "NS", "PTR"];
const dnsFields = ["type", "name", "content", "data", "ttl", "proxied", "priority", "comment", "tags", "settings"];

function Field({ label, children }) {
  return <label className="grid gap-1 text-sm font-semibold">{label}{children}</label>;
}

function Check({ label, ...props }) {
  return (
    <label className="flex items-center gap-2 text-sm">
      <input type="checkbox" className="accent-ic-brand" {...props} />
      {label}
    </label>
  );
}

function Editor({ title, onClose, onSave, getValues, children }) {
  const id = useId();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const close = () => { if (!busy) onClose(); };
  async function submit(event) {
    event.preventDefault();
    setBusy(true);
    setError("");
    try {
      await onSave(getValues(new FormData(event.currentTarget)));
    } catch (error) {
      setError(error.message);
      setBusy(false);
    }
  }
  return (
    <Modal isOpen title={title} onClose={close} closeOnOverlay={!busy} footer={
      <>
        <Button variant="ghost" disabled={busy} onClick={close}>Cancel</Button>
        <Button form={id} type="submit" loading={busy}>Save</Button>
      </>
    }>
      <form className="space-y-3" id={id} onSubmit={submit}>
        <fieldset className="space-y-3" disabled={busy}>{children}</fieldset>
        {error && <p role="alert" className="text-sm text-ic-danger">{error}</p>}
      </form>
    </Modal>
  );
}

function readRecord(text) {
  const value = JSON.parse(text);
  if (!value || Array.isArray(value) || typeof value !== "object") throw new Error("Enter a JSON object.");
  return value;
}

export function DNSDialog({ zone, item, onSave, onClose }) {
  const [original] = useState(() => item
    ? Object.fromEntries(dnsFields.filter((key) => item[key] != null).map((key) => [key, item[key]]))
    : { type: "A", name: zone.name, content: "", ttl: 1, proxied: false });
  const [draft, setDraft] = useState(original);
  const [json, setJSON] = useState(null);
  const [modeError, setModeError] = useState("");
  const structured = !basicTypes.includes(original.type) || Boolean(original.data);
  const jsonMode = structured || json !== null;
  const canProxy = ["A", "AAAA", "CNAME"].includes(draft.type);
  const change = (key, value) => setDraft((current) => ({ ...current, [key]: value }));

  function basicValues() {
    const values = { ...draft, name: draft.name.trim(), ttl: canProxy && draft.proxied ? 1 : Number(draft.ttl) || 1 };
    if (draft.type === "MX") values.priority = Number(draft.priority) || 0;
    else delete values.priority;
    if (canProxy) values.proxied = Boolean(draft.proxied);
    else delete values.proxied;
    return values;
  }

  function changeMode(event) {
    setModeError("");
    if (event.target.checked) {
      setJSON(JSON.stringify(basicValues(), null, 2));
      return;
    }
    try {
      const parsed = readRecord(json);
      if (!basicTypes.includes(parsed.type) || parsed.data || typeof parsed.name !== "string") {
        throw new Error("Use JSON for structured record types.");
      }
      setDraft(parsed);
      setJSON(null);
    } catch (error) {
      setModeError(error.message);
    }
  }

  function getValues() {
    const values = jsonMode ? readRecord(json ?? JSON.stringify(original)) : basicValues();
    if (!item || (values.type && values.type !== original.type)) return values;
    return Object.fromEntries(Object.entries(values).filter(([key, value]) => JSON.stringify(value) !== JSON.stringify(original[key])));
  }

  return (
    <Editor title={item ? "Edit DNS record" : "Add DNS record"} onClose={onClose} onSave={onSave} getValues={getValues}>
      {!structured && <Check label="Edit record as JSON" checked={jsonMode} onChange={changeMode} />}
      {modeError && <p role="alert" className="text-sm text-ic-danger">{modeError}</p>}
      {jsonMode ? (
        <Field label="Record fields (JSON)">
          <textarea rows={10} className={fieldClass + " font-mono py-2"} spellCheck={false}
            value={json ?? JSON.stringify(original, null, 2)} onChange={(event) => setJSON(event.target.value)} required />
        </Field>
      ) : (
        <>
          <Field label="Record type">
            <select className={fieldClass} value={draft.type} onChange={(event) => change("type", event.target.value)}>
              {basicTypes.map((type) => <option key={type}>{type}</option>)}
            </select>
          </Field>
          <Field label="Name"><input className={fieldClass} value={draft.name} required onChange={(event) => change("name", event.target.value)} /></Field>
          <Field label="Value"><input className={fieldClass} value={draft.content ?? ""} required onChange={(event) => change("content", event.target.value)} /></Field>
          <Field label="TTL in seconds (1 for automatic)">
            <input className={fieldClass} type="number" min="1" value={canProxy && draft.proxied ? 1 : draft.ttl ?? 1}
              disabled={canProxy && draft.proxied} onChange={(event) => change("ttl", event.target.value)} />
          </Field>
          {draft.type === "MX" && (
            <Field label="Priority">
              <input className={fieldClass} type="number" min="0" value={draft.priority ?? 0} onChange={(event) => change("priority", event.target.value)} />
            </Field>
          )}
          {canProxy && <Check label="Proxy traffic through Cloudflare" checked={Boolean(draft.proxied)} onChange={(event) => change("proxied", event.target.checked)} />}
        </>
      )}
    </Editor>
  );
}

export function GatewayDialog({ item, onSave, onClose }) {
  function getValues(form) {
    return {
      ...(!item ? { id: form.get("id") } : {}),
      collect_logs: form.has("collect_logs"),
      cache_ttl: Number(form.get("cache_ttl")),
      cache_invalidate_on_update: form.has("cache_invalidate_on_update"),
      rate_limiting_limit: Number(form.get("rate_limiting_limit")),
      rate_limiting_interval: Number(form.get("rate_limiting_interval")),
    };
  }

  return (
    <Editor title={item ? "Edit " + item.id : "Create AI Gateway"} getValues={getValues} onSave={onSave} onClose={onClose}>
      {!item && (
        <Field label="Gateway ID">
          <input className={fieldClass} name="id" required maxLength={64} pattern="[a-z0-9_]+(?:-[a-z0-9_]+)*" />
        </Field>
      )}
      <Field label="Cache TTL (seconds)"><input className={fieldClass} type="number" min="0" name="cache_ttl" defaultValue={item?.cache_ttl ?? 0} /></Field>
      <Field label="Request limit"><input className={fieldClass} type="number" min="0" name="rate_limiting_limit" defaultValue={item?.rate_limiting_limit ?? 0} /></Field>
      <Field label="Rate limit interval (seconds)"><input className={fieldClass} type="number" min="0" name="rate_limiting_interval" defaultValue={item?.rate_limiting_interval ?? 0} /></Field>
      <Check label="Collect request logs" name="collect_logs" defaultChecked={item?.collect_logs} />
      <Check label="Invalidate cache on update" name="cache_invalidate_on_update" defaultChecked={item?.cache_invalidate_on_update} />
    </Editor>
  );
}
