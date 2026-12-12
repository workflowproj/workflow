import { useState } from "react";
import { getRouteApi, Link } from "@tanstack/react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowDown, ArrowUp, ListFilter, Mail, Megaphone, Pencil, Plus, Trash2 } from "lucide-react";
import { api, ApiError, unwrap } from "@/api/client";
import { projectsQuery, providersQuery } from "@/api/queries";
import { Badge, Button, EmptyState, Field, IconButton, Input, Modal, PageHeader, PageSpinner, Select, table, Textarea, useConfirm, useToast } from "@/components/ui";
import { ErrorBox } from "@/components/ErrorBox";
import { Callout, CopyField, SettingsSection, Switch } from "@/features/settings/common";
import { deskEmailsQuery, queuesQuery, requestTypesQuery, serviceDeskQuery, type InboundEmail, type Queue, type ServiceDesk } from "@/features/servicedesk/api";
import { deskTerms, REQUESTER_TERMS } from "@/features/servicedesk/terms";
import { formatDateTime, relativeTime } from "@/lib/format";

// ---------------------------------------------------------------------------
// Help centre (portal) settings

const portalRoute = getRouteApi("/app/projects/$projectKey/settings/portal");

/** PortalSettings: the help centre's name and description, who may raise requests, and self sign-up. */
export function PortalSettings() {
  const { projectKey } = portalRoute.useParams();
  const desk = useQuery(serviceDeskQuery(projectKey));
  return (
    <div className="flex max-w-3xl flex-col gap-5">
      <PageHeader title="Help centre" subtitle={`What ${deskTerms(desk.data?.requesterTerm).many} see when they raise requests, and who may raise them.`} />
      {desk.error && <ErrorBox error={desk.error} />}
      {desk.isLoading ? (
        <PageSpinner />
      ) : (
        desk.data && (
          <>
            <PortalForm key={desk.data.projectKey} desk={desk.data} />
            <EmailSection key={`email-${desk.data.email.address ?? ""}`} desk={desk.data} />
            <WhatsNewSection desk={desk.data} />
          </>
        )
      )}
    </div>
  );
}

/**
 * WhatsNewSection chooses the software projects whose published release notes the help centre's
 * What's new page shows. Changes save at once.
 */
function WhatsNewSection({ desk }: { desk: ServiceDesk }) {
  const qc = useQueryClient();
  const toast = useToast();
  const { data: projects = [] } = useQuery(projectsQuery);
  const [adding, setAdding] = useState("");
  const chosen = desk.releaseNotesProjects;
  const candidates = projects.filter((p) => p.template !== "service" && !chosen.some((c) => c.key === p.key));
  const save = useMutation({
    mutationFn: (keys: string[]) => unwrap(api.PATCH("/projects/{projectKey}/service-desk", { params: { path: { projectKey: desk.projectKey } }, body: { releaseNotesProjectKeys: keys } })),
    onSuccess: (d) => {
      qc.setQueryData(["service-desk", desk.projectKey], d);
      qc.invalidateQueries({ queryKey: ["portal"] });
      setAdding("");
      toast.success("What's new saved");
    },
    onError: toast.error,
  });
  const keys = chosen.map((c) => c.key);
  return (
    <SettingsSection
      title="What's new"
      description={`${deskTerms(desk.requesterTerm).Many} read the release notes that these projects publish on the help centre's What's new page: only the notes, never the issues.`}
    >
      {chosen.length === 0 ? (
        <p className="px-4 pt-4 text-sm text-muted">No projects yet. The What's new page appears once a chosen project publishes release notes.</p>
      ) : (
        <ul className="divide-y divide-line">
          {chosen.map((p) => (
            <li key={p.id} className="flex items-center gap-3 px-4 py-2.5 text-sm">
              <Megaphone aria-hidden className="size-4 text-faint" />
              <span className="min-w-0 flex-1">
                <Link to="/projects/$projectKey/releases" params={{ projectKey: p.key }} className="font-medium hover:text-accent hover:underline">
                  {p.name}
                </Link>{" "}
                <span className="font-mono text-xs text-muted">{p.key}</span>
              </span>
              <IconButton label={`Stop showing ${p.name}'s release notes`} size="sm" disabled={save.isPending} onClick={() => save.mutate(keys.filter((k) => k !== p.key))}>
                <Trash2 className="size-4" />
              </IconButton>
            </li>
          ))}
        </ul>
      )}
      <form
        className="flex flex-wrap items-end gap-2 border-t border-line p-4 first:border-t-0"
        onSubmit={(e) => {
          e.preventDefault();
          if (adding) save.mutate([...keys, adding]);
        }}
      >
        <Field label="Show release notes of" className="min-w-56 flex-1">
          {(id) => (
            <Select id={id} value={adding} onChange={(e) => setAdding(e.target.value)}>
              <option value="">Choose a project…</option>
              {candidates.map((p) => (
                <option key={p.id} value={p.key}>
                  {p.name} ({p.key})
                </option>
              ))}
            </Select>
          )}
        </Field>
        <Button type="submit" icon={<Plus className="size-4" />} disabled={!adding} loading={save.isPending}>
          Add
        </Button>
      </form>
    </SettingsSection>
  );
}

