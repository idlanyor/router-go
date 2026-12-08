import PropTypes from "prop-types";
import { CapacityBadges } from "@/shared/components";

export default function ModelRow({ model, fullModel, copied, onCopy, testStatus, isCustom, onDeleteAlias, onTest, isTesting, onDisable, caps, thinkingSuffix }) {
  const displayModel = thinkingSuffix ? `${fullModel}(${thinkingSuffix})` : fullModel;
  const copyId = `model-${model.id}`;
  const status = testStatus === "ok"
    ? { icon: "check_circle", cls: "text-ic-success", label: "Test passed" }
    : testStatus === "error"
      ? { icon: "cancel", cls: "text-ic-danger", label: "Test failed" }
      : { icon: "deployed_code", cls: "text-ic-muted", label: null };
  const btn = "grid place-items-center size-10 sm:size-9 shrink-0 rounded-ic-control text-ic-muted transition-colors hover:bg-ic-surface-2 hover:text-ic-ink";

  return (
    <div className={`flex min-w-0 items-center gap-2 rounded-ic-control border bg-ic-surface pl-3 pr-1 py-1.5 ${testStatus === "error" ? "border-ic-danger/40" : testStatus === "ok" ? "border-ic-success/40" : "border-ic-border"}`}>
      <span className={`material-symbols-outlined text-[20px] shrink-0 ${status.cls}`} title={status.label || undefined}>{status.icon}</span>
      <div className="min-w-0 flex-1 py-0.5">
        <code className="block truncate font-mono text-[13px] text-ic-ink">{displayModel}</code>
        <span className="flex min-w-0 items-center gap-1.5 text-xs text-ic-muted">
          {model.name && <span className="truncate">{model.name}</span>}
          <CapacityBadges caps={caps} colorOverride="text-ic-muted" size={13} />
        </span>
      </div>
      {onTest && (
        <button type="button" onClick={onTest} disabled={isTesting} aria-label={isTesting ? "Testing" : `Test ${displayModel}`} title="Test" className={btn}>
          <span className={`material-symbols-outlined text-[19px] ${isTesting ? "animate-spin" : ""}`}>{isTesting ? "progress_activity" : "science"}</span>
        </button>
      )}
      <button type="button" onClick={() => onCopy(displayModel, copyId)} aria-label={`Copy ${displayModel}`} title="Copy" className={btn}>
        <span className={`material-symbols-outlined text-[19px] ${copied === copyId ? "text-ic-success" : ""}`}>{copied === copyId ? "check" : "content_copy"}</span>
      </button>
      {(isCustom || onDisable) && (
        <button
          type="button"
          onClick={isCustom ? onDeleteAlias : onDisable}
          aria-label={isCustom ? "Remove custom model" : "Disable this model"}
          title={isCustom ? "Remove" : "Disable"}
          className={`${btn} hover:bg-ic-danger/10 hover:text-ic-danger`}
        >
          <span className="material-symbols-outlined text-[19px]">{isCustom ? "delete" : "block"}</span>
        </button>
      )}
    </div>
  );
}

ModelRow.propTypes = {
  model: PropTypes.shape({ id: PropTypes.string.isRequired }).isRequired,
  fullModel: PropTypes.string.isRequired,
  alias: PropTypes.string,
  copied: PropTypes.string,
  onCopy: PropTypes.func.isRequired,
  testStatus: PropTypes.oneOf(["ok", "error"]),
  isCustom: PropTypes.bool,
  isFree: PropTypes.bool,
  onDeleteAlias: PropTypes.func,
  onTest: PropTypes.func,
  isTesting: PropTypes.bool,
  onDisable: PropTypes.func,
  caps: PropTypes.object,
  thinkingSuffix: PropTypes.string,
};
