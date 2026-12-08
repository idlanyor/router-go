import { useState, useEffect, useCallback, useMemo, Fragment } from "react";
import PropTypes from "prop-types";
import { cn } from "@/shared/utils/cn";
import Pagination from "@/shared/components/Pagination";

const fmt = (n) => new Intl.NumberFormat().format(n || 0);
const fmtCost = (n) => `$${(n || 0).toFixed(2)}`;

function fmtTime(iso) {
  if (!iso) return "Never";
  const diffMins = Math.floor((Date.now() - new Date(iso)) / 60000);
  if (diffMins < 1) return "Just now";
  if (diffMins < 60) return `${diffMins}m ago`;
  if (diffMins < 1440) return `${Math.floor(diffMins / 60)}h ago`;
  return new Date(iso).toLocaleDateString();
}

function SortIcon({ field, currentSort, currentOrder }) {
  if (currentSort !== field) {
    return (
      <span className="material-symbols-outlined text-[14px] opacity-30 group-hover:opacity-70 transition-opacity inline-block align-middle ml-1">
        unfold_more
      </span>
    );
  }
  return (
    <span className="material-symbols-outlined text-[15px] text-primary inline-block align-middle ml-1">
      {currentOrder === "asc" ? "arrow_upward" : "arrow_downward"}
    </span>
  );
}

SortIcon.propTypes = {
  field: PropTypes.string.isRequired,
  currentSort: PropTypes.string.isRequired,
  currentOrder: PropTypes.string.isRequired,
};

/**
 * Render token or cost cells based on viewMode
 */
function ValueCells({ item, viewMode, isSummary = false }) {
  if (viewMode === "tokens") {
    return (
      <>
        <td className="px-3 sm:px-5 py-3 text-right font-mono text-xs text-text-muted">
          {isSummary && item.promptTokens === undefined
            ? "—"
            : fmt(item.promptTokens)}
        </td>
        <td className="px-3 sm:px-5 py-3 text-right font-mono text-xs text-ic-accent-text">
          {item.cachedTokens ? fmt(item.cachedTokens) : "—"}
        </td>
        <td className="px-3 sm:px-5 py-3 text-right font-mono text-xs text-ic-success">
          {isSummary && item.completionTokens === undefined
            ? "—"
            : fmt(item.completionTokens)}
        </td>
        <td className="px-3 sm:px-5 py-3 text-right font-mono text-xs font-bold text-text-main">
          {fmt(item.totalTokens)}
        </td>
      </>
    );
  }
  return (
    <>
      <td className="px-3 sm:px-5 py-3 text-right font-mono text-xs text-text-muted">
        {isSummary && item.inputCost === undefined
          ? "—"
          : fmtCost(item.inputCost)}
      </td>
      <td className="px-3 sm:px-5 py-3 text-right font-mono text-xs text-ic-accent-text">
        {item.cachedCost ? fmtCost(item.cachedCost) : "—"}
      </td>
      <td className="px-3 sm:px-5 py-3 text-right font-mono text-xs text-ic-success">
        {isSummary && item.outputCost === undefined
          ? "—"
          : fmtCost(item.outputCost)}
      </td>
      <td className="px-3 sm:px-5 py-3 text-right font-mono text-xs font-bold text-ic-warning">
        {fmtCost(item.totalCost || item.cost)}
      </td>
    </>
  );
}

ValueCells.propTypes = {
  item: PropTypes.object.isRequired,
  viewMode: PropTypes.string.isRequired,
  isSummary: PropTypes.bool,
};

/**
 * Enhanced sortable UsageTable with search, expand/collapse all, and pagination
 */
