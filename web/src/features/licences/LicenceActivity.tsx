import { useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Download, FileText, Paperclip, Pencil, Trash2 } from "lucide-react";
import { Button, IconButton, Spinner, useConfirm, useToast } from "@/components/ui";
import { ErrorBox } from "@/components/ErrorBox";
import { Markdown } from "@/components/Markdown";
import { MarkdownEditor } from "@/components/MarkdownEditor";
import { UserAvatar } from "@/components/UserAvatar";
import { formatBytes, formatDateTime, relativeTime } from "@/lib/format";
import { licenceCommentsQuery, licenceHistoryQuery, useLicenceCollab, type Licence, type LicenceComment } from "./api";
import { changeText, historyText } from "./model";

const heading = "text-xs font-semibold tracking-wide text-muted uppercase";

/** Files are what is kept with a licence: the contract, quotes, invoices. Managers add and remove them. */
export function Files({ licence: l }: { licence: Licence }) {
  const { attach, deleteAttachment } = useLicenceCollab(l.id);
  const confirm = useConfirm();
  const toast = useToast();
  const input = useRef<HTMLInputElement>(null);
  const [uploading, setUploading] = useState(0);
  const files = l.attachments ?? [];
  if (files.length === 0 && !l.canManage) return null;

  const upload = async (picked: File[]) => {
    setUploading(picked.length);
    for (const file of picked) {
      try {
        await attach.mutateAsync(file);
      } catch (err) {
        toast.error(err);
      }
      setUploading((n) => n - 1);
    }
  };

  return (
    <section aria-label="Files">
      <div className="mb-1 flex items-center justify-between gap-2">
        <h3 className={heading}>Files</h3>
        {l.canManage && (
          <>
            <input
              ref={input}
              type="file"
              multiple
              hidden
              aria-label="Attach files to the licence"
              onChange={(e) => {
                void upload(Array.from(e.target.files ?? []));
                e.target.value = "";
              }}
            />
            <Button size="sm" icon={<Paperclip className="size-3.5" />} loading={uploading > 0} onClick={() => input.current?.click()}>
              Attach a file
            </Button>
          </>
        )}
      </div>
      {files.length === 0 ? (
        <p className="text-sm text-muted">Nothing attached. Keep the contract, quotes and invoices here.</p>
      ) : (
        <ul className="divide-y divide-line rounded-md border border-line">
          {files.map((f) => (
            <li key={f.id} className="flex items-center gap-2.5 px-3 py-2 text-sm">
              <FileText aria-hidden className="size-4 shrink-0 text-faint" />
              <span className="min-w-0 flex-1">
                <a href={f.url} download={f.filename} className="block truncate font-medium hover:text-accent">
                  {f.filename}
                </a>
                <span className="block truncate text-xs text-muted" title={formatDateTime(f.createdAt)}>
                  {formatBytes(f.size)} · {f.uploader ? `${f.uploader.displayName} · ` : ""}
                  {relativeTime(f.createdAt)}
                </span>
              </span>
              <a href={f.url} download={f.filename} aria-label={`Download ${f.filename}`} title="Download" className="inline-flex size-7 items-center justify-center rounded-md text-muted hover:bg-surface-2 hover:text-ink">
                <Download className="size-4" />
              </a>
              {l.canManage && (
                <IconButton
                  label={`Remove ${f.filename}`}
                  size="sm"
                  disabled={deleteAttachment.isPending}
                  onClick={async () => {
                    if (await confirm({ title: "Remove this file?", body: `${f.filename} will be deleted from ${l.name}.`, confirmLabel: "Remove", danger: true })) deleteAttachment.mutate(f.id);
                  }}
                >
                  <Trash2 className="size-4" />
                </IconButton>
              )}
            </li>
          ))}
        </ul>
      )}
      {deleteAttachment.error && <ErrorBox className="mt-2" error={deleteAttachment.error} />}
    </section>
  );
}

/** Comments are the discussion about a licence; its owner is told about new ones. */
export function Comments({ licence: l }: { licence: Licence }) {
  const { data: comments, isLoading, error } = useQuery(licenceCommentsQuery(l.id));
  const { comment } = useLicenceCollab(l.id);
  const [draft, setDraft] = useState("");
  const [editorKey, setEditorKey] = useState(0);
  const send = () => {
    if (!draft.trim() || comment.isPending) return;
    comment.mutate(draft, {
      onSuccess: () => {
        setDraft("");
        setEditorKey((k) => k + 1); // a fresh, empty editor
      },
    });
  };
  return (
    <section aria-label="Comments">
      <h3 className={`mb-2 ${heading}`}>
        Comments{comments && comments.length > 0 && <span className="font-normal normal-case"> {comments.length}</span>}
      </h3>
      {isLoading && <Spinner />}
      {error && <ErrorBox error={error} />}
      {comments && comments.length === 0 && !l.canComment && <p className="text-sm text-muted">No comments.</p>}
      {comments && comments.length > 0 && (
        <ul className="mb-3 flex flex-col gap-3">
          {comments.map((c) => (
            <CommentItem key={c.id} licence={l} comment={c} />
          ))}
        </ul>
      )}
      {l.canComment && (
        <div className="flex flex-col gap-2">
          <MarkdownEditor key={editorKey} label="Add a comment" value={draft} onChange={setDraft} onSubmit={send} placeholder="Add a comment… The owner is told." minHeight={64} />
          {comment.error && <ErrorBox error={comment.error} />}
          <div>
            <Button size="sm" variant="primary" disabled={!draft.trim()} loading={comment.isPending} onClick={send}>
              Comment
            </Button>
          </div>
        </div>
      )}
    </section>
  );
}

