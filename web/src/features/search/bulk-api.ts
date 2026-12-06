import { queryOptions } from "@tanstack/react-query";
import { api, unwrap } from "@/api/client";
import type { components } from "@/api/schema";

export type BulkOperation = components["schemas"]["BulkOperation"];
export type BulkInput = components["schemas"]["BulkOperationInput"];
export type BulkEdit = components["schemas"]["BulkEdit"];

/** The person's recent bulk changes, newest first: a running one is picked up after a reload. */
export const bulkOperationsQuery = queryOptions({
  queryKey: ["bulk-operations"],
  queryFn: () => unwrap(api.GET("/bulk-operations")),
  staleTime: 5_000,
});

/** One bulk change, polled every second while it runs. */
export const bulkOperationQuery = (id: string) =>
  queryOptions({
    queryKey: ["bulk-operations", id],
    queryFn: () => unwrap(api.GET("/bulk-operations/{operationId}", { params: { path: { operationId: id } } })),
    refetchInterval: (q) => (q.state.data?.status === "running" ? 1_000 : false),
  });

export const createBulkOperation = (body: BulkInput) => unwrap(api.POST("/bulk-operations", { body }));

export const cancelBulkOperation = (id: string) => unwrap(api.POST("/bulk-operations/{operationId}/cancel", { params: { path: { operationId: id } } }));

/** exportUrl is the CSV download of a query's results; `includeArchived` as for the search. */
export function exportUrl(jql: string, includeArchived = false) {
  const params = new URLSearchParams({ jql });
  if (includeArchived) params.set("includeArchived", "true");
  return `/api/v1/search/export?${params}`;
}

const verbs: Record<BulkOperation["action"], [string, string]> = {
  edit: ["Edited", "Editing"],
  transition: ["Moved", "Moving"],
  delete: ["Deleted", "Deleting"],
};

/** bulkSummary says how a bulk change went, in a sentence: "Edited 58 issues; 2 skipped." */
export function bulkSummary(op: BulkOperation): string {
  const n = (k: number) => `${k.toLocaleString()} ${k === 1 ? "issue" : "issues"}`;
  const [done, doing] = verbs[op.action];
  const skipped = op.skipped > 0 ? `; ${op.skipped.toLocaleString()} skipped` : "";
  switch (op.status) {
    case "running":
      return `${doing} ${op.processed.toLocaleString()} of ${n(op.total)}…`;
    case "done":
      return `${done} ${n(op.succeeded)}${skipped}.`;
    case "cancelled":
      return `Stopped after ${n(op.processed)}: ${op.succeeded.toLocaleString()} changed${skipped}.`;
    case "failed":
      return `The change stopped after ${n(op.processed)}${op.error ? `: ${op.error}` : "."}`;
  }
}