export default function UsageTable({
  title,
  columns,
  groupedData = [],
  tableType,
  sortBy,
  sortOrder,
  onToggleSort,
  viewMode,
  storageKey,
  renderDetailCells,
  renderSummaryCells,
  emptyMessage,
}) {
  const [expanded, setExpanded] = useState(new Set());
  const [searchQuery, setSearchQuery] = useState("");
  const [currentPage, setCurrentPage] = useState(1);
  const [pageSize, setPageSize] = useState(15);

  // Load expanded state
  useEffect(() => {
    try {
      const saved = localStorage.getItem(storageKey);
      if (saved) setExpanded(new Set(JSON.parse(saved)));
    } catch (e) {
      console.error(`Failed to load ${storageKey}:`, e);
    }
  }, [storageKey]);

  // Save expanded state
  useEffect(() => {
    try {
      localStorage.setItem(storageKey, JSON.stringify([...expanded]));
    } catch (e) {
      console.error(`Failed to save ${storageKey}:`, e);
    }
  }, [expanded, storageKey]);

  // Reset pagination when tableType or search changes
  useEffect(() => {
    setCurrentPage(1);
  }, [tableType, searchQuery]);

  const toggleGroup = useCallback((groupKey) => {
    setExpanded((prev) => {
      const next = new Set(prev);
      next.has(groupKey) ? next.delete(groupKey) : next.add(groupKey);
      return next;
    });
  }, []);

  // Filtered grouped data by search query
  const filteredGroups = useMemo(() => {
    if (!searchQuery.trim()) return groupedData;
    const q = searchQuery.toLowerCase();
    return groupedData.filter((group) => {
      if (group.groupKey?.toLowerCase().includes(q)) return true;
      return (group.items || []).some(
        (item) =>
          item.rawModel?.toLowerCase().includes(q) ||
          item.provider?.toLowerCase().includes(q) ||
          item.accountName?.toLowerCase().includes(q) ||
          item.keyName?.toLowerCase().includes(q) ||
          item.endpoint?.toLowerCase().includes(q)
      );
    });
  }, [groupedData, searchQuery]);

  // Expand / Collapse all
  const allExpanded =
    filteredGroups.length > 0 &&
    filteredGroups.every((g) => expanded.has(g.groupKey));

  const toggleExpandAll = () => {
    if (allExpanded) {
      setExpanded(new Set());
    } else {
      setExpanded(new Set(filteredGroups.map((g) => g.groupKey)));
    }
  };

  // Pagination slice
  const totalItems = filteredGroups.length;
  const paginatedGroups = useMemo(() => {
    const start = (currentPage - 1) * pageSize;
    return filteredGroups.slice(start, start + pageSize);
  }, [filteredGroups, currentPage, pageSize]);

  const valueColumns = useMemo(() => {
    if (viewMode === "tokens") {
      return [
        { field: "promptTokens", label: "Input" },
        { field: "cachedTokens", label: "Cached" },
        { field: "completionTokens", label: "Output" },
        { field: "totalTokens", label: "Total Tokens" },
      ];
    }
    return [
      { field: "promptTokens", label: "Input Cost" },
      { field: "cachedCost", label: "Cached Cost" },
      { field: "completionTokens", label: "Output Cost" },
      { field: "cost", label: "Total Cost" },
    ];
  }, [viewMode]);

  const totalColSpan = columns.length + valueColumns.length;

  return (
    <div
      className={cn(
        "flex min-w-0 flex-col overflow-hidden rounded-ic-card transition-all",
        "border border-ic-border",
        "bg-surface",
        ""
      )}
    >
      {/* Table Action Bar */}
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 p-3.5 sm:p-4 border-b border-ic-border bg-surface-2/40">
        {/* Left: Search input */}
        <div className="relative flex-1 max-w-md">
          <span className="material-symbols-outlined absolute left-3 top-1/2 -translate-y-1/2 text-text-muted text-[18px]">
            search
          </span>
          <input
            type="text"
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            placeholder="Search model, provider, account, endpoint..."
            className={cn(
              "w-full pl-9 pr-8 py-1.5 text-xs rounded-ic-control transition-all",
              "border border-border-subtle bg-surface text-text-main",
              "focus:outline-none focus:border-primary focus:ring-1 focus:ring-primary/40",
              "placeholder:text-text-muted/60"
            )}
          />
          {searchQuery && (
            <button
              type="button"
              onClick={() => setSearchQuery("")}
              className="absolute right-2.5 top-1/2 -translate-y-1/2 text-text-muted hover:text-text-main cursor-pointer"
            >
              <span className="material-symbols-outlined text-[16px]">close</span>
            </button>
          )}
        </div>

        {/* Right: Counter & Expand All Toggle */}
        <div className="flex items-center gap-2 self-end sm:self-auto">
          <span className="text-[11px] font-mono text-text-muted">
            {filteredGroups.length}{" "}
            {filteredGroups.length === 1 ? "group" : "groups"}
          </span>
          <button
            type="button"
            onClick={toggleExpandAll}
            disabled={filteredGroups.length === 0}
            className={cn(
              "flex items-center gap-1.5 px-2.5 py-1 text-xs font-semibold rounded-ic-control transition-all cursor-pointer",
              "border border-ic-border",
              "bg-surface hover:bg-surface-2 text-text-muted hover:text-text-main",
              "disabled:opacity-40 disabled:cursor-not-allowed",
              " "
            )}
          >
            <span className="material-symbols-outlined text-[16px]">
              {allExpanded ? "unfold_less" : "unfold_more"}
            </span>
            <span>{allExpanded ? "Collapse All" : "Expand All"}</span>
          </button>
        </div>
      </div>

      {/* Table Data View */}
      <div className="overflow-x-auto custom-scrollbar">
        <table className="w-full text-sm text-left border-collapse">
          {/* Table Header */}
          <thead className="bg-ic-surface-2 text-ic-muted text-xs font-bold border-b border-ic-border">
            <tr>
              {columns.map((col) => (
                <th
                  key={col.field}
                  onClick={() => onToggleSort(tableType, col.field)}
                  className={cn(
                    "px-3 sm:px-5 py-3 cursor-pointer hover:bg-surface-2 transition-colors select-none group whitespace-nowrap first:sticky first:left-0 first:z-10 first:bg-ic-surface-2",
                    col.align === "right" ? "text-right" : "text-left"
                  )}
                >
                  <span>{col.label}</span>
                  <SortIcon
                    field={col.field}
                    currentSort={sortBy}
                    currentOrder={sortOrder}
                  />
                </th>
              ))}
              {valueColumns.map((col) => (
                <th
                  key={col.field}
                  onClick={() => onToggleSort(tableType, col.field)}
                  className="px-3 sm:px-5 py-3 text-right cursor-pointer hover:bg-surface-2 transition-colors select-none group whitespace-nowrap"
                >
                  <span>{col.label}</span>
                  <SortIcon
                    field={col.field}
                    currentSort={sortBy}
                    currentOrder={sortOrder}
                  />
                </th>
              ))}
            </tr>
          </thead>

          {/* Table Body */}
          <tbody className="divide-y divide-border/50">
            {paginatedGroups.map((group) => {
              const isExpanded = expanded.has(group.groupKey);
              return (
                <Fragment key={group.groupKey}>
                  {/* Group Summary Row */}
                  <tr
                    onClick={() => toggleGroup(group.groupKey)}
                    className={cn(
                      "cursor-pointer transition-colors group select-none",
                      isExpanded
                        ? "bg-surface-2/50 font-semibold"
                        : "hover:bg-surface-2/30"
                    )}
                  >
                    <td className="px-3 sm:px-5 py-3 sticky left-0 z-[1] bg-ic-surface">
                      <div className="flex items-center gap-2">
                        <span
                          className={cn(
                            "material-symbols-outlined text-[18px] text-text-muted transition-transform duration-200 shrink-0",
                            isExpanded ? "rotate-90 text-primary" : ""
                          )}
                        >
                          chevron_right
                        </span>
                        <span
                          className={cn(
                            "font-bold font-mono text-xs transition-colors truncate max-w-[42vw] sm:max-w-md",
                            group.summary.pending > 0
                              ? "text-primary"
                              : "text-text-main"
                          )}
                        >
                          {group.groupKey}
                        </span>
                        {group.items.length > 1 && (
                          <span className="text-[10px] font-mono px-1.5 py-0.2 rounded bg-surface border border-border-subtle text-text-muted">
                            {group.items.length}
                          </span>
                        )}
                      </div>
                    </td>
                    {renderSummaryCells(group)}
                    <ValueCells
                      item={group.summary}
                      viewMode={viewMode}
                      isSummary
                    />
                  </tr>

                  {/* Detail Items Child Rows */}
                  {isExpanded &&
                    group.items.map((item) => (
                      <tr
                        key={`detail-${item.key}`}
                        className="bg-surface-2/20 hover:bg-surface-2/40 transition-colors border-l-2 border-primary/50 text-xs"
                      >
                        {renderDetailCells(item)}
                        <ValueCells item={item} viewMode={viewMode} />
                      </tr>
                    ))}
                </Fragment>
              );
            })}

            {/* Empty State */}
            {paginatedGroups.length === 0 && (
              <tr>
                <td
                  colSpan={totalColSpan}
                  className="px-6 py-12 text-center text-text-muted text-xs"
                >
                  <div className="flex flex-col items-center justify-center gap-2">
                    <span className="material-symbols-outlined text-[32px] opacity-30">
                      search_off
                    </span>
                    <span>
                      {searchQuery
                        ? `No items found matching "${searchQuery}"`
                        : emptyMessage}
                    </span>
                    {searchQuery && (
                      <button
                        type="button"
                        onClick={() => setSearchQuery("")}
                        className="text-primary hover:underline text-xs font-semibold mt-1"
                      >
                        Clear search
                      </button>
                    )}
                  </div>
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>

      {/* Pagination Footer */}
      {totalItems > 10 && (
        <div className="border-t border-ic-border bg-surface-2/20 px-3">
          <Pagination
            currentPage={currentPage}
            pageSize={pageSize}
            totalItems={totalItems}
            onPageChange={setCurrentPage}
            onPageSizeChange={setPageSize}
          />
        </div>
      )}
    </div>
  );
}

UsageTable.propTypes = {
  title: PropTypes.string,
  columns: PropTypes.arrayOf(
    PropTypes.shape({
      field: PropTypes.string.isRequired,
      label: PropTypes.string.isRequired,
      align: PropTypes.string,
    })
  ).isRequired,
  groupedData: PropTypes.array.isRequired,
  tableType: PropTypes.string.isRequired,
  sortBy: PropTypes.string.isRequired,
  sortOrder: PropTypes.string.isRequired,
  onToggleSort: PropTypes.func.isRequired,
  viewMode: PropTypes.string.isRequired,
  storageKey: PropTypes.string.isRequired,
  renderDetailCells: PropTypes.func.isRequired,
  renderSummaryCells: PropTypes.func.isRequired,
  emptyMessage: PropTypes.string.isRequired,
};

export { fmt, fmtCost, fmtTime };
