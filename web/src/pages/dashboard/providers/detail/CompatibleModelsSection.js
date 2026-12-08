import { useState } from "react";
import PropTypes from "prop-types";
import { Button } from "@/shared/components";
import { getProviderCustomModelRows } from "@/shared/utils/providerCustomModels";
function CompatibleModelRow({ modelId, fullModel, copied, onCopy, onDeleteAlias, onTest, testStatus, testError, isTesting }) {
  const tone = testStatus === "ok"
    ? "border-ic-success/50 bg-ic-success/5"
    : testStatus === "error"
    ? "border-ic-danger/50 bg-ic-danger/5"
    : "border-ic-border hover:border-ic-border-strong";
  const isCopied = copied === `model-${modelId}`;
  const action = "grid size-8 shrink-0 place-items-center rounded-ic-control text-ic-muted transition hover:bg-ic-surface-2 hover:text-ic-ink disabled:opacity-40";

  return (
    <div className={`group flex min-w-0 items-center gap-2 rounded-ic-control border py-2 pl-3 pr-1.5 transition-colors ${tone}`} title={testError || undefined}>
      {testStatus && (
        <span className={`material-symbols-outlined text-[18px] ${testStatus === "ok" ? "text-ic-success" : "text-ic-danger"}`}>
          {testStatus === "ok" ? "check_circle" : "error"}
        </span>
      )}
      <div className="min-w-0 flex-1" data-i18n-skip>
        <p className="truncate text-sm font-bold text-ic-ink" title={modelId}>{modelId}</p>
        <p className="truncate font-mono text-[11px] text-ic-muted" title={fullModel}>{fullModel}</p>
      </div>
      <button type="button" onClick={() => onCopy(fullModel, `model-${modelId}`)} aria-label={`Copy ${fullModel}`} title="Copy" className={action}>
        <span className="material-symbols-outlined text-[18px]">{isCopied ? "check" : "content_copy"}</span>
      </button>
      {onTest && (
        <button type="button" onClick={onTest} disabled={isTesting} aria-label={`Test ${modelId}`} title="Test" className={action}>
          <span className={`material-symbols-outlined text-[18px] ${isTesting ? "animate-spin" : ""}`}>{isTesting ? "progress_activity" : "science"}</span>
        </button>
      )}
      <button
        type="button"
        onClick={onDeleteAlias}
        aria-label={`Remove ${modelId}`}
        title="Remove model"
        className={`${action} hover:!bg-ic-danger/10 hover:!text-ic-danger lg:opacity-0 lg:group-hover:opacity-100 lg:focus-visible:opacity-100`}
      >
        <span className="material-symbols-outlined text-[18px]">delete</span>
      </button>
    </div>
  );
}

