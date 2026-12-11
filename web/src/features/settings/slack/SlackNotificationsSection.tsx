import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, unwrap, type Schemas } from "@/api/client";
import { useToast } from "@/components/ui";
import { SettingsSection, Switch } from "@/features/settings/common";

type Settings = Schemas["SlackNotificationSettings"];

const key = ["slack-notifications"];

/** SlackNotificationsSection lets people choose which notifications they also get as direct messages in Slack. Hidden until a workspace is connected. */
export function SlackNotificationsSection() {
  const qc = useQueryClient();
  const toast = useToast();
  const q = useQuery({ queryKey: key, queryFn: () => unwrap(api.GET("/me/slack-notifications")) });
  const save = useMutation({
    mutationFn: (p: { kind: string; enabled: boolean }) => unwrap(api.PATCH("/me/slack-notifications", { body: { preferences: [p] } })),
    // One at a time, so responses cannot arrive out of order.
    scope: { id: "slack-notifications" },
    // Show the change at once; the saved settings replace it, or it is taken back on failure.
    onMutate: async (p) => {
      await qc.cancelQueries({ queryKey: key });
      const before = qc.getQueryData<Settings>(key);
      if (before) qc.setQueryData<Settings>(key, { ...before, preferences: before.preferences.map((x) => (x.kind === p.kind ? { ...x, enabled: p.enabled } : x)) });
      return { before };
    },
    onSuccess: (data) => qc.setQueryData(key, data),
    onError: (err, _p, ctx) => {
      if (ctx?.before) qc.setQueryData(key, ctx.before);
      toast.error(err);
    },
  });
  const s = q.data;
  if (!s?.available) return null;
  return (
    <SettingsSection title="Slack notifications" description="Also sent to you as direct messages from the Workflow app in Slack, if your Slack account has the same email address.">
      <ul className="divide-y divide-line">
        {s.preferences.map((p) => (
          <li key={p.kind} className="flex items-center justify-between gap-4 px-4 py-2.5">
            <div className="min-w-0">
              <p className="text-sm font-medium">{p.label}</p>
              <p className="text-[13px] text-muted">{p.description}</p>
            </div>
            <Switch label={`${p.label} in Slack`} hideLabel checked={p.enabled} onChange={(enabled) => save.mutate({ kind: p.kind, enabled })} />
          </li>
        ))}
      </ul>
      <p className="border-t border-line px-4 py-3 text-[13px] text-muted">You are never messaged about your own changes or about projects you can no longer see.</p>
    </SettingsSection>
  );
}
