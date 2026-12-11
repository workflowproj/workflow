import { useState } from "react";
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Lock, Search } from "lucide-react";
import { api, ApiError, unwrap, type Schemas } from "@/api/client";
import { Button, Checkbox, Field, Input, Modal, useToast } from "@/components/ui";
import { ErrorBox } from "@/components/ErrorBox";
import { JqlEditor, type JqlError } from "@/features/search/JqlEditor";
import { cn } from "@/lib/cn";
import { Callout, useDebounced } from "../common";
import { EVENT_GROUPS, PROVIDERS, providerOf, slackChannelsQuery, type ChatChannel, type ChatEvent, type ChatProvider, type SlackChannelChoice } from "./meta";

/** ChannelDialog adds a Slack / Mattermost channel or edits one (the webhook URL is write-only). Slack channels can also be picked by name when the Slack app is connected. */
export function ChannelDialog({ projectKey, channel, onClose }: { projectKey: string; channel?: ChatChannel; onClose: () => void }) {
  const qc = useQueryClient();
  const toast = useToast();
  const editing = !!channel;
  const [provider, setProvider] = useState<ChatProvider>(channel?.provider ?? "slack");
  const [name, setName] = useState(channel?.name ?? "");
  const [url, setUrl] = useState("");
  const [events, setEvents] = useState<ChatEvent[]>(channel?.events ?? ["issue.created", "issue.transitioned", "pr.merged", "release.released"]);
  const [jql, setJql] = useState(channel?.jql ?? "");
  const [active, setActive] = useState(channel?.active ?? true);
  const everything = events.includes("*");
  const p = providerOf(provider);
  // Slack channels are reached by the Slack app when a workspace is connected, or by a webhook.
  const slack = useQuery({ ...slackChannelsQuery(projectKey, ""), enabled: provider === "slack" && (!editing || channel.delivery === "slack_app") });
  const appConnected = (slack.data?.workspaces.length ?? 0) > 0;
  const [method, setMethod] = useState<"slack_app" | "webhook" | null>(channel?.delivery ?? null);
  const byApp = provider === "slack" && (method ?? (appConnected ? "slack_app" : "webhook")) === "slack_app";
  const [picked, setPicked] = useState<SlackChannelChoice | null>(null);
  const pick = (c: SlackChannelChoice) => {
    // The name follows the channel until someone types their own.
    if (!name.trim() || name === (picked ? `#${picked.name}` : "")) setName(`#${c.name}`);
    setPicked(c);
  };

  const save = useMutation({
    mutationFn: () => {
      if (channel) {
        const body: Schemas["ChatChannelPatch"] = { name: name.trim(), events, jql: jql.trim(), active };
        if (byApp && picked) body.slackChannelId = picked.id;
        if (!byApp && url.trim()) body.webhookUrl = url.trim();
        return unwrap(api.PATCH("/chat-channels/{channelId}", { params: { path: { channelId: channel.id } }, body }));
      }
      const target = byApp ? { slackWorkspaceId: picked?.workspaceId, slackChannelId: picked?.id } : { webhookUrl: url.trim() };
      return unwrap(api.POST("/projects/{projectKey}/chat-channels", { params: { path: { projectKey } }, body: { provider, name: name.trim(), ...target, events, jql: jql.trim(), active } }));
    },
    onSuccess: (c) => {
      qc.invalidateQueries({ queryKey: ["chat-channels", projectKey] });
      toast.success(editing ? `Saved ${c.name}` : `Added ${c.name}. Use “Send test” to check it.`);
      onClose();
    },
  });
  const err = save.error instanceof ApiError ? save.error : null;
  const fe = err ? err.fieldErrors() : {};
  // JQL problems come back as a 400 with a character position rather than a field error.
  const jqlError: JqlError | null =
    err && !Object.keys(fe).length && err.status === 400 && (err.problem.position !== undefined || err.code?.startsWith("jql"))
      ? { message: err.problem.detail ?? err.message, index: err.problem.position }
      : null;
  const toggle = (e: ChatEvent, on: boolean) => setEvents(on ? [...events.filter((x) => x !== "*"), e] : events.filter((x) => x !== e));

  return (
    <Modal
      open
      onClose={onClose}
      title={editing ? `Edit ${channel.name}` : "Add a chat channel"}
      size="lg"
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" type="submit" form="chat-form" loading={save.isPending} disabled={!name.trim() || (!editing && (byApp ? !picked : !url.trim())) || events.length === 0}>
            {editing ? "Save" : "Add channel"}
          </Button>
        </>
      }
    >
      <form
        id="chat-form"
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate();
        }}
      >
        <div role="radiogroup" aria-label="Chat app" className="grid grid-cols-2 gap-2">
          {PROVIDERS.map((x) => (
            <button
              key={x.id}
              type="button"
              role="radio"
              aria-checked={provider === x.id}
              disabled={editing && provider !== x.id}
              onClick={() => setProvider(x.id)}
              className={cn(
                "flex items-center gap-2.5 rounded-md border p-3 text-left disabled:opacity-40",
                provider === x.id ? "border-accent bg-accent-soft" : "border-line hover:border-line-strong",
              )}
            >
              <x.icon className={cn("size-5", provider === x.id ? "text-accent" : "text-muted")} />
              <span className="text-sm font-medium">{x.label}</span>
            </button>
          ))}
        </div>
        {!editing && provider === "slack" && appConnected && (
          <div role="radiogroup" aria-label="How to reach Slack" className="flex flex-wrap gap-x-5 gap-y-1.5 text-sm">
            {(
              [
                ["slack_app", "Slack app (pick a channel)"],
                ["webhook", "Incoming webhook URL"],
              ] as const
            ).map(([id, label]) => (
              <label key={id} className="inline-flex cursor-pointer items-center gap-2">
                <input type="radio" name="chat-delivery" className="size-4 accent-accent" checked={byApp === (id === "slack_app")} onChange={() => setMethod(id)} />
                {label}
              </label>
            ))}
          </div>
        )}
        {byApp && (
          <SlackChannelPicker
            projectKey={projectKey}
            picked={picked}
            onPick={pick}
            current={editing ? channel : undefined}
            error={fe.slackChannelId ?? fe.slackWorkspaceId}
          />
        )}
        {!editing && !byApp && (
          <div className="rounded-md border border-line bg-surface-2/60 px-3 py-2.5 text-[13px]">
            <p className="mb-1 font-medium">Get an incoming webhook URL from {p.label}</p>
            <ol className="list-decimal space-y-0.5 pl-5 text-muted">
              {p.steps.map((s) => (
                <li key={s}>{s}</li>
              ))}
            </ol>
          </div>
        )}
        <div className={cn("grid gap-4", !byApp && "sm:grid-cols-[13rem_1fr]")}>
          <Field label="Name" required error={fe.name} hint="How people recognise it">
            {(id) => <Input id={id} autoFocus={!byApp} value={name} maxLength={80} onChange={(e) => setName(e.target.value)} placeholder="#team-payments" invalid={!!fe.name} />}
          </Field>
          {!byApp && (
          <Field label="Webhook URL" required={!editing} error={fe.webhookUrl} hint={editing ? `Currently ${channel.urlHint}. Leave empty to keep it.` : "Stored encrypted and never shown again."}>
            {(id) => (
              <Input
                id={id}
                type="password"
                autoComplete="off"
                spellCheck={false}
                value={url}
                onChange={(e) => setUrl(e.target.value)}
                placeholder={editing ? "Unchanged" : p.urlExample}
                invalid={!!fe.webhookUrl}
                className="font-mono text-[13px]"
              />
            )}
          </Field>
          )}
        </div>
        {provider === "mattermost" && (
          <Callout tone="info" title="Self-hosted Mattermost on a private network?">
            Outbound calls to private addresses are blocked. An administrator can allow your Mattermost host with <code>WFM_OUTBOUND_ALLOWED_HOSTS=mattermost.corp.example</code>.
          </Callout>
        )}
        <fieldset>
          <legend className="mb-1.5 text-[13px] font-medium">Post when</legend>
          <Checkbox
            label={<span className="font-medium">Everything, including events added later</span>}
            checked={everything}
            onChange={(e) => setEvents(e.target.checked ? ["*"] : ["issue.created"])}
          />
          <div className="mt-2 grid gap-3 rounded-md border border-line p-3 sm:grid-cols-3">
            {EVENT_GROUPS.map((g) => (
              <div key={g.title}>
                <p className="mb-1.5 text-[11px] font-semibold tracking-wide text-faint uppercase">{g.title}</p>
                <div className="flex flex-col gap-1.5">
                  {g.events.map((e) => (
                    <Checkbox key={e.id} label={e.label} checked={everything || events.includes(e.id)} disabled={everything} onChange={(ev) => toggle(e.id, ev.target.checked)} />
                  ))}
                </div>
              </div>
            ))}
          </div>
          {fe.events && <p className="mt-1 text-xs text-danger">{fe.events}</p>}
        </fieldset>
        <div>
          <p className="mb-1 text-[13px] font-medium">Only issues matching (optional)</p>
          <JqlEditor value={jql} onChange={setJql} onRun={() => {}} error={jqlError} projectKey={projectKey} placeholder="type = Bug AND priority in (Highest, High)" />
          <p className="mt-1 text-xs text-muted">Filters issue events (not sprints and releases), e.g. for an on-call channel. currentUser() matches nobody here.</p>
        </div>
        <Checkbox label="Active (post messages)" checked={active} onChange={(e) => setActive(e.target.checked)} />
        {err && Object.keys(fe).length === 0 && !jqlError && <ErrorBox error={err} />}
      </form>
    </Modal>
  );
}

