import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowRightLeft, Pencil, Trash2, X } from "lucide-react";
import { hasPermission, statusesQuery, useMe, useProject } from "@/api/queries";
import { PRIORITIES, type Issue, type Priority, type User } from "@/api/types";
import { Button, Checkbox, Field, Input, Modal, Select, Textarea, useToast } from "@/components/ui";
import { priorityLabel } from "@/components/issue-bits";
import { UserPicker } from "@/components/UserPicker";
import { releasesQuery, sprintsQuery } from "@/features/issues/issue-api";
import { createBulkOperation, type BulkEdit, type BulkInput, type BulkOperation } from "./bulk-api";
import { selectedCount, type Selection } from "./selection";

type Action = "edit" | "transition" | "delete";

/**
 * BulkBar is the toolbar shown while search results are selected: how many, "select all
 * matching", and the bulk actions. Starting one hands the new operation to `onStarted`, which
 * shows its progress.
 */
export function BulkBar({
  selection,
  issues,
  total,
  jql,
  projectKey,
  limit,
  onSelectAll,
  onClear,
  onStarted,
}: {
  selection: Selection;
  issues: Issue[];
  total: number;
  jql: string;
  projectKey?: string;
  limit: number;
  onSelectAll: () => void;
  onClear: () => void;
  onStarted: (op: BulkOperation) => void;
}) {
  const [open, setOpen] = useState<Action | null>(null);
  const count = selectedCount(selection, total);
  const allLoaded = issues.length > 0 && issues.every((i) => selection.all || selection.keys.includes(i.key));
  // The projects involved, when they are known: every picked issue is loaded; "all matching"
  // is known only on a project's own issue list, or when every result is loaded.
  const projects = useMemo(() => {
    if (selection.all) {
      if (projectKey) return [projectKey];
      if (issues.length < total) return undefined;
      return [...new Set(issues.map((i) => i.projectKey))];
    }
    const byKey = new Map(issues.map((i) => [i.key, i.projectKey]));
    const keys = selection.keys.map((k) => byKey.get(k));
    if (keys.some((k) => k === undefined)) return undefined;
    return [...new Set(keys as string[])];
  }, [selection, issues, total, projectKey]);
  const target: Pick<BulkInput, "issueKeys" | "jql"> = selection.all ? { jql } : { issueKeys: selection.keys };
  const common = { open: true, onClose: () => setOpen(null), count, target, projects, onStarted };

  return (
    <div role="region" aria-label="Bulk changes" className="sticky top-0 z-10 flex flex-wrap items-center gap-2 rounded-lg border border-accent/40 bg-accent-soft px-3 py-2 text-[13px]">
      <span className="font-medium text-ink" aria-live="polite">
        {count.toLocaleString()} {count === 1 ? "issue" : "issues"} selected
      </span>
      {selection.all ? (
        <span className="text-muted">All issues matching the search are selected.</span>
      ) : (
        allLoaded &&
        total > issues.length && (
          <Button
            size="sm"
            variant="ghost"
            onClick={onSelectAll}
            disabled={total > limit}
            title={total > limit ? `A bulk change can cover at most ${limit.toLocaleString()} issues. Narrow the search to select them all.` : undefined}
          >
            Select all {total.toLocaleString()} matching
          </Button>
        )
      )}
      <div className="ml-auto flex flex-wrap items-center gap-1.5">
        <Button size="sm" icon={<Pencil className="size-3.5" />} onClick={() => setOpen("edit")}>
          Edit
        </Button>
        <Button size="sm" icon={<ArrowRightLeft className="size-3.5" />} onClick={() => setOpen("transition")}>
          Change status
        </Button>
        <Button size="sm" variant="danger" icon={<Trash2 className="size-3.5" />} onClick={() => setOpen("delete")}>
          Delete
        </Button>
        <Button size="sm" variant="ghost" icon={<X className="size-3.5" />} onClick={onClear}>
          Clear selection
        </Button>
      </div>
      {open === "edit" && <EditDialog {...common} />}
      {open === "transition" && <TransitionDialog {...common} />}
      {open === "delete" && <DeleteDialog {...common} />}
    </div>
  );
}

type DialogProps = {
  open: boolean;
  onClose: () => void;
  count: number;
  target: Pick<BulkInput, "issueKeys" | "jql">;
  projects?: string[];
  onStarted: (op: BulkOperation) => void;
};

const issues = (n: number) => `${n.toLocaleString()} ${n === 1 ? "issue" : "issues"}`;

/** useStart sends a bulk change and hands it on. */
function useStart(p: DialogProps) {
  const toast = useToast();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: createBulkOperation,
    onSuccess: (op) => {
      qc.invalidateQueries({ queryKey: ["bulk-operations"] });
      p.onClose();
      p.onStarted(op);
    },
    onError: (e) => toast.error(e),
  });
}

/**
 * NotifyToggle lets admins of every project involved (or of the organisation) make a change
 * without notifying anyone. Others don't see it: their changes always notify.
 */