export default function CompatibleModelsSection({
  providerStorageAlias,
  providerDisplayAlias,
  modelAliases,
  customModels,
  copied,
  onCopy,
  onSetAlias,
  onDeleteAlias,
  onAddCustomModel,
  onDeleteCustomModel,
  onRemoveAllModels,
  removingAllModels = false,
  connections,
  isAnthropic,
}) {
  const [newModel, setNewModel] = useState("");
  const [adding, setAdding] = useState(false);
  const [importing, setImporting] = useState(false);
  const [testingModelId, setTestingModelId] = useState(null);
  const [modelTestResults, setModelTestResults] = useState({});
  const [modelTestErrors, setModelTestErrors] = useState({});
  const [query, setQuery] = useState("");

  const handleTestModel = async (modelId) => {
    if (testingModelId) return;
    setTestingModelId(modelId);
    try {
      const res = await fetch("/api/models/test", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ model: `${providerStorageAlias}/${modelId}` }),
      });
      const data = await res.json();
      setModelTestResults((prev) => ({ ...prev, [modelId]: data.ok ? "ok" : "error" }));
      setModelTestErrors((prev) => ({ ...prev, [modelId]: data.ok ? "" : data.error || "Model not reachable" }));
    } catch {
      setModelTestResults((prev) => ({ ...prev, [modelId]: "error" }));
    } finally {
      setTestingModelId(null);
    }
  };

  const allModels = getProviderCustomModelRows({
    customModels,
    modelAliases,
    providerAlias: providerStorageAlias,
    type: "llm",
  });

  const handleAdd = async () => {
    if (!newModel.trim() || adding) return;
    const modelId = newModel.trim();
    if (allModels.some((model) => model.id === modelId)) {
      alert("Model already exists for this provider.");
      return;
    }

    setAdding(true);
    try {
      await onAddCustomModel(modelId);
      setNewModel("");
    } catch (error) {
      console.log("Error adding model:", error);
    } finally {
      setAdding(false);
    }
  };

  const handleImport = async () => {
    if (importing) return;
    const activeConnection = connections.find((conn) => conn.isActive !== false);
    if (!activeConnection) return;

    setImporting(true);
    try {
      const res = await fetch(`/api/providers/${activeConnection.id}/models`);
      const data = await res.json();
      if (!res.ok) {
        alert(data.error || "Failed to import models");
        return;
      }
      const models = data.models || [];
      if (models.length === 0) {
        alert("No models returned from /models.");
        return;
      }
      let importedCount = 0;
      for (const model of models) {
        const modelId = model.id || model.name || model.model;
        if (!modelId) continue;
        if (allModels.some((entry) => entry.id === modelId)) continue;
        await onAddCustomModel(modelId);
        importedCount += 1;
      }
      if (importedCount === 0) {
        alert("No new models were added.");
      }
    } catch (error) {
      console.log("Error importing models:", error);
    } finally {
      setImporting(false);
    }
  };

  const canImport = connections.some((conn) => conn.isActive !== false);
  const needle = query.trim().toLowerCase();
  const shown = needle ? allModels.filter((model) => model.id.toLowerCase().includes(needle)) : allModels;
  const failed = shown.filter((model) => modelTestErrors[model.id]);
  const input = "h-10 w-full rounded-ic-control border border-ic-border-strong bg-ic-surface px-3 text-sm text-ic-ink placeholder:text-ic-muted focus:border-ic-brand focus:outline-none";

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-col gap-2 lg:flex-row lg:items-center">
        <div className="relative lg:w-72">
          <span className="material-symbols-outlined pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-[18px] text-ic-muted">search</span>
          <input type="search" value={query} onChange={(e) => setQuery(e.target.value)} placeholder="Search models" aria-label="Search models" className={`${input} pl-9`} />
        </div>
        <span className="hidden flex-1 lg:block" />
        <div className="flex items-center gap-2 lg:w-96">
          <input
            id="new-compatible-model-input"
            type="text"
            value={newModel}
            onChange={(e) => setNewModel(e.target.value)}
            onKeyDown={(e) => e.key === "Enter" && handleAdd()}
            placeholder={isAnthropic ? "Add model ID, e.g. claude-3-opus" : "Add model ID, e.g. gpt-4o"}
            aria-label="Model ID"
            className={input}
          />
          <Button size="sm" icon="add" onClick={handleAdd} disabled={!newModel.trim() || adding}>
            {adding ? "Adding..." : "Add"}
          </Button>
        </div>
        <Button size="sm" variant="secondary" icon="download" onClick={handleImport} disabled={!canImport || importing}>
          {importing ? "Importing..." : "Import from /models"}
        </Button>
      </div>

      {!canImport && (
        <p className="text-xs text-ic-muted">Add an active connection to import models.</p>
      )}

      {failed.length > 0 && (
        <p className="break-words rounded-ic-control bg-ic-danger/10 px-3 py-2 text-xs text-ic-danger">
          <span className="font-bold" data-i18n-skip>{failed.at(-1).id}: </span>{modelTestErrors[failed.at(-1).id]}
        </p>
      )}

      {allModels.length === 0 ? (
        <p className="rounded-ic-control border border-dashed border-ic-border-strong px-4 py-8 text-center text-sm text-ic-muted">
          No models yet. Add one manually or import them from the /models endpoint.
        </p>
      ) : (
        <div className="grid grid-cols-1 gap-2 md:grid-cols-2 xl:grid-cols-3">
          {shown.map(({ id, alias, source }) => (
            <CompatibleModelRow
              key={`${source}-${providerStorageAlias}/${id}`}
              modelId={id}
              fullModel={`${providerDisplayAlias}/${id}`}
              copied={copied}
              onCopy={onCopy}
              onDeleteAlias={() => source === "custom" ? onDeleteCustomModel(id) : onDeleteAlias(alias)}
              onTest={connections.length > 0 ? () => handleTestModel(id) : undefined}
              testStatus={modelTestResults[id]}
              testError={modelTestErrors[id]}
              isTesting={testingModelId === id}
            />
          ))}
        </div>
      )}
      {allModels.length > 0 && shown.length === 0 && <p className="text-sm text-ic-muted">No model matches your search.</p>}

      {allModels.length > 0 && (
        <div className="flex items-center justify-between gap-3 border-t border-ic-border pt-3 text-xs text-ic-muted">
          <span>{needle ? `${shown.length} of ${allModels.length} models` : `${allModels.length} models`}</span>
          {onRemoveAllModels && (
            <button
              type="button"
              onClick={() => onRemoveAllModels(allModels)}
              disabled={removingAllModels}
              className="flex items-center gap-1 rounded-ic-control px-2 py-1.5 font-bold text-ic-danger hover:bg-ic-danger/10 disabled:opacity-40"
            >
              <span className="material-symbols-outlined text-[16px]">delete_sweep</span>
              {removingAllModels ? "Removing..." : "Remove all"}
            </button>
          )}
        </div>
      )}
    </div>
  );
}

CompatibleModelsSection.propTypes = {
  providerStorageAlias: PropTypes.string.isRequired,
  providerDisplayAlias: PropTypes.string.isRequired,
  modelAliases: PropTypes.object.isRequired,
  customModels: PropTypes.arrayOf(PropTypes.object),
  copied: PropTypes.string,
  onCopy: PropTypes.func.isRequired,
  onDeleteAlias: PropTypes.func.isRequired,
  onAddCustomModel: PropTypes.func.isRequired,
  onDeleteCustomModel: PropTypes.func.isRequired,
  onRemoveAllModels: PropTypes.func,
  removingAllModels: PropTypes.bool,
  connections: PropTypes.arrayOf(PropTypes.shape({
    id: PropTypes.string,
    isActive: PropTypes.bool,
  })).isRequired,
  isAnthropic: PropTypes.bool,
};