/** SlackChannelPicker finds a channel of the connected workspaces by name. */
function SlackChannelPicker({
  projectKey,
  picked,
  onPick,
  current,
  error,
}: {
  projectKey: string;
  picked: SlackChannelChoice | null;
  onPick: (c: SlackChannelChoice) => void;
  current?: ChatChannel;
  error?: string;
}) {
  const [search, setSearch] = useState("");
  const query = useDebounced(search.trim(), 200);
  const q = useQuery({ ...slackChannelsQuery(projectKey, query), placeholderData: keepPreviousData });
  // When editing, only the channel's own workspace can be chosen: a channel stays in its workspace.
  const channels = (q.data?.channels ?? []).filter((c) => !current || c.workspaceId === current.slackWorkspaceId);
  const several = (q.data?.workspaces.length ?? 0) > 1 && !current;
  return (
    <Field
      label="Slack channel"
      required={!current}
      error={error}
      hint={
        current
          ? `Posts to ${current.slackChannelId} in ${current.slackWorkspace ?? "Slack"}. Pick another channel to move it.`
          : "Public channels, and private ones the Workflow app was invited to (/invite @Workflow)."
      }
    >
      {(id) => (
        <div className="rounded-md border border-line">
          <div className="relative border-b border-line">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-faint" aria-hidden />
            <Input id={id} autoFocus={!current} value={search} onChange={(e) => setSearch(e.target.value)} placeholder="Search channels" className="border-0 pl-8 shadow-none" autoComplete="off" />
          </div>
          <div role="radiogroup" aria-label="Matching channels" className="max-h-44 overflow-y-auto p-1">
            {q.isLoading ? (
              <p className="px-2 py-3 text-[13px] text-muted">Loading channels…</p>
            ) : q.data?.error ? (
              <p className="px-2 py-3 text-[13px] text-danger">{q.data.error}</p>
            ) : channels.length === 0 ? (
              <p className="px-2 py-3 text-[13px] text-muted">{query ? `No channel matches “${query}”.` : "No channels found."}</p>
            ) : (
              channels.map((c) => {
                const on = picked?.id === c.id && picked.workspaceId === c.workspaceId;
                return (
                  <button
                    key={`${c.workspaceId}/${c.id}`}
                    type="button"
                    role="radio"
                    aria-checked={on}
                    onClick={() => onPick(c)}
                    className={cn("flex w-full items-center gap-2 rounded px-2 py-1.5 text-left text-sm", on ? "bg-accent-soft font-medium text-accent" : "hover:bg-surface-2")}
                  >
                    {c.private ? <Lock className="size-3.5 shrink-0 text-faint" aria-label="Private channel" /> : <span className="w-3.5 shrink-0 text-center text-faint" aria-hidden>
                        #
                      </span>}
                    <span className="min-w-0 flex-1 truncate">{c.name}</span>
                    {several && <span className="shrink-0 text-xs font-normal text-muted">{c.workspace}</span>}
                  </button>
                );
              })
            )}
          </div>
        </div>
      )}
    </Field>
  );
}
