import { useEffect, useRef } from "react";
import { Link } from "@tanstack/react-router";
import { useQueryClient } from "@tanstack/react-query";
import { ArrowDown, ArrowUp, SearchX } from "lucide-react";
import type { Issue } from "@/api/types";
import { Button, EmptyState } from "@/components/ui";
import { IssueTypeIcon, PriorityIcon, priorityLabel, StatusBadge } from "@/components/issue-bits";
import { UserAvatar } from "@/components/UserAvatar";
import { cn } from "@/lib/cn";
import { formatDateTime, relativeTime } from "@/lib/format";
import { issueQuery } from "@/features/issues/issue-api";
import { currentSort } from "./jql";
import { isSelected, pageState, type Selection, type SelectionAction } from "./selection";

type Column = { id: string; label: string; sort: string; desc?: boolean; className?: string; srOnly?: boolean };

// Widths and visibility follow the table's own width (container queries), so the summary keeps
// room in a narrow page, a project tab or on a phone. `cell` is shared by headers and cells.
const cell: Record<string, string> = {
  type: "w-10",
  key: "w-20 @xl:w-24",
  summary: "",
  status: "hidden w-36 @lg:table-cell",
  priority: "hidden w-20 @2xl:table-cell",
  assignee: "w-12 @3xl:w-40",
  updated: "hidden w-28 @3xl:table-cell",
  points: "hidden w-16 text-right @4xl:table-cell",
};

const COLUMNS: Column[] = [
  { id: "type", label: "Type", sort: "type", srOnly: true },
  { id: "key", label: "Key", sort: "key" },
  { id: "summary", label: "Summary", sort: "summary" },
  { id: "status", label: "Status", sort: "status" },
  { id: "priority", label: "Priority", sort: "priority", desc: true },
  { id: "assignee", label: "Assignee", sort: "assignee" },
  { id: "updated", label: "Updated", sort: "updated", desc: true },
  { id: "points", label: "Points", sort: "storyPoints", desc: true },
].map((c) => ({ ...c, className: cell[c.id] }));

const norm = (s: string) => s.toLowerCase().replace(/[\s_-]/g, "");
const sortAliases: Record<string, string> = { issuetype: "type", issuekey: "key", points: "storypoints", updateddate: "updated" };

/** What a table with checkboxes needs: the selection, and a way to change it. */
export type Selectable = { selection: Selection; onSelect: (a: SelectionAction) => void };

/**
 * ResultsTable lists search results. Clicking a column header re-sorts (the navigator rewrites
 * ORDER BY); clicking a row, or Enter on a focused row, opens the issue. With `selectable`, a
 * checkbox column picks issues for a bulk change: shift-click picks a range, and `x` ticks the
 * focused row.
 */