function NotifyToggle({ projects, value, onChange }: { projects?: string[]; value: boolean; onChange: (v: boolean) => void }) {
  const { data: me } = useMe();
  const one = projects?.length === 1 ? projects[0] : "";
  const { data: project } = useProject(one);
  const allowed = me?.orgRole === "admin" || (!!one && hasPermission(project, "project.admin"));
  if (!allowed) return null;
  return (
    <div className="flex flex-col gap-1">
      <Checkbox label="Send notifications" checked={value} onChange={(e) => onChange(e.target.checked)} />
      <p className="pl-6 text-xs text-muted">
        {value ? "Watchers and assignees are told about each change, as usual." : "Nobody is notified or emailed. Webhooks and automation rules still run."}
      </p>
    </div>
  );
}

type Choice = "keep" | "clear" | "set";

function EditDialog(p: DialogProps) {
  const start = useStart(p);
  const [priority, setPriority] = useState<Priority | "">("");
  const [assignee, setAssignee] = useState<Choice>("keep");
  const [user, setUser] = useState<User | null>(null);
  const [labelsAdd, setLabelsAdd] = useState("");
  const [labelsRemove, setLabelsRemove] = useState("");
  const [due, setDue] = useState<Choice>("keep");
  const [dueDate, setDueDate] = useState("");
  const [sprint, setSprint] = useState("");
  const [releaseAdd, setReleaseAdd] = useState("");
  const [releaseRemove, setReleaseRemove] = useState("");
  const [notify, setNotify] = useState(true);
  const one = p.projects?.length === 1 ? p.projects[0] : undefined;
  const sprints = useQuery({ ...sprintsQuery(one ?? ""), enabled: !!one });
  const releases = useQuery({ ...releasesQuery(one ?? ""), enabled: !!one });
  const openSprints = (sprints.data ?? []).filter((s) => s.state !== "closed");
  const unreleased = (releases.data ?? []).filter((r) => r.state !== "archived");

  const words = (s: string) => s.split(/[,\s]+/).map((w) => w.trim()).filter(Boolean);
  const edit: BulkEdit = {};
  if (priority) edit.priority = priority;
  if (assignee === "clear") edit.assigneeId = null;
  if (assignee === "set" && user) edit.assigneeId = user.id;
  if (words(labelsAdd).length) edit.labelsAdd = words(labelsAdd);
  if (words(labelsRemove).length) edit.labelsRemove = words(labelsRemove);
  if (due === "clear") edit.dueDate = null;
  if (due === "set" && dueDate) edit.dueDate = dueDate;
  if (sprint) edit.sprintId = sprint === "backlog" ? null : sprint;
  if (releaseAdd) edit.releaseIdsAdd = [releaseAdd];
  if (releaseRemove) edit.releaseIdsRemove = [releaseRemove];
  const empty = Object.keys(edit).length === 0;

  return (
    <Modal
      open={p.open}
      onClose={p.onClose}
      title={`Edit ${issues(p.count)}`}
      size="lg"
      footer={
        <>
          <Button onClick={p.onClose}>Cancel</Button>
          <Button variant="primary" disabled={empty} loading={start.isPending} onClick={() => start.mutate({ action: "edit", ...p.target, notify, edit })}>
            Edit {issues(p.count)}
          </Button>
        </>
      }
    >
      <form className="flex flex-col gap-4" onSubmit={(e) => e.preventDefault()}>
        <p className="text-[13px] text-muted">Only what you change here is changed; everything else stays as it is on each issue.</p>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Priority">
            {(id) => (
              <Select id={id} value={priority} onChange={(e) => setPriority(e.target.value as Priority | "")}>
                <option value="">No change</option>
                {PRIORITIES.map((pr) => (
                  <option key={pr} value={pr}>
                    {priorityLabel(pr)}
                  </option>
                ))}
              </Select>
            )}
          </Field>
          <Field label="Due date">
            {(id) => (
              <div className="flex gap-2">
                <Select id={id} value={due} onChange={(e) => setDue(e.target.value as Choice)} className="w-32 shrink-0">
                  <option value="keep">No change</option>
                  <option value="clear">Clear</option>
                  <option value="set">Set to</option>
                </Select>
                {due === "set" && <Input type="date" aria-label="New due date" value={dueDate} onChange={(e) => setDueDate(e.target.value)} />}
              </div>
            )}
          </Field>
          <Field label="Assignee">
            {(id) => (
              <div className="flex gap-2">
                <Select id={id} value={assignee} onChange={(e) => setAssignee(e.target.value as Choice)} className="w-32 shrink-0">
                  <option value="keep">No change</option>
                  <option value="clear">Unassign</option>
                  <option value="set">Assign to</option>
                </Select>
                {assignee === "set" && <UserPicker value={user} onChange={setUser} project={one} customers={false} allowNone={false} noneLabel="Choose a person" label="New assignee" />}
              </div>
            )}
          </Field>
          <div />
          <Field label="Add labels" hint="Separate labels with commas or spaces.">
            {(id) => <Input id={id} value={labelsAdd} onChange={(e) => setLabelsAdd(e.target.value)} placeholder="e.g. customer, q3" />}
          </Field>
          <Field label="Remove labels" hint="Other labels on each issue are kept.">
            {(id) => <Input id={id} value={labelsRemove} onChange={(e) => setLabelsRemove(e.target.value)} />}
          </Field>
        </div>
        {one ? (
          <div className="grid gap-4 border-t border-line pt-4 sm:grid-cols-2">
            <Field label="Sprint" hint="Sub-tasks follow their parent.">
              {(id) => (
                <Select id={id} value={sprint} onChange={(e) => setSprint(e.target.value)}>
                  <option value="">No change</option>
                  <option value="backlog">Backlog (no sprint)</option>
                  {openSprints.map((s) => (
                    <option key={s.id} value={s.id}>
                      {s.name}
                      {s.state === "active" ? " (active)" : ""}
                    </option>
                  ))}
                </Select>
              )}
            </Field>
            <div className="grid grid-cols-2 gap-2">
              <Field label="Add fix version">
                {(id) => (
                  <Select id={id} value={releaseAdd} onChange={(e) => setReleaseAdd(e.target.value)}>
                    <option value="">None</option>
                    {unreleased.map((r) => (
                      <option key={r.id} value={r.id}>
                        {r.name}
                      </option>
                    ))}
                  </Select>
                )}
              </Field>
              <Field label="Remove fix version">
                {(id) => (
                  <Select id={id} value={releaseRemove} onChange={(e) => setReleaseRemove(e.target.value)}>
                    <option value="">None</option>
                    {(releases.data ?? []).map((r) => (
                      <option key={r.id} value={r.id}>
                        {r.name}
                      </option>
                    ))}
                  </Select>
                )}
              </Field>
            </div>
          </div>
        ) : (
          <p className="border-t border-line pt-4 text-[13px] text-muted">Sprints and fix versions can be changed when all the issues are in one project.</p>
        )}
        <NotifyToggle projects={p.projects} value={notify} onChange={setNotify} />
      </form>
    </Modal>
  );
}