function CommentItem({ licence: l, comment: c }: { licence: Licence; comment: LicenceComment }) {
  const { editComment, deleteComment } = useLicenceCollab(l.id);
  const confirm = useConfirm();
  const [editing, setEditing] = useState(false);
  const [body, setBody] = useState(c.body);
  const who = c.author?.displayName ?? "Someone who left";
  const save = () => {
    if (!body.trim()) return;
    editComment.mutate({ commentId: c.id, body }, { onSuccess: () => setEditing(false) });
  };
  return (
    <li className="flex gap-2.5 text-sm">
      <UserAvatar user={c.author ?? { displayName: who }} size={24} decorative className="mt-0.5" />
      <div className="min-w-0 flex-1">
        <p className="flex flex-wrap items-center gap-x-2 text-xs text-muted">
          <span className="text-sm font-medium text-ink">{who}</span>
          <span title={formatDateTime(c.createdAt)}>{relativeTime(c.createdAt)}</span>
          {c.editedAt && <span title={formatDateTime(c.editedAt)}>edited</span>}
          <span className="ml-auto flex gap-0.5">
            {c.canEdit && !editing && (
              <IconButton
                label={`Edit ${who}'s comment`}
                size="sm"
                onClick={() => {
                  setBody(c.body);
                  setEditing(true);
                }}
              >
                <Pencil className="size-3.5" />
              </IconButton>
            )}
            {c.canDelete && (
              <IconButton
                label={`Delete ${who}'s comment`}
                size="sm"
                disabled={deleteComment.isPending}
                onClick={async () => {
                  if (await confirm({ title: "Delete this comment?", body: "This cannot be undone.", confirmLabel: "Delete", danger: true })) deleteComment.mutate(c.id);
                }}
              >
                <Trash2 className="size-3.5" />
              </IconButton>
            )}
          </span>
        </p>
        {editing ? (
          <div className="mt-1 flex flex-col gap-2">
            <MarkdownEditor label="Edit comment" value={body} onChange={setBody} onSubmit={save} autoFocus minHeight={64} />
            {editComment.error && <ErrorBox error={editComment.error} />}
            <div className="flex gap-2">
              <Button size="sm" variant="primary" disabled={!body.trim()} loading={editComment.isPending} onClick={save}>
                Save
              </Button>
              <Button size="sm" onClick={() => setEditing(false)}>
                Cancel
              </Button>
            </div>
          </div>
        ) : (
          <Markdown className="mt-0.5 text-sm">{c.body}</Markdown>
        )}
        {deleteComment.error && <ErrorBox className="mt-1" error={deleteComment.error} />}
      </div>
    </li>
  );
}

/** History is what happened to a licence, newest first; it loads when opened. */
export function History({ licence: l }: { licence: Licence }) {
  const [open, setOpen] = useState(false);
  const { data: entries, isLoading, error } = useQuery({ ...licenceHistoryQuery(l.id), enabled: open });
  return (
    <section aria-label="History">
      <div className="flex items-center justify-between gap-2">
        <h3 className={heading}>History</h3>
        <Button size="sm" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
          {open ? "Hide history" : "Show history"}
        </Button>
      </div>
      {open && (
        <div className="mt-2">
          {isLoading && <Spinner />}
          {error && <ErrorBox error={error} />}
          {entries && entries.length === 0 && <p className="text-sm text-muted">Nothing recorded yet.</p>}
          {entries && entries.length > 0 && (
            <ol className="flex flex-col gap-2.5 border-l border-line pl-4">
              {entries.map((e) => (
                <li key={e.id} className="text-sm">
                  <p>
                    <span className="font-medium">{e.actor?.displayName ?? (e.actorType === "system" ? "Workflow" : "Someone who left")}</span> {historyText(e)}{" "}
                    <span className="text-xs text-muted" title={formatDateTime(e.createdAt)}>
                      {relativeTime(e.createdAt)}
                      {e.actorType === "token" ? " · with an access token" : ""}
                    </span>
                  </p>
                  {e.changes.length > 0 && (
                    <ul className="mt-0.5 text-xs text-muted">
                      {e.changes.map((c) => (
                        <li key={c.field}>{changeText(c)}</li>
                      ))}
                    </ul>
                  )}
                </li>
              ))}
            </ol>
          )}
        </div>
      )}
    </section>
  );
}
