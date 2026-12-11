import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Hash, Unplug } from "lucide-react";
import { api, unwrap, type Schemas } from "@/api/client";
import { Badge, Button, EmptyState, PageHeader, PageSpinner, table, useConfirm, useToast } from "@/components/ui";
import { ErrorBox } from "@/components/ErrorBox";
import { Callout, CopyButton, CopyField, SettingsSection, When } from "@/features/settings/common";

type Workspace = Schemas["SlackWorkspace"];

/** The outcome of "Add to Slack", which comes back in the address (?connected=Acme or ?error=…). */
function useInstallOutcome() {
  const [outcome] = useState(() => {
    const q = new URLSearchParams(window.location.search);
    return { connected: q.get("connected"), error: q.get("error") };
  });
  useEffect(() => {
    // Shown once: a reload or a shared link should not repeat it.
    if (outcome.connected || outcome.error) window.history.replaceState(window.history.state, "", window.location.pathname);
  }, [outcome]);
  return outcome;
}

export function SlackAdmin() {
  const qc = useQueryClient();
  const toast = useToast();
  const confirm = useConfirm();
  const outcome = useInstallOutcome();
  const q = useQuery({ queryKey: ["admin-slack"], queryFn: () => unwrap(api.GET("/admin/slack")) });
  const disconnect = useMutation({
    mutationFn: (w: Workspace) => unwrap(api.DELETE("/admin/slack/workspaces/{workspaceId}", { params: { path: { workspaceId: w.id } } })),
    onSuccess: (_, w) => {
      qc.invalidateQueries({ queryKey: ["admin-slack"] });
      toast.success(`Disconnected ${w.name}`);
    },
    onError: toast.error,
  });
  if (q.isLoading) return <PageSpinner />;
  if (q.error || !q.data) return <ErrorBox error={q.error ?? new Error("Not available")} />;
  const s = q.data;
  const ask = async (w: Workspace) => {
    const used = w.channelCount > 0;
    const ok = await confirm({
      title: w.connected ? `Disconnect ${w.name}?` : `Forget ${w.name}?`,
      body: used
        ? `${w.channelCount} project channel${w.channelCount === 1 ? " posts" : "s post"} through this workspace and will stop until it is connected again. Link previews, creating issues from Slack and direct messages stop too.`
        : "Link previews, creating issues from Slack and direct messages stop for this workspace. To remove the app itself, do that in Slack.",
      confirmLabel: w.connected ? "Disconnect" : "Forget",
      danger: true,
    });
    if (ok) disconnect.mutate(w);
  };
  return (
    <div className="flex flex-col gap-5">
      <PageHeader title="Slack" subtitle="The Slack app posts to channels, previews issue links, creates issues from Slack and sends people their notifications as direct messages." />
      {outcome.connected && (
        <Callout title={`${outcome.connected} is connected`}>
          Project admins can now pick its channels under Project settings → Chat, and people can use <code>/wfm create</code> in Slack.
        </Callout>
      )}
      {outcome.error && (
        <Callout tone="warning" title="The Slack app was not added">
          {outcome.error}
        </Callout>
      )}
      <SettingsSection
        title="Workspaces"
        description="Slack workspaces the app is installed in."
        actions={
          s.configured && (
            // A plain link: the browser leaves for Slack's consent page and comes back here.
            <a href={s.installUrl} className="inline-flex h-7 shrink-0 items-center gap-1.5 rounded-md bg-accent px-2.5 text-[13px] font-medium whitespace-nowrap text-accent-ink shadow-sm hover:bg-accent-hover focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-accent">
              <Hash className="size-3.5" aria-hidden />
              Add to Slack
            </a>
          )
        }
      >
        {s.workspaces.length === 0 ? (
          <EmptyState
            icon={<Hash className="size-8" />}
            title="No workspace connected"
            body={s.configured ? "Choose Add to Slack and approve the app in your workspace." : "Set up the Slack app below first."}
          />
        ) : (
          <div className="overflow-x-auto px-1 pt-1">
            <table className={table}>
              <thead>
                <tr>
                  <th scope="col">Workspace</th>
                  <th scope="col">Status</th>
                  <th scope="col">Project channels</th>
                  <th scope="col">Added</th>
                  <th scope="col">
                    <span className="sr-only">Actions</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {s.workspaces.map((w) => (
                  <tr key={w.id}>
                    <td>
                      <p className="font-medium">{w.name}</p>
                      <p className="font-mono text-xs text-muted">{w.domain ? `${w.domain}.slack.com` : w.teamId}</p>
                    </td>
                    <td>{w.connected ? <Badge tone="success">Connected</Badge> : <Badge tone="warning">Disconnected</Badge>}</td>
                    <td>{w.channelCount}</td>
                    <td className="text-[13px] text-muted">
                      <When iso={w.installedAt} />
                      {w.installedBy && <> by {w.installedBy}</>}
                    </td>
                    <td className="text-right">
                      <Button size="sm" variant="ghost" icon={<Unplug className="size-3.5" />} aria-label={`${w.connected ? "Disconnect" : "Forget"} ${w.name}`} onClick={() => ask(w)}>
                        {w.connected ? "Disconnect" : "Forget"}
                      </Button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        {s.workspaces.some((w) => !w.connected) && s.configured && (
          <p className="border-t border-line px-4 py-3 text-[13px] text-muted">A disconnected workspace was removed in Slack or disconnected here. Choose Add to Slack to connect it again; its project channels then resume.</p>
        )}
      </SettingsSection>

      <SettingsSection
        title="Set up the Slack app"
        description={s.configured ? "Configured with environment variables on the server." : "Create the app in Slack once, then give this server its credentials."}
        actions={s.configured ? <Badge tone="success">Configured</Badge> : <Badge tone="warning">Not configured</Badge>}
      >
        <ol className="flex list-decimal flex-col gap-4 py-4 pr-4 pl-9 text-sm">
          <li>
            <p>
              At <span className="font-medium">api.slack.com/apps</span> choose <span className="font-medium">Create New App → From a manifest</span>, pick your workspace and paste this manifest. It has this server&rsquo;s
              addresses filled in.
            </p>
            <div className="relative mt-2">
              {/* Focusable, so the keyboard can scroll it. */}
              <pre tabIndex={0} role="region" aria-label="Slack app manifest" className="max-h-64 overflow-auto rounded-md border border-line bg-surface-2 px-3 py-2.5 font-mono text-[12px] leading-relaxed">
                {s.manifest}
              </pre>
              <CopyButton value={s.manifest} label="Copy manifest" className="absolute top-2 right-2" />
            </div>
          </li>
          <li>
            <p>
              From the app&rsquo;s <span className="font-medium">Basic Information</span> page, set these on the server and restart:
            </p>
            <ul className="mt-1.5 flex flex-col gap-1 text-[13px]">
              <li>
                <code>WFM_SLACK_CLIENT_ID</code> <span className="text-muted">— Client ID</span>
              </li>
              <li>
                <code>WFM_SLACK_CLIENT_SECRET</code> <span className="text-muted">— Client Secret</span>
              </li>
              <li>
                <code>WFM_SLACK_SIGNING_SECRET</code> <span className="text-muted">— Signing Secret</span>
              </li>
            </ul>
          </li>
          <li>
            <p>Come back here and choose <span className="font-medium">Add to Slack</span>.</p>
          </li>
        </ol>
        <dl className="grid gap-x-6 gap-y-3 border-t border-line p-4 text-sm sm:grid-cols-[12rem_1fr]">
          <dt className="text-muted">Redirect URL</dt>
          <dd className="min-w-0">
            <CopyField value={s.redirectUrl} />
          </dd>
          <dt className="text-muted">Slash command</dt>
          <dd className="min-w-0">
            <CopyField value={s.commandUrl} />
          </dd>
          <dt className="text-muted">Event subscriptions</dt>
          <dd className="min-w-0">
            <CopyField value={s.eventsUrl} />
          </dd>
          <dt className="text-muted">Interactivity</dt>
          <dd className="min-w-0">
            <CopyField value={s.interactivityUrl} />
          </dd>
        </dl>
        <p className="border-t border-line px-4 py-3 text-[13px] text-muted">
          The manifest already contains these addresses; they are listed for checking an existing app. Slack calls the last three on WFM_HOOKS_PUBLIC_URL, so they must be reachable from the internet.
        </p>
      </SettingsSection>

      <SettingsSection title="What people can do" description="Once a workspace is connected.">
        <ul className="flex flex-col gap-1.5 p-4 text-sm">
          <li>
            <span className="font-medium">Channels</span> <span className="text-muted">— project admins pick a channel by name under Project settings → Chat; no webhook URLs.</span>
          </li>
          <li>
            <span className="font-medium">Create issues</span> <span className="text-muted">— <code>/wfm create</code>, or the Create issue shortcut on any message.</span>
          </li>
          <li>
            <span className="font-medium">Link previews</span> <span className="text-muted">— issue links show status, assignee, type and priority, for the projects the /wfm command may show.</span>
          </li>
          <li>
            <span className="font-medium">Direct messages</span> <span className="text-muted">— people choose which notifications they also get in Slack in their profile.</span>
          </li>
          <li className="text-[13px] text-muted">People are matched by email address: a Slack member acts as the active Workflow account with the same address, with that account&rsquo;s permissions.</li>
        </ul>
      </SettingsSection>
    </div>
  );
}
