import { useState, useEffect, useCallback } from "react";
import { DndContext, closestCenter, KeyboardSensor, PointerSensor, useSensor, useSensors } from "@dnd-kit/core";
import { arrayMove, SortableContext, sortableKeyboardCoordinates, useSortable, verticalListSortingStrategy } from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import { restrictToVerticalAxis, restrictToParentElement } from "@dnd-kit/modifiers";
import { Card, Button, Modal, Input, CardSkeleton, ModelSelectModal, ConfirmModal, CapacityBadges, Select, Toggle, SegmentedControl, IconButton } from "@/shared/components";
import { useCopyToClipboard } from "@/shared/hooks/useCopyToClipboard";
import { useModelCaps } from "@/shared/hooks/useModelCaps";
import { isOpenAICompatibleProvider, isAnthropicCompatibleProvider } from "@/shared/constants/providers";

// Validate combo name: only a-z, A-Z, 0-9, -, _
const VALID_NAME_REGEX = /^[a-zA-Z0-9_.\-]+$/;

// Capacity adapter: global fallback pools of models per input-modality capability.
// A request needing a capability the target model/combo lacks switches straight
// to the first enabled model here instead of erroring or dropping the data.
const CAPACITY_ADAPTER_CAPS = [
  { key: "vision", label: "Vision", icon: "visibility", desc: "Images" },
  // pdf, videoInput temporarily hidden — no translator support yet for those blocks.
  { key: "audioInput", label: "Audio", icon: "graphic_eq", desc: "Audio input" },
];
const EMPTY_CAP_ENTRY = { enabled: true, roundRobin: false, models: [] };
const EMPTY_CAPACITY_ADAPTER = {
  vision: { ...EMPTY_CAP_ENTRY },
  pdf: { ...EMPTY_CAP_ENTRY },
  audioInput: { ...EMPTY_CAP_ENTRY },
  videoInput: { ...EMPTY_CAP_ENTRY },
};
// Backward-compat: legacy stored form was an array of {model, enabled}.
function normalizeCapEntry(entry) {
  if (Array.isArray(entry)) {
    return { enabled: true, roundRobin: false, models: entry.map((e) => e?.model || e).filter(Boolean) };
  }
  if (entry && typeof entry === "object") {
    return {
      enabled: entry.enabled !== false,
      roundRobin: !!entry.roundRobin,
      models: Array.isArray(entry.models) ? entry.models.filter(Boolean) : [],
    };
  }
  return { ...EMPTY_CAP_ENTRY };
}

