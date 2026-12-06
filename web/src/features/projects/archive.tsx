import { queryOptions, useMutation, useQueryClient } from "@tanstack/react-query";
import { Archive, ArchiveRestore } from "lucide-react";
import { api, unwrap, type Schemas } from "@/api/client";
import { Button, Modal, useToast } from "@/components/ui";
import { ErrorBox } from "@/components/ErrorBox";
import { formatDate } from "@/lib/format";

type Project = Schemas["Project"];

/** archivedProjectsQuery lists the archived projects the caller can browse (prefix ["projects"]). */
export const archivedProjectsQuery = queryOptions({
  queryKey: ["projects", "archived"],
  queryFn: () => unwrap(api.GET("/projects", { params: { query: { archived: true } } })),
  staleTime: 30_000,
});

/** useProjectArchive archives or restores a project and refreshes everything that lists projects. */
export function useProjectArchive(project: Pick<Project, "key" | "name">) {
  const qc = useQueryClient();
  const toast = useToast();
  const done = (p: Project) => {
    qc.setQueryData(["project", p.key], p);
    qc.invalidateQueries({ queryKey: ["projects"] });
    qc.invalidateQueries({ queryKey: ["project", p.key] });
  };
  const archive = useMutation({
    mutationFn: () => unwrap(api.POST("/projects/{projectKey}/archive", { params: { path: { projectKey: project.key } } })),
    onSuccess: (p) => {
      done(p);
      toast.success(`Archived ${project.name}`);
    },
  });
  const restore = useMutation({
    mutationFn: () => unwrap(api.POST("/projects/{projectKey}/restore", { params: { path: { projectKey: project.key } } })),
    onSuccess: (p) => {
      done(p);
      toast.success(`Restored ${project.name}`);
    },
    onError: (err) => toast.error(err),
  });
  return { archive, restore };
}

/** What archiving does, as the dialog and the docs describe it. */
export const archiveEffects = [
  "It leaves the sidebar, project lists, pickers and search.",
  "Its issues, boards and reports stay readable, but nothing in it can change.",
  "Scheduled automation and SLA notifications pause, and aren't replayed on restore.",
  "Its help centre takes no new requests, replies or approvals.",
  "Git activity isn't linked to its issues.",
];

/** ArchiveProjectDialog confirms archiving a project and says what it means. */
export function ArchiveProjectDialog({ open, onClose, project }: { open: boolean; onClose: () => void; project: Project }) {
  const { archive } = useProjectArchive(project);
  return (
    <Modal
      open={open}
      onClose={onClose}
      title={`Archive ${project.name}?`}
      size="sm"
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button
            variant="primary"
            icon={<Archive className="size-4" />}
            loading={archive.isPending}
            onClick={() => archive.mutate(undefined, { onSuccess: onClose })}
          >
            Archive project
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-3 text-sm">
        <p className="text-muted">The project becomes read-only until a project administrator restores it:</p>
        <ul className="list-disc space-y-1 pl-5 text-muted">
          {archiveEffects.map((e) => (
            <li key={e}>{e}</li>
          ))}
        </ul>
        <p className="text-muted">Nothing is deleted, and restoring it brings everything back.</p>
        {archive.error && <ErrorBox error={archive.error} />}
      </div>
    </Modal>
  );
}

/** archivedNote is "Archived on 3 Dec 2026 by Ada Lovelace." */
export function archivedNote(project: Pick<Project, "archivedAt" | "archivedBy">) {
  return `Archived on ${formatDate(project.archivedAt)}${project.archivedBy ? ` by ${project.archivedBy.displayName}` : ""}.`;
}

/** ArchivedBanner says a project is archived (read-only), with Restore for those who may. */
export function ArchivedBanner({ project }: { project: Project }) {
  const { restore } = useProjectArchive(project);
  if (!project.archivedAt) return null;
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-2 border-b border-warning/40 bg-warning-soft px-6 py-2 text-sm">
      <Archive aria-hidden className="size-4 shrink-0 text-warning" />
      <p className="min-w-0 flex-1">
        <span className="font-medium">This project is archived.</span>{" "}
        <span className="text-muted">It's read-only. {archivedNote(project)}</span>
      </p>
      {project.canRestore && (
        <Button size="sm" icon={<ArchiveRestore className="size-3.5" />} loading={restore.isPending} onClick={() => restore.mutate()}>
          Restore
        </Button>
      )}
    </div>
  );
}