export function ResultsTable({
  jql,
  issues,
  total,
  selectedKey,
  loading,
  hasMore,
  loadingMore,
  onOpen,
  onSort,
  onLoadMore,
  dimmed,
  selectable,
}: {
  jql: string;
  issues: Issue[];
  total: number;
  selectedKey?: string;
  loading: boolean;
  hasMore: boolean;
  loadingMore: boolean;
  onOpen: (key: string) => void;
  onSort: (field: string, defaultDesc: boolean) => void;
  onLoadMore: () => void;
  dimmed?: boolean;
  selectable?: Selectable;
}) {
  const sort = currentSort(jql);
  const loaded = issues.map((i) => i.key);
  const sortField = sort ? (sortAliases[norm(sort.field)] ?? norm(sort.field)) : undefined;
  return (
    <div className="@container overflow-hidden rounded-lg border border-line bg-surface">
      <div className="overflow-x-auto">
        <table className="w-full table-fixed border-collapse text-sm">
          <thead>
            <tr className="border-b border-line bg-surface-2/50">
              {selectable && (
                <th scope="col" className="w-10 px-3 py-0 text-left">
                  <HeaderCheckbox state={pageState(selectable.selection, loaded)} onChange={(on) => selectable.onSelect({ type: "page", loaded, on })} />
                </th>
              )}
              {COLUMNS.map((c) => {
                const active = sortField === norm(c.sort);
                return (
                  <th
                    key={c.id}
                    scope="col"
                    className={cn("px-3 py-0 text-left text-xs font-semibold text-muted", c.className)}
                    aria-sort={active ? (sort?.desc ? "descending" : "ascending") : undefined}
                  >
                    <button
                      type="button"
                      onClick={() => onSort(c.sort, !!c.desc)}
                      title={`Sort by ${c.id === "points" ? "story points" : c.label.toLowerCase()}`}
                      className={cn("-mx-1.5 inline-flex h-9 items-center gap-1 rounded px-1.5 hover:text-ink", c.id === "points" && "flex-row-reverse", active && "text-ink")}
                    >
                      <span className={cn(c.srOnly && "sr-only", c.id === "assignee" && "sr-only @3xl:not-sr-only")}>{c.label}</span>
                      {active && (sort?.desc ? <ArrowDown className="size-3.5" /> : <ArrowUp className="size-3.5" />)}
                    </button>
                  </th>
                );
              })}
            </tr>
          </thead>
          <tbody className={cn("transition-opacity", dimmed && "opacity-60")}>
            {loading && issues.length === 0
              ? Array.from({ length: 8 }, (_, i) => <SkeletonRow key={i} checkbox={!!selectable} />)
              : issues.map((issue) => (
                  <Row
                    key={issue.id}
                    issue={issue}
                    selected={issue.key === selectedKey}
                    onOpen={onOpen}
                    picked={selectable ? isSelected(selectable.selection, issue.key) : undefined}
                    onPick={selectable && ((range) => selectable.onSelect({ type: range ? "range" : "toggle", key: issue.key, loaded }))}
                  />
                ))}
          </tbody>
        </table>
      </div>
      {!loading && issues.length === 0 && (
        <EmptyState
          icon={<SearchX className="size-8" />}
          title="No issues match this search"
          body="Try removing a filter, widening a date range or checking the spelling of names and keys."
        />
      )}
      {issues.length > 0 && (
        <div className="flex items-center justify-between gap-3 border-t border-line px-3 py-2 text-[13px] text-muted">
          <span>
            {issues.length < total ? (
              <>
                Showing <span className="font-medium text-ink tabular-nums">{issues.length}</span> of <span className="font-medium text-ink tabular-nums">{total}</span> issues
              </>
            ) : (
              <>
                <span className="font-medium text-ink tabular-nums">{total}</span> {total === 1 ? "issue" : "issues"}
              </>
            )}
          </span>
          {hasMore && (
            <Button size="sm" onClick={onLoadMore} loading={loadingMore}>
              Load more
            </Button>
          )}
        </div>
      )}
    </div>
  );
}

/** HeaderCheckbox ticks every loaded issue, or none; it shows a dash when only some are ticked. */
function HeaderCheckbox({ state, onChange }: { state: "all" | "some" | "none"; onChange: (on: boolean) => void }) {
  const ref = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (ref.current) ref.current.indeterminate = state === "some";
  }, [state]);
  return (
    <input
      ref={ref}
      type="checkbox"
      aria-label="Select all loaded issues"
      checked={state === "all"}
      onChange={() => onChange(state !== "all")}
      className="size-4 cursor-pointer rounded border-line-strong align-middle accent-accent"
    />
  );
}