/**
 * EmailSection sets the desk's email address: emails to it become requests, and replies to the
 * desk's emails are added to their requests. Mail reaches Workflow through a mail service that
 * posts it to the server's webhook (set up by the server's administrator).
 */
function EmailSection({ desk }: { desk: ServiceDesk }) {
  const qc = useQueryClient();
  const toast = useToast();
  const e = desk.email;
  const { data: types = [] } = useQuery(requestTypesQuery(desk.projectKey));
  const [address, setAddress] = useState(e.address ?? "");
  const [typeId, setTypeId] = useState(e.requestType?.id ?? "");
  const [senders, setSenders] = useState(e.senders);
  const save = useMutation({
    mutationFn: () =>
      unwrap(
        api.PATCH("/projects/{projectKey}/service-desk", {
          params: { path: { projectKey: desk.projectKey } },
          body: { emailAddress: address.trim(), emailRequestTypeId: typeId, emailSenders: senders },
        }),
      ),
    onSuccess: (d) => {
      qc.setQueryData(["service-desk", desk.projectKey], d);
      qc.invalidateQueries({ queryKey: ["service-desk-emails", desk.projectKey] });
      toast.success(d.email.address ? "Email settings saved" : "The desk no longer takes email");
    },
  });
  const errs = save.error instanceof ApiError ? save.error.fieldErrors() : {};
  const dirty = address.trim() !== (e.address ?? "") || typeId !== (e.requestType?.id ?? "") || senders !== e.senders;
  return (
    <SettingsSection
      title="Email"
      description={`Emails to the desk's address become requests, and ${deskTerms(desk.requesterTerm).many} can answer the desk's emails: their answers are added to the request as replies.`}
    >
      <form
        className="flex flex-col gap-4 p-4"
        onSubmit={(ev) => {
          ev.preventDefault();
          save.mutate();
        }}
      >
        {e.receiving ? (
          e.address && (
            <Callout title="Forward the address's mail to Workflow">
              {e.mailbox && (
                <p>
                  Workflow reads the mailbox <span className="font-medium text-ink">{e.mailbox}</span>: make mail for {e.address} reach it, as an alias or a forward.
                </p>
              )}
              {e.webhookUrl && (
                <>
                  <p className={e.mailbox ? "mt-1" : undefined}>
                    {e.mailbox ? "Or your" : "Your"} mail service posts each email for {e.address} to this server&apos;s email webhook. Your Workflow administrator has the details
                    (Deployment guide, &ldquo;Incoming email&rdquo;).
                  </p>
                  <div className="mt-2">
                    <CopyField value={e.webhookUrl} label="Copy webhook address" />
                  </div>
                </>
              )}
            </Callout>
          )
        ) : (
          <Callout tone="warning" title="This server doesn't receive email yet">
            You can save the settings now; nothing arrives until your Workflow administrator sets up incoming email: a mail service posting to the server&apos;s email webhook, or a mailbox
            Workflow reads.
          </Callout>
        )}
        <Field label="Email address" hint="Leave empty to stop taking email. The desk's emails come from Workflow's own address, with this one to reply to." error={errs.emailAddress}>
          {(id) => <Input id={id} type="email" value={address} maxLength={254} placeholder="help@example.com" onChange={(ev) => setAddress(ev.target.value)} />}
        </Field>
        <Field
          label="New requests by email"
          hint="An email that doesn't answer one of the desk's emails raises a request of this type. Its form can only require a summary and a description."
          error={errs.emailRequestTypeId}
        >
          {(id) => (
            <Select id={id} value={typeId} onChange={(ev) => setTypeId(ev.target.value)}>
              <option value="">None: only take replies by email</option>
              {types.map((t) => (
                <option key={t.id} value={t.id}>
                  {t.name}
                </option>
              ))}
            </Select>
          )}
        </Field>
        <fieldset className="flex flex-col gap-2">
          <legend className="mb-1.5 text-[13px] font-medium">Who can raise requests by email</legend>
          {(
            [
              ["customers", `The desk's ${deskTerms(desk.requesterTerm).many}`, "Email from anyone else is turned away (and listed below)."],
              ["anyone", "Anyone", `An unknown sender gets a customer account and is added to the desk's ${deskTerms(desk.requesterTerm).many}. Addresses at your sign-in domains are still turned away.`],
            ] as const
          ).map(([v, label, hint]) => (
            <label key={v} className="flex cursor-pointer items-start gap-2.5 rounded-md border border-line px-3 py-2.5 has-checked:border-accent has-checked:bg-accent-soft/40">
              <input type="radio" name="email-senders" value={v} checked={senders === v} onChange={() => setSenders(v)} className="mt-1 accent-accent" />
              <span>
                <span className="block text-sm font-medium">{label}</span>
                <span className="block text-[13px] text-muted">{hint}</span>
              </span>
            </label>
          ))}
        </fieldset>
        {save.error && !Object.keys(errs).length ? <ErrorBox error={save.error} /> : null}
        <div>
          <Button type="submit" variant="primary" loading={save.isPending} disabled={!dirty}>
            Save email settings
          </Button>
        </div>
      </form>
      {e.address && <RecentEmails projectKey={desk.projectKey} />}
    </SettingsSection>
  );
}