function TransitionDialog(p: DialogProps) {
  const start = useStart(p);
  const { data: statuses = [] } = useQuery(statusesQuery);
  const names = [...new Set(statuses.map((s) => s.name))].sort((a, b) => a.localeCompare(b));
  const [status, setStatus] = useState("");
  const [comment, setComment] = useState("");
  const [notify, setNotify] = useState(true);
  return (
    <Modal
      open={p.open}
      onClose={p.onClose}
      title={`Change the status of ${issues(p.count)}`}
      footer={
        <>
          <Button onClick={p.onClose}>Cancel</Button>
          <Button
            variant="primary"
            disabled={!status}
            loading={start.isPending}
            onClick={() => start.mutate({ action: "transition", ...p.target, notify, transition: { status, comment: comment.trim() || undefined } })}
          >
            Move {issues(p.count)}
          </Button>
        </>
      }
    >
      <form className="flex flex-col gap-4" onSubmit={(e) => e.preventDefault()}>
        <Field label="Move to" required hint="Each issue moves by a transition its workflow allows. Issues already there are left alone; ones with no way there are skipped.">
          {(id) => (
            <Select id={id} value={status} onChange={(e) => setStatus(e.target.value)} required>
              <option value="">Choose a status</option>
              {names.map((n) => (
                <option key={n} value={n}>
                  {n}
                </option>
              ))}
            </Select>
          )}
        </Field>
        <Field label="Comment" hint="Added to each issue moved. It also fills in a transition that asks for a comment.">
          {(id) => <Textarea id={id} rows={3} value={comment} onChange={(e) => setComment(e.target.value)} />}
        </Field>
        <NotifyToggle projects={p.projects} value={notify} onChange={setNotify} />
      </form>
    </Modal>
  );
}

/** Deleting more than this many issues asks for the number to be typed. */
const TYPE_TO_CONFIRM = 50;

function DeleteDialog(p: DialogProps) {
  const start = useStart(p);
  const [typed, setTyped] = useState("");
  const [notify, setNotify] = useState(true);
  const mustType = p.count > TYPE_TO_CONFIRM;
  const ok = !mustType || typed.trim() === String(p.count);
  return (
    <Modal
      open={p.open}
      onClose={p.onClose}
      title={`Delete ${issues(p.count)}`}
      size="sm"
      footer={
        <>
          <Button onClick={p.onClose}>Cancel</Button>
          <Button variant="danger" disabled={!ok} loading={start.isPending} onClick={() => start.mutate({ action: "delete", ...p.target, notify })}>
            Delete {issues(p.count)}
          </Button>
        </>
      }
    >
      <form className="flex flex-col gap-4" onSubmit={(e) => e.preventDefault()}>
        <p className="text-sm">
          The {issues(p.count)}, their sub-tasks, comments and attachments are deleted for good. Issues you can't delete are skipped.
        </p>
        {mustType && (
          <Field label={`Type ${p.count} to confirm`}>
            {(id) => <Input id={id} inputMode="numeric" autoComplete="off" value={typed} onChange={(e) => setTyped(e.target.value)} />}
          </Field>
        )}
        <NotifyToggle projects={p.projects} value={notify} onChange={setNotify} />
      </form>
    </Modal>
  );
}