export default function CombosPage() {
  const [combos, setCombos] = useState([]);
  const [loading, setLoading] = useState(true);
  const [showCreateModal, setShowCreateModal] = useState(false);
  const [editingCombo, setEditingCombo] = useState(null);
  const [activeProviders, setActiveProviders] = useState([]);
  const [comboStrategies, setComboStrategies] = useState({});
  const [capacityAdapter, setCapacityAdapter] = useState(EMPTY_CAPACITY_ADAPTER);
  const { getCaps } = useModelCaps();
  const [confirmState, setConfirmState] = useState(null);
  const { copied, copy } = useCopyToClipboard();

  useEffect(() => {
    fetchData();
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  const fetchData = async () => {
    try {
      const [combosRes, providersRes, settingsRes] = await Promise.all([
        fetch("/api/combos"),
        fetch("/api/providers"),
        fetch("/api/settings"),
      ]);
      const combosData = await combosRes.json();
      const providersData = await providersRes.json();
      const settingsData = settingsRes.ok ? await settingsRes.json() : {};
      
      // Only LLM combos here - webSearch/webFetch combos belong to media-providers/web
      if (combosRes.ok) setCombos((combosData.combos || []).filter(c => !c.kind || c.kind === "llm"));
      if (providersRes.ok) {
        setActiveProviders(providersData.connections || []);
      }
      setComboStrategies(settingsData.comboStrategies || {});
      const rawAdapter = settingsData.capacityAdapter || {};
      const normalized = {};
      for (const cap of CAPACITY_ADAPTER_CAPS) {
        normalized[cap.key] = normalizeCapEntry(rawAdapter[cap.key]);
      }
      setCapacityAdapter(normalized);
    } catch (error) {
      console.log("Error fetching data:", error);
    } finally {
      setLoading(false);
    }
  };

  const handleSetCapacityAdapter = async (next) => {
    setCapacityAdapter(next);
    try {
      await fetch("/api/settings", {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ capacityAdapter: next }),
      });
    } catch (error) {
      console.log("Error updating capacity adapter:", error);
    }
  };

  const handleCreate = async (data) => {
    try {
      const res = await fetch("/api/combos", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(data),
      });
      if (res.ok) {
        await fetchData();
        setShowCreateModal(false);
      } else {
        const err = await res.json();
        alert(err.error || "Failed to create combo");
      }
    } catch (error) {
      console.log("Error creating combo:", error);
    }
  };

  const handleUpdate = async (id, data) => {
    try {
      const res = await fetch(`/api/combos/${id}`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(data),
      });
      if (res.ok) {
        await fetchData();
        setEditingCombo(null);
      } else {
        const err = await res.json();
        alert(err.error || "Failed to update combo");
      }
    } catch (error) {
      console.log("Error updating combo:", error);
    }
  };

  const handleDelete = async (id) => {
    setConfirmState({
      title: "Delete Combo",
      message: "Delete this combo?",
      onConfirm: async () => {
        setConfirmState(null);
        try {
          const res = await fetch(`/api/combos/${id}`, { method: "DELETE" });
          if (res.ok) {
            setCombos(combos.filter(c => c.id !== id));
          }
        } catch (error) {
          console.log("Error deleting combo:", error);
        }
      }
    });
  };

  // Merge a per-combo strategy patch into settings.comboStrategies. Passing an empty
  // patch (strategy back to default "fallback") drops the entry entirely.
  const handleSetComboStrategy = async (comboName, patch) => {
    try {
      const updated = { ...comboStrategies };
      const next = { ...(updated[comboName] || {}), ...patch };
      // Prune to keep settings clean: default fallback with no extras = no entry.
      if (!next.fallbackStrategy || next.fallbackStrategy === "fallback") {
        delete updated[comboName];
      } else {
        updated[comboName] = next;
      }

      await fetch("/api/settings", {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ comboStrategies: updated }),
      });

      setComboStrategies(updated);
    } catch (error) {
      console.log("Error updating combo strategy:", error);
    }
  };

  if (loading) {
    return (
      <div className="flex flex-col gap-6">
        <CardSkeleton />
        <CardSkeleton />
      </div>
    );
  }

  return (
    <div className="flex min-w-0 flex-col gap-6 lg:gap-8">
      {/* Strategy legend */}
      <section className="flex flex-col gap-3">
        <div className="flex items-center justify-between gap-3">
          <p className="text-[13px] text-ic-muted max-w-xl">
            A combo is one model name your clients call. Behind it, IrengRouter runs several models with the strategy you pick.
          </p>
          <Button icon="add" onClick={() => setShowCreateModal(true)} className="hidden sm:inline-flex">New combo</Button>
        </div>
        <div className="-mx-4 px-4 scroll-px-4 sm:mx-0 sm:px-0 flex gap-3 overflow-x-auto no-scrollbar snap-x sm:grid sm:grid-cols-3">
          {STRATEGY_INFO.map((st) => (
            <div key={st.value} className="snap-start shrink-0 basis-[78%] sm:basis-auto rounded-ic-card border border-ic-border bg-ic-surface p-4">
              <span className="grid place-items-center size-10 rounded-ic-control bg-ic-brand-soft text-ic-brand-text">
                <span className="material-symbols-outlined text-[20px]">{st.icon}</span>
              </span>
              <p className="mt-3 text-sm font-bold text-ic-ink">{st.label}</p>
              <p className="mt-1 text-[13px] text-ic-muted">{st.desc}</p>
            </div>
          ))}
        </div>
        <Button icon="add" fullWidth onClick={() => setShowCreateModal(true)} className="sm:hidden">New combo</Button>
      </section>

      {/* Combos */}
      <section className="flex flex-col gap-3">
        <h2 className="text-lg font-bold text-ic-ink">
          Your combos <span className="text-sm font-semibold text-ic-muted">{combos.length}</span>
        </h2>
        {combos.length === 0 ? (
          <div className="flex flex-col items-center text-center rounded-ic-card border border-dashed border-ic-border-strong bg-ic-surface px-6 py-12">
            <span className="grid place-items-center size-14 rounded-full bg-ic-brand-soft text-ic-brand-text mb-4">
              <span className="material-symbols-outlined text-[28px]">layers</span>
            </span>
            <p className="font-bold text-ic-ink">No combos yet</p>
            <p className="text-sm text-ic-muted mt-1 mb-5">Group models under one name with automatic fallback.</p>
            <Button icon="add" onClick={() => setShowCreateModal(true)}>Create combo</Button>
          </div>
        ) : (
          <div className="grid gap-3 lg:grid-cols-2 lg:gap-4">
            {combos.map((combo) => (
              <ComboCard
                key={combo.id}
                combo={combo}
                getCaps={getCaps}
                activeProviders={activeProviders}
                copied={copied}
                onCopy={copy}
                onEdit={() => setEditingCombo(combo)}
                onDelete={() => handleDelete(combo.id)}
                strategy={comboStrategies[combo.name] || {}}
                onSetStrategy={(patch) => handleSetComboStrategy(combo.name, patch)}
              />
            ))}
          </div>
        )}
      </section>

      {/* Capacity Adapter */}
      <CapacityAdapterSection
        capacityAdapter={capacityAdapter}
        onChange={handleSetCapacityAdapter}
        activeProviders={activeProviders}
        getCaps={getCaps}
      />

      {/* Create Modal - Use key to force remount and reset state */}
      {showCreateModal && (
        <ComboFormModal
          key="create"
          isOpen={showCreateModal}
          onClose={() => setShowCreateModal(false)}
          onSave={handleCreate}
          activeProviders={activeProviders}
        />
      )}

      {editingCombo && (
        <ComboFormModal
          key={editingCombo.id}
          isOpen={!!editingCombo}
          combo={editingCombo}
          onClose={() => setEditingCombo(null)}
          onSave={(data) => handleUpdate(editingCombo.id, data)}
          activeProviders={activeProviders}
        />
      )}

      {/* Confirm Delete Modal */}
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

const STRATEGY_INFO = [
  { value: "fallback", label: "Fallback", short: "Fallback", icon: "low_priority", desc: "Tries models in order; the next one runs only when the previous fails." },
  { value: "round-robin", label: "Round robin", short: "Rotate", icon: "sync_alt", desc: "Rotates requests across models to spread load and rate limits." },
  { value: "fusion", label: "Fusion", short: "Fusion", icon: "call_merge", desc: "Asks every model at once, then a judge merges one answer. Costs N+1 calls." },
];

function ComboCard({ combo, getCaps, activeProviders = [], copied, onCopy, onEdit, onDelete, strategy = {}, onSetStrategy }) {
  const [showJudgeSelect, setShowJudgeSelect] = useState(false);
  const [expanded, setExpanded] = useState(false);
  const current = strategy.fallbackStrategy || "fallback";
  const judge = strategy.judgeModel || "";
  const isFusion = current === "fusion";
  const copyId = `combo-${combo.id}`;
  const visibleModels = expanded ? combo.models : combo.models.slice(0, 4);

  return (
    <article className="flex min-w-0 flex-col rounded-ic-card border border-ic-border bg-ic-surface">
      <div className="flex items-start gap-3 p-4">
        <span className="grid place-items-center size-11 shrink-0 rounded-ic-control bg-ic-brand text-white">
          <span className="material-symbols-outlined text-[22px]">layers</span>
        </span>
        <div className="min-w-0 flex-1">
          <button
            type="button"
            onClick={() => onCopy(combo.name, copyId)}
            className="group inline-flex max-w-full items-center gap-1.5 text-left"
            title="Copy combo name"
          >
            <code className="truncate font-mono text-[15px] font-bold text-ic-ink">{combo.name}</code>
            <span className={`material-symbols-outlined text-[17px] ${copied === copyId ? "text-ic-success" : "text-ic-muted group-hover:text-ic-brand-text"}`}>
              {copied === copyId ? "check" : "content_copy"}
            </span>
          </button>
          <p className="text-xs text-ic-muted">{combo.models.length} model{combo.models.length === 1 ? "" : "s"}</p>
        </div>
      </div>

      <div className="px-4">
        <SegmentedControl
          size="sm"
          className="w-full [&>button]:flex-1"
          value={current}
          onChange={(v) => onSetStrategy({ fallbackStrategy: v })}
          options={STRATEGY_INFO.map((st) => ({ value: st.value, label: st.short, icon: st.icon }))}
        />
      </div>

      {/* Model chain */}
      <ol className="flex flex-col gap-1.5 p-4">
        {combo.models.length === 0 && <li className="text-[13px] text-ic-muted">No models yet — edit to add some.</li>}
        {visibleModels.map((model, index) => (
          <li key={`${model}-${index}`} className="flex min-w-0 items-center gap-2.5">
            <span className={`grid place-items-center size-6 shrink-0 rounded-full text-[11px] font-bold ${index === 0 || current !== "fallback" ? "bg-ic-brand-soft text-ic-brand-text" : "bg-ic-surface-2 text-ic-muted"}`}>
              {current === "fallback" ? index + 1 : "•"}
            </span>
            <code className="min-w-0 flex-1 truncate font-mono text-[13px] text-ic-ink-soft">{model}</code>
            <CapacityBadges caps={getCaps?.(model)} />
          </li>
        ))}
        {combo.models.length > 4 && (
          <li>
            <button type="button" onClick={() => setExpanded((v) => !v)} className="ml-8 text-[13px] font-bold text-ic-brand-text">
              {expanded ? "Show less" : `+${combo.models.length - 4} more`}
            </button>
          </li>
        )}
      </ol>

      {isFusion && (
        <div className="mx-4 mb-4 flex min-w-0 items-center gap-2 rounded-ic-control bg-ic-surface-2 px-3 py-2">
          <span className="material-symbols-outlined text-[18px] text-ic-brand-text">gavel</span>
          <span className="text-[13px] font-bold text-ic-ink">Judge</span>
          <button
            type="button"
            onClick={() => setShowJudgeSelect(true)}
            className="min-w-0 flex-1 truncate text-left font-mono text-[13px] text-ic-brand-text underline decoration-dotted"
            title="Pick the model that fuses panel answers"
          >
            {judge || `Auto — ${combo.models[0] || "first model"}`}
          </button>
          {judge && (
            <IconButton size="sm" icon="close" label="Reset judge to Auto" onClick={() => onSetStrategy({ judgeModel: "" })} />
          )}
        </div>
      )}

      <div className="mt-auto flex items-center gap-1 border-t border-ic-border px-2 py-1.5">
        <span className="flex-1" />
        <Button size="sm" variant="ghost" icon="edit" onClick={onEdit}>Edit</Button>
        <Button size="sm" variant="ghost" icon="delete" className="text-ic-danger hover:bg-ic-danger/10 hover:text-ic-danger" onClick={onDelete}>Delete</Button>
      </div>

      {showJudgeSelect && (
        <ModelSelectModal
          isOpen={showJudgeSelect}
          onClose={() => setShowJudgeSelect(false)}
          onSelect={(m) => { onSetStrategy({ judgeModel: m?.value || "" }); setShowJudgeSelect(false); }}
          activeProviders={activeProviders}
          title="Select Judge Model"
          addedModelValues={judge ? [judge] : []}
          closeOnSelect={true}
        />
      )}
    </article>
  );
}

function CapacityAdapterSection({ capacityAdapter, onChange, activeProviders, getCaps }) {
  return (
    <section className="flex flex-col gap-3">
      <div>
        <h2 className="text-lg font-bold text-ic-ink">Vision &amp; audio adapter</h2>
        <p className="text-[13px] text-ic-muted max-w-2xl">
          When the requested model can&apos;t read an image or audio clip, IrengRouter switches that request to a model from these pools.
        </p>
      </div>
      <div className="grid gap-3 lg:grid-cols-2 lg:gap-4">
        {CAPACITY_ADAPTER_CAPS.map((cap) => (
          <CapacityAdapterCap
            key={cap.key}
            cap={cap}
            entry={capacityAdapter[cap.key] || EMPTY_CAP_ENTRY}
            onChange={(entry) => onChange({ ...capacityAdapter, [cap.key]: entry })}
            activeProviders={activeProviders}
            getCaps={getCaps}
          />
        ))}
      </div>
    </section>
  );
}

function CapacityAdapterCap({ cap, entry, onChange, activeProviders, getCaps }) {
  const [showModelSelect, setShowModelSelect] = useState(false);
  const { enabled, roundRobin, models } = entry;
  const patch = (p) => onChange({ ...entry, ...p });

  const handleAdd = (model) => {
    if (models.includes(model.value)) return;
    patch({ models: [...models, model.value] });
  };
  const handleRemove = (index) => patch({ models: models.filter((_, i) => i !== index) });
  const handleMove = (index, delta) => {
    const target = index + delta;
    if (target < 0 || target >= models.length) return;
    const next = [...models];
    [next[index], next[target]] = [next[target], next[index]];
    patch({ models: next });
  };

  return (
    <article className={`flex min-w-0 flex-col rounded-ic-card border bg-ic-surface ${enabled ? "border-ic-border" : "border-dashed border-ic-border-strong"}`}>
      <div className="flex items-center gap-3 p-4">
        <span className={`grid place-items-center size-11 shrink-0 rounded-ic-control ${enabled ? "bg-ic-brand-soft text-ic-brand-text" : "bg-ic-surface-2 text-ic-muted"}`}>
          <span className="material-symbols-outlined text-[22px]">{cap.icon}</span>
        </span>
        <div className="min-w-0 flex-1">
          <p className="text-[15px] font-bold text-ic-ink">{cap.label}</p>
          <p className="text-xs text-ic-muted">{cap.desc}</p>
        </div>
        <Toggle checked={enabled} onChange={(v) => patch({ enabled: v })} />
      </div>

      <ol className={`flex flex-col gap-1.5 px-4 ${enabled ? "" : "opacity-60"}`}>
        {models.length === 0 && <li className="text-[13px] text-ic-muted pb-1">No models in this pool.</li>}
        {models.map((model, index) => (
          <li key={`${model}-${index}`} className="flex min-w-0 items-center gap-1 rounded-ic-control bg-ic-surface-2 pl-3 pr-1">
            <span className="text-[11px] font-bold text-ic-muted w-4 shrink-0">{index + 1}</span>
            <code className="min-w-0 flex-1 truncate py-2 font-mono text-[13px] text-ic-ink-soft">{model}</code>
            <CapacityBadges caps={getCaps?.(model)} />
            <IconButton size="sm" icon="arrow_upward" label="Move up" disabled={index === 0} onClick={() => handleMove(index, -1)} />
            <IconButton size="sm" icon="arrow_downward" label="Move down" disabled={index === models.length - 1} onClick={() => handleMove(index, 1)} />
            <IconButton size="sm" icon="close" label={`Remove ${model}`} className="hover:text-ic-danger" onClick={() => handleRemove(index)} />
          </li>
        ))}
      </ol>

      <div className="mt-4 flex items-center gap-2 border-t border-ic-border px-4 py-2">
        <Toggle size="sm" checked={roundRobin} onChange={(v) => patch({ roundRobin: v })} disabled={!enabled} label="Rotate" />
        <span className="flex-1" />
        <Button size="sm" variant="ghost" icon="add" onClick={() => setShowModelSelect(true)} disabled={!enabled}>Add model</Button>
      </div>

      {showModelSelect && (
        <ModelSelectModal
          isOpen={showModelSelect}
          onClose={() => setShowModelSelect(false)}
          onSelect={handleAdd}
          activeProviders={activeProviders}
          title={`Add ${cap.label} Model`}
          addedModelValues={models}
          capFilter={cap.key}
          closeOnSelect={false}
        />
      )}
    </article>
  );
}

function ModelItem({ id, index, model, isFirst, isLast, onEdit, onMoveUp, onMoveDown, onRemove }) {
  const { attributes, listeners, setNodeRef, transform, isDragging } = useSortable({ id });
  const style = {
    transform: CSS.Transform.toString(transform),
    // no transition — prevents the CSS settle animation fighting React's re-render on drop
    opacity: isDragging ? 0.4 : 1,
    zIndex: isDragging ? 999 : undefined,
  };
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState(model);
  const commit = () => {
    const trimmed = draft.trim();
    if (trimmed && trimmed !== model) onEdit(trimmed);
    else setDraft(model);
    setEditing(false);
  };

  const handleKeyDown = (e) => {
    if (e.key === "Enter") commit();
    if (e.key === "Escape") { setDraft(model); setEditing(false); }
  };

  return (
    <div
      ref={setNodeRef}
      style={style}
      className={`group flex min-w-0 items-center gap-1.5 rounded-sm px-2 py-1 bg-ic-surface-2 hover:bg-ic-surface-2 dark:hover:bg-white/[0.04] transition-colors ${isDragging ? "shadow-md ring-1 ring-primary/30" : ""}`}
    >
      {/* Drag handle */}
      <button
        {...attributes}
        {...listeners}
        type="button"
        className="cursor-grab touch-none p-0.5 rounded text-text-muted hover:text-primary active:cursor-grabbing shrink-0"
        title="Drag to reorder"
      >
        <svg width="16" height="16" viewBox="0 0 24 24" fill="currentColor">
          <circle cx="9" cy="4" r="2"/><circle cx="15" cy="4" r="2"/>
          <circle cx="9" cy="12" r="2"/><circle cx="15" cy="12" r="2"/>
          <circle cx="9" cy="20" r="2"/><circle cx="15" cy="20" r="2"/>
        </svg>
      </button>

      {/* Index badge */}
      <span className="text-[10px] font-medium text-text-muted w-3 text-center shrink-0">{index + 1}</span>

      {/* Inline editable model value */}
      {editing ? (
        <input
          autoFocus
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          onBlur={commit}
          onKeyDown={handleKeyDown}
          className="min-w-0 flex-1 rounded border border-primary/40 bg-white px-1.5 py-0.5 font-mono text-xs text-text-main outline-none dark:bg-black/20"
        />
      ) : (
        <div
          className="min-w-0 flex-1 cursor-text truncate rounded px-1.5 py-0.5 font-mono text-xs text-text-main hover:bg-ic-surface-2"
          onClick={() => setEditing(true)}
          title="Click to edit"
        >
          {model}
        </div>
      )}

      {/* Priority arrows */}
      <div className="flex shrink-0 items-center gap-0.5">
        <button
          onClick={onMoveUp}
          disabled={isFirst}
          className={`p-0.5 rounded ${isFirst ? "text-text-muted/20 cursor-not-allowed" : "text-text-muted hover:text-primary hover:bg-ic-surface-2"}`}
          title="Move up"
        >
          <span className="material-symbols-outlined text-[12px]">arrow_upward</span>
        </button>
        <button
          onClick={onMoveDown}
          disabled={isLast}
          className={`p-0.5 rounded ${isLast ? "text-text-muted/20 cursor-not-allowed" : "text-text-muted hover:text-primary hover:bg-ic-surface-2"}`}
          title="Move down"
        >
          <span className="material-symbols-outlined text-[12px]">arrow_downward</span>
        </button>
      </div>

      {/* Remove */}
      <button
        onClick={onRemove}
        className="p-0.5 hover:bg-ic-danger/10 rounded text-text-muted hover:text-ic-danger transition-all"
        title="Remove"
      >
        <span className="material-symbols-outlined text-[12px]">close</span>
      </button>
    </div>
  );
}

function ComboFormModal({ isOpen, combo, onClose, onSave, activeProviders, kindFilter = null }) {
  // Initialize state with combo values - key prop on parent handles reset on remount
  const [name, setName] = useState(combo?.name || "");
  const [models, setModels] = useState(combo?.models || []);
  const [showModelSelect, setShowModelSelect] = useState(false);
  const [saving, setSaving] = useState(false);
  const [nameError, setNameError] = useState("");
  const [modelAliases, setModelAliases] = useState({});

  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 5 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates })
  );

  // Use stable index-based IDs so duplicates and similar names are handled correctly
  const modelItems = models.map((model, i) => ({ uid: `item-${i}`, model }));

  const handleDragEnd = (event) => {
    const { active, over } = event;
    if (over && active.id !== over.id) {
      const oldIndex = modelItems.findIndex((m) => m.uid === active.id);
      const newIndex = modelItems.findIndex((m) => m.uid === over.id);
      if (oldIndex !== -1 && newIndex !== -1) {
        setModels((prev) => arrayMove(prev, oldIndex, newIndex));
      }
    }
  };

  const fetchModalData = async () => {
    try {
      const aliasesRes = await fetch("/api/models/alias");
      if (!aliasesRes.ok) return;
      const aliasesData = await aliasesRes.json();
      setModelAliases(aliasesData.aliases || {});
    } catch (error) {
      console.error("Error fetching modal data:", error);
    }
  };

  useEffect(() => {
    if (isOpen) fetchModalData();
  }, [isOpen]);

  const validateName = (value) => {
    if (!value.trim()) {
      setNameError("Name is required");
      return false;
    }
    if (!VALID_NAME_REGEX.test(value)) {
      setNameError("Only letters, numbers, -, _ and . allowed");
      return false;
    }
    setNameError("");
    return true;
  };

  const handleNameChange = (e) => {
    const value = e.target.value;
    setName(value);
    if (value) validateName(value);
    else setNameError("");
  };

  const handleAddModel = (model) => {
    if (!models.includes(model.value)) {
      setModels([...models, model.value]);
    }
  };

  const handleDeselectModel = (model) => {
    setModels(models.filter((m) => m !== model.value));
  };

  const handleRemoveModel = (index) => {
    setModels(models.filter((_, i) => i !== index));
  };

  const handleMoveUp = (index) => {
    if (index === 0) return;
    const newModels = [...models];
    [newModels[index - 1], newModels[index]] = [newModels[index], newModels[index - 1]];
    setModels(newModels);
  };

  const handleMoveDown = (index) => {
    if (index === models.length - 1) return;
    const newModels = [...models];
    [newModels[index], newModels[index + 1]] = [newModels[index + 1], newModels[index]];
    setModels(newModels);
  };

  const handleSave = async () => {
    if (!validateName(name)) return;
    setSaving(true);
    await onSave({ name: name.trim(), models });
    setSaving(false);
  };

  const isEdit = !!combo;

  return (
    <>
      <Modal
        isOpen={isOpen}
        onClose={onClose}
        title={isEdit ? "Edit Combo" : "Create Combo"}
      >
        <div className="flex flex-col gap-3">
          {/* Name */}
          <div>
            <Input
              label="Combo Name"
              value={name}
              onChange={handleNameChange}
              placeholder="my-combo"
              error={nameError}
            />
            <p className="text-[10px] text-text-muted mt-0.5">
              Only letters, numbers, -, _ and . allowed
            </p>
          </div>

          {/* Models */}
          <div>
            <label className="text-sm font-medium mb-1.5 block">Models</label>

            {models.length === 0 ? (
              <div className="text-center py-4 border border-dashed border-ic-border rounded-sm bg-ic-surface-2">
                <span className="material-symbols-outlined text-text-muted text-xl mb-1">layers</span>
                <p className="text-xs text-text-muted">No models added yet</p>
              </div>
            ) : (
            <DndContext sensors={sensors} collisionDetection={closestCenter} onDragEnd={handleDragEnd} modifiers={[restrictToVerticalAxis, restrictToParentElement]}>
              <SortableContext items={modelItems.map((m) => m.uid)} strategy={verticalListSortingStrategy}>
                <div className="flex max-h-[55vh] min-w-0 flex-col gap-1 overflow-y-auto sm:max-h-[350px]">
                  {modelItems.map(({ uid, model }, index) => (
                    <ModelItem
                      key={uid}
                      id={uid}
                      index={index}
                      model={model}
                      isFirst={index === 0}
                      isLast={index === modelItems.length - 1}
                      onEdit={(newVal) => {
                        const updated = [...models];
                        updated[index] = newVal;
                        setModels(updated);
                      }}
                      onMoveUp={() => handleMoveUp(index)}
                      onMoveDown={() => handleMoveDown(index)}
                      onRemove={() => handleRemoveModel(index)}
                    />
                  ))}
                </div>
              </SortableContext>
            </DndContext>
            )}

            {/* Add Model button */}
            <button
              onClick={() => setShowModelSelect(true)}
              className="w-full mt-2 py-2 border border-dashed border-ic-border rounded-sm text-xs text-primary font-medium hover:text-primary hover:border-primary/50 transition-colors flex items-center justify-center gap-1"
            >
              <span className="material-symbols-outlined text-[16px]">add</span>
              Add Model
            </button>
          </div>

          {/* Actions */}
          <div className="flex flex-col gap-2 pt-1 sm:flex-row">
            <Button onClick={onClose} variant="ghost" fullWidth size="sm">
              Cancel
            </Button>
            <Button
              onClick={handleSave}
              fullWidth
              size="sm"
              disabled={!name.trim() || !!nameError || saving}
            >
              {saving ? "Saving..." : isEdit ? "Save" : "Create"}
            </Button>
          </div>
        </div>
      </Modal>

      {/* Model Select Modal */}
      {showModelSelect && (
        <ModelSelectModal
          isOpen={showModelSelect}
          onClose={() => setShowModelSelect(false)}
          onSelect={handleAddModel}
          onDeselect={handleDeselectModel}
          activeProviders={activeProviders}
          modelAliases={modelAliases}
          title="Add Model to Combo"
          kindFilter={kindFilter}
          addedModelValues={models}
          closeOnSelect={false}
        />
      )}
    </>
  );
}