const emailStatus: Record<InboundEmail["status"], { label: string; tone: "neutral" | "success" | "warning" | "danger" }> = {
  pending: { label: "Waiting", tone: "neutral" },
  processed: { label: "Added", tone: "success" },
  ignored: { label: "Ignored", tone: "warning" },
  rejected: { label: "Turned away", tone: "danger" },
};

/** RecentEmails lists the last emails to the desk and what became of each. */
function RecentEmails({ projectKey }: { projectKey: string }) {
  const q = useQuery(deskEmailsQuery(projectKey));
  const list = q.data ?? [];
  return (
    <div className="border-t border-line">
      <h3 className="px-4 pt-3 text-[13px] font-semibold">Recent emails</h3>
      {q.error && <ErrorBox error={q.error} className="m-4" />}
      {list.length === 0 ? (
        <p className="flex items-center gap-2 px-4 pt-1 pb-4 text-[13px] text-muted">
          <Mail aria-hidden className="size-4 text-faint" /> No emails yet.
        </p>
      ) : (
        <div className="overflow-x-auto">
          <table className={table}>
            <caption className="sr-only">The last 50 emails to the desk</caption>
            <thead>
              <tr>
                <th scope="col">Received</th>
                <th scope="col">From</th>
                <th scope="col">Subject</th>
                <th scope="col">Result</th>
              </tr>
            </thead>
            <tbody>
              {list.map((m) => (
                <tr key={m.id}>
                  <td className="whitespace-nowrap text-muted" title={formatDateTime(m.receivedAt)}>
                    {relativeTime(m.receivedAt)}
                  </td>
                  <td className="max-w-48 truncate" title={m.from}>
                    {m.from || <span className="text-muted">Unknown</span>}
                  </td>
                  <td className="max-w-64 truncate" title={m.subject}>
                    {m.subject || <span className="text-muted">No subject</span>}
                  </td>
                  <td className="text-[13px]">
                    <Badge tone={emailStatus[m.status].tone}>{emailStatus[m.status].label}</Badge>{" "}
                    {m.status === "processed" && m.issueKey ? (
                      <>
                        {m.outcome === "reply" ? "Reply on " : "Request "}
                        <Link to="/browse/$issueKey" params={{ issueKey: m.issueKey }} className="font-medium text-accent hover:underline">
                          {m.issueKey}
                        </Link>
                      </>
                    ) : (
                      m.reason && <span className="text-muted">{m.reason}</span>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}

function PortalForm({ desk }: { desk: ServiceDesk }) {
  const qc = useQueryClient();
  const toast = useToast();
  const [name, setName] = useState(desk.portalName);
  const [description, setDescription] = useState(desk.portalDescription);
  const [heading, setHeading] = useState(desk.portalHeading);
  const [access, setAccess] = useState(desk.portalAccess);
  const [selfSignup, setSelfSignup] = useState(desk.selfSignup);
  const [term, setTerm] = useState(desk.requesterTerm);
  const t = deskTerms(term);
  const save = useMutation({
    mutationFn: () =>
      unwrap(
        api.PATCH("/projects/{projectKey}/service-desk", {
          params: { path: { projectKey: desk.projectKey } },
          body: { portalName: name.trim(), portalHeading: heading.trim(), portalDescription: description.trim(), portalAccess: access, selfSignup, requesterTerm: term },
        }),
      ),
    onSuccess: (d) => {
      qc.setQueryData(["service-desk", desk.projectKey], d);
      qc.invalidateQueries({ queryKey: ["portal"] });
      toast.success("Help centre saved");
    },
  });
  const errs = save.error instanceof ApiError ? save.error.fieldErrors() : {};
  const dirty = name !== desk.portalName || heading !== desk.portalHeading || description !== desk.portalDescription || access !== desk.portalAccess || selfSignup !== desk.selfSignup || term !== desk.requesterTerm;
  const signupUrl = new URL(`/portal/signup/${desk.projectKey}`, desk.portalUrl).toString();
  const emailDelivery = useQuery(providersQuery).data?.emailDelivery;
  return (
    <>
      {desk.openProject && (
        <Callout tone="warning" title="This project is open to the whole organisation">
          Every organisation member can work here as an agent and read internal notes. To keep requests between the people you support and your team, make the project private in{" "}
          <Link to="/projects/$projectKey/settings" params={{ projectKey: desk.projectKey }} className="font-medium text-accent hover:underline">
            General settings
          </Link>
          .
        </Callout>
      )}
      <SettingsSection title="Address" description="Share this link with the people you support.">
        <div className="p-4">
          <CopyField value={desk.portalUrl} label="Copy link" />
        </div>
      </SettingsSection>
      <form
        className="flex flex-col gap-5"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate();
        }}
      >
        <SettingsSection title="Details">
          <div className="flex flex-col gap-4 p-4">
            <Field label="Name" required error={errs.portalName}>
              {(id) => <Input id={id} value={name} maxLength={100} onChange={(e) => setName(e.target.value)} required />}
            </Field>
            <Field
              label="Banner heading"
              hint="A welcome across the top of this desk's help centre page, in the project's colour with its logo (Project settings → General → Appearance). Leave empty to show the name."
              error={errs.portalHeading}
            >
              {(id) => <Input id={id} value={heading} maxLength={120} placeholder="How can the People team help?" onChange={(e) => setHeading(e.target.value)} />}
            </Field>
            <Field label="Description" hint="Shown under the name on the help centre's front page." error={errs.portalDescription}>
              {(id) => <Textarea id={id} rows={3} value={description} maxLength={2000} onChange={(e) => setDescription(e.target.value)} />}
            </Field>
            <Field
              label="The people you support are called"
              hint={`${REQUESTER_TERMS.find((r) => r.value === term)?.hint} Wording only, in this project's screens for the team: "Reply to ${t.one}", the ${t.Many} page. It changes no access.`}
              error={errs.requesterTerm}
            >
              {(id) => (
                <Select id={id} value={term} onChange={(e) => setTerm(e.target.value as typeof term)} className="max-w-56">
                  {REQUESTER_TERMS.map((r) => (
                    <option key={r.value} value={r.value}>
                      {r.label}
                    </option>
                  ))}
                </Select>
              )}
            </Field>
          </div>
        </SettingsSection>
        <SettingsSection title="Who can raise requests">
          <div className="flex flex-col gap-4 p-4">
            <fieldset className="flex flex-col gap-2">
              <legend className="sr-only">Who can raise requests</legend>
              {(
                [
                  ["customers", `${t.Many} on the list`, `The people on the ${t.Many} page, plus the project's own members.`],
                  ["organisation", `${t.Many} and everyone in the organisation`, `Organisation members (not guests) can raise requests without being added as ${t.many}.`],
                ] as const
              ).map(([v, label, hint]) => (
                <label
                  key={v}
                  className="flex cursor-pointer items-start gap-2.5 rounded-md border border-line px-3 py-2.5 has-checked:border-accent has-checked:bg-accent-soft/40"
                >
                  <input type="radio" name="portal-access" value={v} checked={access === v} onChange={() => setAccess(v)} className="mt-1 accent-accent" />
                  <span>
                    <span className="block text-sm font-medium">{label}</span>
                    <span className="block text-[13px] text-muted">{hint}</span>
                  </span>
                </label>
              ))}
            </fieldset>
            <div className="flex flex-col gap-1.5 border-t border-line pt-4">
              <Switch checked={selfSignup} onChange={setSelfSignup} label={`Let people sign up as ${t.many}`} />
              <p className="text-[13px] text-muted">
                Anyone with the sign-up link can create a customer account after confirming their email address. Needs password sign-in (local accounts) to be enabled.
              </p>
              {selfSignup && emailDelivery === false && (
                <Callout tone="warning" title="Sign-up needs email">
                  Signing up emails a link to choose a password, and this server doesn't send email (WFM_SMTP_HOST isn't set). The sign-up page says so and asks people for an invitation instead.
                </Callout>
              )}
              {desk.selfSignup && <CopyField value={signupUrl} label="Copy sign-up link" />}
            </div>
          </div>
        </SettingsSection>
        {save.error && !Object.keys(errs).length ? <ErrorBox error={save.error} /> : null}
        <div>
          <Button type="submit" variant="primary" loading={save.isPending} disabled={!dirty || !name.trim()}>
            Save changes
          </Button>
        </div>
      </form>
    </>
  );
}

// ---------------------------------------------------------------------------
// Queues

const queuesRoute = getRouteApi("/app/projects/$projectKey/settings/queues");

/** QueuesSettings: a desk's queues, their order and their JQL. */
export function QueuesSettings() {
  const { projectKey } = queuesRoute.useParams();
  const queues = useQuery(queuesQuery(projectKey));
  const qc = useQueryClient();
  const toast = useToast();
  const confirm = useConfirm();
  const [editing, setEditing] = useState<Queue | "new" | null>(null);
  const list = queues.data ?? [];
  const invalidate = () => qc.invalidateQueries({ queryKey: ["queues", projectKey] });
  const move = useMutation({
    mutationFn: async ({ from, to }: { from: number; to: number }) => {
      const next = [...list];
      const [q] = next.splice(from, 1);
      next.splice(to, 0, q);
      // Renumber and save the queues whose position changed.
      await Promise.all(
        next.map((x, i) =>
          x.position === (i + 1) * 10
            ? null
            : unwrap(api.PATCH("/queues/{queueId}", { params: { path: { queueId: x.id } }, body: { name: x.name, jql: x.jql, position: (i + 1) * 10 } })),
        ),
      );
    },
    onSettled: invalidate,
    onError: toast.error,
  });
  const remove = useMutation({
    mutationFn: (q: Queue) => unwrap(api.DELETE("/queues/{queueId}", { params: { path: { queueId: q.id } } })),
    onSuccess: (_, q) => {
      invalidate();
      toast.success(`${q.name} deleted`);
    },
    onError: toast.error,
  });
  return (
    <div className="flex max-w-4xl flex-col gap-5">
      <PageHeader
        title="Queues"
        subtitle="Saved searches of this project's requests that agents work through, in this order."
        actions={
          <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEditing("new")}>
            New queue
          </Button>
        }
      />
      {queues.error && <ErrorBox error={queues.error} />}
      {queues.isLoading ? (
        <PageSpinner />
      ) : list.length === 0 ? (
        <div className="rounded-lg border border-line bg-surface">
          <EmptyState
            icon={<ListFilter className="size-8" />}
            title="No queues"
            body="Add a queue for each kind of work, e.g. unassigned requests or those about to miss their SLA."
          />
        </div>
      ) : (
        <ol className="flex flex-col divide-y divide-line rounded-lg border border-line bg-surface">
          {list.map((q, i) => (
            <li key={q.id} className="flex items-center gap-3 px-4 py-3">
              <div className="min-w-0 flex-1">
                <p className="flex items-baseline gap-2 text-sm font-medium">
                  {q.name}
                  <span className="text-xs font-normal text-muted">
                    {q.count} request{q.count === 1 ? "" : "s"}
                  </span>
                </p>
                <code className="mt-0.5 block truncate font-mono text-xs text-muted" title={q.jql}>
                  {q.jql}
                </code>
              </div>
              <div className="flex shrink-0 items-center">
                <IconButton size="sm" label={`Move ${q.name} up`} disabled={i === 0 || move.isPending} onClick={() => move.mutate({ from: i, to: i - 1 })}>
                  <ArrowUp className="size-4" />
                </IconButton>
                <IconButton size="sm" label={`Move ${q.name} down`} disabled={i === list.length - 1 || move.isPending} onClick={() => move.mutate({ from: i, to: i + 1 })}>
                  <ArrowDown className="size-4" />
                </IconButton>
                <IconButton size="sm" label={`Edit ${q.name}`} onClick={() => setEditing(q)}>
                  <Pencil className="size-4" />
                </IconButton>
                <IconButton
                  size="sm"
                  label={`Delete ${q.name}`}
                  onClick={async () => {
                    if (
                      await confirm({
                        title: `Delete ${q.name}?`,
                        body: "The queue goes away for every agent; its requests are not changed.",
                        confirmLabel: "Delete",
                        danger: true,
                      })
                    )
                      remove.mutate(q);
                  }}
                >
                  <Trash2 className="size-4" />
                </IconButton>
              </div>
            </li>
          ))}
        </ol>
      )}
      <QueueDialog
        projectKey={projectKey}
        queue={editing === "new" ? null : editing}
        open={editing !== null}
        nextPosition={(list.at(-1)?.position ?? 0) + 10}
        onClose={() => setEditing(null)}
      />
    </div>
  );
}

function QueueDialog({ projectKey, queue, open, nextPosition, onClose }: { projectKey: string; queue: Queue | null; open: boolean; nextPosition: number; onClose: () => void }) {
  if (!open) return null;
  return <QueueForm key={queue?.id ?? "new"} projectKey={projectKey} queue={queue} nextPosition={nextPosition} onClose={onClose} />;
}

function QueueForm({ projectKey, queue, nextPosition, onClose }: { projectKey: string; queue: Queue | null; nextPosition: number; onClose: () => void }) {
  const qc = useQueryClient();
  const toast = useToast();
  const [name, setName] = useState(queue?.name ?? "");
  const [jql, setJql] = useState(queue?.jql ?? "resolution = Unresolved ORDER BY created ASC");
  const save = useMutation({
    mutationFn: () => {
      const body = { name: name.trim(), jql: jql.trim(), position: queue?.position ?? nextPosition };
      return queue
        ? unwrap(api.PATCH("/queues/{queueId}", { params: { path: { queueId: queue.id } }, body }))
        : unwrap(api.POST("/projects/{projectKey}/queues", { params: { path: { projectKey } }, body }));
    },
    onSuccess: (q) => {
      qc.invalidateQueries({ queryKey: ["queues", projectKey] });
      qc.invalidateQueries({ queryKey: ["queue", q.id] });
      toast.success(queue ? "Queue saved" : `${q.name} added`);
      onClose();
    },
  });
  const errs = save.error instanceof ApiError ? save.error.fieldErrors() : {};
  return (
    <Modal
      open
      onClose={onClose}
      size="lg"
      title={queue ? `Edit ${queue.name}` : "New queue"}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" type="submit" form="queue-form" loading={save.isPending} disabled={!name.trim()}>
            {queue ? "Save" : "Add queue"}
          </Button>
        </>
      }
    >
      <form
        id="queue-form"
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate();
        }}
      >
        <Field label="Name" required error={errs.name}>
          {(id) => <Input id={id} value={name} maxLength={80} onChange={(e) => setName(e.target.value)} autoFocus required />}
        </Field>
        <Field
          label="Query"
          error={errs.jql}
          hint={
            <>
              Searched within this project; leave out the project. For example <code className="font-mono">assignee is EMPTY AND resolution = Unresolved</code>,{" "}
              <code className="font-mono">"Time to resolution" &lt; remaining("1h")</code> or <code className="font-mono">approval = pending()</code>. ORDER BY{" "}
              <code className="font-mono">"Time to resolution"</code> puts the most urgent first.
            </>
          }
        >
          {(id) => <Textarea id={id} rows={4} value={jql} onChange={(e) => setJql(e.target.value)} className="font-mono text-[13px]" spellCheck={false} />}
        </Field>
        {save.error && !Object.keys(errs).length ? <ErrorBox error={save.error} /> : null}
      </form>
    </Modal>
  );
}