function Row({
  issue,
  selected,
  onOpen,
  picked,
  onPick,
}: {
  issue: Issue;
  selected: boolean;
  onOpen: (key: string) => void;
  picked?: boolean;
  onPick?: (range: boolean) => void;
}) {
  const done = issue.status.category === "done";
  const qc = useQueryClient();
  // Warm the drawer's data when the pointer rests on a row.
  const hover = useRef<ReturnType<typeof setTimeout>>(undefined);
  return (
    <tr
      onMouseEnter={() => (hover.current = setTimeout(() => qc.prefetchQuery({ ...issueQuery(issue.key), staleTime: 10_000 }), 120))}
      onMouseLeave={() => clearTimeout(hover.current)}
      tabIndex={0}
      aria-selected={selected}
      onClick={() => onOpen(issue.key)}
      onKeyDown={(e) => {
        const row = e.currentTarget;
        if (e.key === "Enter") onOpen(issue.key);
        else if (e.key === "ArrowDown" || e.key === "j") {
          e.preventDefault();
          (row.nextElementSibling as HTMLElement | null)?.focus();
        } else if (e.key === "ArrowUp" || e.key === "k") {
          e.preventDefault();
          (row.previousElementSibling as HTMLElement | null)?.focus();
        } else if (e.key === "x" && onPick && !e.metaKey && !e.ctrlKey && !e.altKey) {
          e.preventDefault();
          onPick(e.shiftKey);
        }
      }}
      className={cn(
        "cursor-pointer border-b border-line last:border-b-0 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-accent",
        selected ? "bg-accent-soft" : picked ? "bg-accent-soft/50" : "hover:bg-surface-2",
      )}
    >
      {onPick && (
        // The whole cell ticks the box, so a near miss doesn't open the issue.
        <td className="w-10 p-0" onClick={(e) => e.stopPropagation()}>
          <label className="flex h-full cursor-pointer items-center px-3 py-2.5">
            <input
              type="checkbox"
              aria-label={`Select ${issue.key}`}
              checked={!!picked}
              onChange={() => {}}
              onClick={(e) => onPick(e.shiftKey)}
              className="size-4 cursor-pointer rounded border-line-strong accent-accent"
            />
          </label>
        </td>
      )}
      <td className={cn("px-3 py-2", cell.type)}>
        <IssueTypeIcon type={issue.type} />
      </td>
      <td className={cn("px-3 py-2", cell.key)}>
        <Link
          to="/browse/$issueKey"
          params={{ issueKey: issue.key }}
          tabIndex={-1}
          onClick={(e) => {
            e.stopPropagation();
            if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
            e.preventDefault();
            onOpen(issue.key);
          }}
          className={cn("font-mono text-xs whitespace-nowrap text-muted hover:text-accent hover:underline", done && "line-through")}
        >
          {issue.key}
        </Link>
      </td>
      <td className="px-3 py-2">
        <div className="flex min-w-0 items-center gap-2">
          <span className="truncate font-medium text-ink" title={issue.summary}>
            {issue.summary}
          </span>
          {issue.labels.slice(0, 2).map((l) => (
            <span key={l} className="hidden shrink-0 rounded bg-surface-2 px-1.5 text-[11px] text-muted xl:inline">
              {l}
            </span>
          ))}
        </div>
        {issue.parent && (
          <p className="truncate text-xs text-faint">
            {issue.parent.key} · {issue.parent.summary}
          </p>
        )}
        <StatusBadge status={issue.status} className="mt-1 @lg:hidden" />
      </td>
      <td className={cn("px-3 py-2", cell.status)}>
        <StatusBadge status={issue.status} />
      </td>
      <td className={cn("px-3 py-2", cell.priority)}>
        <span title={`${priorityLabel(issue.priority)} priority`} className="flex items-center">
          <PriorityIcon priority={issue.priority} />
        </span>
      </td>
      <td className={cn("px-3 py-2", cell.assignee)}>
        <span className="flex min-w-0 items-center gap-2 text-[13px]" title={issue.assignee?.displayName ?? "Unassigned"}>
          <UserAvatar user={issue.assignee} size={20} />
          <span className={cn("hidden truncate @3xl:inline", !issue.assignee && "text-faint")}>{issue.assignee?.displayName ?? "Unassigned"}</span>
        </span>
      </td>
      <td className={cn("px-3 py-2 text-[13px] whitespace-nowrap text-muted", cell.updated)} title={formatDateTime(issue.updatedAt)}>
        {relativeTime(issue.updatedAt)}
      </td>
      <td className={cn("px-3 py-2 text-[13px] text-muted tabular-nums", cell.points)}>{issue.storyPoints ?? <span className="text-faint">–</span>}</td>
    </tr>
  );
}

function SkeletonRow({ checkbox }: { checkbox: boolean }) {
  return (
    <tr className="border-b border-line last:border-b-0">
      {checkbox && <td className="w-10 px-3 py-3" />}
      {COLUMNS.map((c) => (
        <td key={c.id} className={cn("px-3 py-3", c.className)}>
          <div className={cn("h-3 animate-pulse rounded bg-surface-3", c.id === "summary" ? "w-3/4" : c.id === "type" ? "size-4" : "w-2/3")} />
        </td>
      ))}
    </tr>
  );
}
