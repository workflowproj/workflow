import { useEffect, useRef } from "react";
import { Link } from "@tanstack/react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { CircleCheck, CircleStop, TriangleAlert } from "lucide-react";
import { Button, Modal, table, useToast } from "@/components/ui";
import { ProgressBar } from "@/features/admin/jira-import/parts";
import { bulkOperationQuery, bulkOperationsQuery, bulkSummary, cancelBulkOperation, type BulkOperation } from "./bulk-api";

const titles: Record<BulkOperation["action"], string> = {
  edit: "Editing issues",
  transition: "Changing status",
  delete: "Deleting issues",
};

/**
 * BulkProgress follows a bulk change: a progress bar while it runs (with Stop), then what
 * happened and which issues were skipped, and why. Closing it while it runs leaves the change
 * running; the search page offers to show it again.
 */
export function BulkProgress({ id, onClose }: { id: string; onClose: () => void }) {
  const qc = useQueryClient();
  const toast = useToast();
  const { data: op } = useQuery(bulkOperationQuery(id));
  const running = op?.status === "running";
  const stop = useMutation({
    mutationFn: () => cancelBulkOperation(id),
    onSuccess: (next) => qc.setQueryData(bulkOperationQuery(id).queryKey, next),
    onError: (e) => toast.error(e),
  });

  // When it finishes, the results (and anything showing the issues) are out of date.
  const finished = useRef(false);
  useEffect(() => {
    if (op && !running && !finished.current) {
      finished.current = true;
      qc.invalidateQueries({ queryKey: ["search"] });
      qc.invalidateQueries({ queryKey: ["issue"] });
      qc.invalidateQueries({ queryKey: bulkOperationsQuery.queryKey });
    }
  }, [op, running, qc]);

  const pct = op && op.total > 0 ? Math.round((op.processed / op.total) * 100) : 0;
  const stopping = running && (stop.isPending || stop.isSuccess);
  return (
    <Modal
      open
      onClose={onClose}
      title={op ? titles[op.action] : "Bulk change"}
      size="lg"
      footer={
        running ? (
          <>
            <Button icon={<CircleStop className="size-3.5" />} onClick={() => stop.mutate()} loading={stop.isPending} disabled={stopping}>
              {stopping ? "Stopping…" : "Stop"}
            </Button>
            <Button variant="primary" onClick={onClose}>
              Run in background
            </Button>
          </>
        ) : (
          <Button variant="primary" onClick={onClose}>
            Done
          </Button>
        )
      }
    >
      {!op ? (
        <p className="text-sm text-muted">Loading…</p>
      ) : (
        <div className="flex flex-col gap-4">
          {running ? (
            <div className="flex flex-col gap-2">
              <ProgressBar value={pct} label="Bulk change progress" />
              <p className="text-sm tabular-nums">{bulkSummary(op)}</p>
              <p className="text-xs text-muted">You can close this; the change carries on and you can come back to it from the search page.</p>
            </div>
          ) : (
            <div role="status" className="flex items-start gap-2 text-sm">
              {op.status === "done" && op.skipped === 0 ? (
                <CircleCheck className="mt-0.5 size-4 shrink-0 text-success" aria-hidden />
              ) : (
                <TriangleAlert className="mt-0.5 size-4 shrink-0 text-warning" aria-hidden />
              )}
              <span>{bulkSummary(op)}</span>
            </div>
          )}
          {op.problems.length > 0 && (
            <div className="max-h-72 overflow-y-auto rounded-md border border-line">
              <table className={table}>
                <caption className="sr-only">Skipped issues</caption>
                <thead>
                  <tr>
                    <th scope="col" className="w-28">
                      Issue
                    </th>
                    <th scope="col">Why it was skipped</th>
                  </tr>
                </thead>
                <tbody>
                  {op.problems.map((p, n) => (
                    <tr key={`${p.issueKey}-${n}`}>
                      <td className="font-mono text-xs">
                        <Link to="/browse/$issueKey" params={{ issueKey: p.issueKey }} className="text-accent hover:underline">
                          {p.issueKey}
                        </Link>
                      </td>
                      <td className="text-[13px]">{p.message}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      )}
    </Modal>
  );
}

/** RunningBulkNotice offers to show a bulk change still running (after a reload, say). */
export function RunningBulkNotice({ onShow }: { onShow: (id: string) => void }) {
  const { data: ops } = useQuery({ ...bulkOperationsQuery, refetchInterval: (q) => (q.state.data?.[0]?.status === "running" ? 5_000 : false) });
  const op = ops?.[0];
  if (op?.status !== "running") return null;
  return (
    <div className="flex flex-wrap items-center gap-2 rounded-lg border border-line bg-surface-2 px-3 py-2 text-[13px]">
      <span className="flex-1">A bulk change of yours is running: {bulkSummary(op)}</span>
      <Button size="sm" onClick={() => onShow(op.id)}>
        Show progress
      </Button>
    </div>
  );
}
