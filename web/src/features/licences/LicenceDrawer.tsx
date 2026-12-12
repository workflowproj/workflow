import { useState, type FormEvent, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { ExternalLink, Eye, EyeOff, KeyRound, Pencil, Trash2, UserPlus, X } from "lucide-react";
import type { User } from "@/api/types";
import { Badge, Button, Drawer, IconButton, Input, PageSpinner, useConfirm, useToast } from "@/components/ui";
import { ErrorBox } from "@/components/ErrorBox";
import { Markdown } from "@/components/Markdown";
import { UserAvatar } from "@/components/UserAvatar";
import { UserPicker } from "@/components/UserPicker";
import { localDate } from "@/features/board/card-fields";
import { CopyField } from "@/features/settings/common";
import { licenceQuery, revealKey, useLicenceMutations, type Licence } from "./api";
import { Comments, Files, History } from "./LicenceActivity";
import { LicenceDialog } from "./LicenceDialog";
import { modelLabels, money, periodLabels, renewalNote } from "./model";
import { formatDay, StatusBadge } from "./bits";

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid grid-cols-[9rem_1fr] gap-3 py-1.5 text-sm">
      <dt className="text-muted">{label}</dt>
      <dd className="min-w-0 break-words">{children}</dd>
    </div>
  );
}

/** LicenceDrawer shows one licence: costs, seat holders, the contract and (for managers) its key. */
export function LicenceDrawer({ id, onClose }: { id: string; onClose: () => void }) {
  const { data: l, isLoading, error } = useQuery(licenceQuery(id));
  const { remove } = useLicenceMutations();
  const confirm = useConfirm();
  const toast = useToast();
  const [editing, setEditing] = useState(false);
  const today = localDate(new Date());
  const note = l ? renewalNote(l, today) : null;

  const del = async () => {
    if (!l) return;
    if (!(await confirm({ title: `Delete ${l.name}?`, body: "The licence, its seat holders, files, comments and its stored key are deleted. This cannot be undone.", confirmLabel: "Delete licence", danger: true }))) return;
    remove.mutate(l.id, {
      onSuccess: () => {
        toast.success(`${l.name} deleted`);
        onClose();
      },
    });
  };

  return (
    <Drawer open onClose={onClose} label={l ? `Licence ${l.name}` : "Licence"} width="max-w-2xl">
      {isLoading && <PageSpinner />}
      {error && (
        <div className="p-6">
          <ErrorBox error={error} />
          <Button className="mt-3" onClick={onClose}>
            Close
          </Button>
        </div>
      )}
      {l && (
        <div className="flex flex-col gap-5 p-6">
          <header className="flex items-start gap-3">
            <div className="min-w-0 flex-1">
              <p className="text-xs text-muted">
                <span className="font-mono">{l.projectKey}</span> · {l.vendor || "No vendor"}
              </p>
              <h2 className="mt-0.5 text-lg leading-tight font-semibold break-words">{l.name}</h2>
              <p className="mt-1.5 flex flex-wrap items-center gap-1.5">
                <StatusBadge status={l.status} />
                <Badge>{modelLabels[l.model]}</Badge>
                {note && <Badge tone={note.tone}>{note.text}</Badge>}
              </p>
            </div>
            {l.canManage && (
              <>
                <Button size="sm" icon={<Pencil className="size-3.5" />} onClick={() => setEditing(true)}>
                  Edit
                </Button>
                <IconButton label="Delete licence" size="sm" onClick={del}>
                  <Trash2 className="size-4" />
                </IconButton>
              </>
            )}
            <IconButton label="Close" size="sm" onClick={onClose}>
              <X className="size-4" />
            </IconButton>
          </header>
          {remove.error && <ErrorBox error={remove.error} />}

          <section aria-label="Cost">
            <h3 className="mb-1 text-xs font-semibold tracking-wide text-muted uppercase">Cost</h3>
            <dl className="divide-y divide-line">
              <Row label="Price">
                {money(l.cost, l.currency)} {l.costBasis === "per_seat" ? "per seat" : "in total"}
                {l.billingPeriod === "one_time" ? ", one-time" : ` per ${periodLabels[l.billingPeriod]}`}
              </Row>
              {l.billingPeriod === "one_time" ? (
                <Row label="One-time cost">{money(l.oneTimeCost, l.currency)}</Row>
              ) : (
                <Row label="Per year">
                  <span className="font-medium">{money(l.yearlyCost, l.currency)}</span> <span className="text-muted">({money(l.monthlyCost, l.currency)} a month)</span>
                </Row>
              )}
              {l.unusedSeats != null && l.unusedSeats > 0 && l.unusedYearlyCost > 0 && (
                <Row label="Unused seats">
                  {l.unusedSeats} of {l.seatsPurchased}, costing {money(l.unusedYearlyCost, l.currency)} a year
                </Row>
              )}
              {l.costCentre && <Row label="Cost centre">{l.costCentre}</Row>}
            </dl>
          </section>

          <section aria-label="Contract">
            <h3 className="mb-1 text-xs font-semibold tracking-wide text-muted uppercase">Contract</h3>
            <dl className="divide-y divide-line">
              <Row label="Owner">
                {l.owner ? (
                  <span className="inline-flex items-center gap-1.5">
                    <UserAvatar user={l.owner} size={20} decorative /> {l.owner.displayName}
                  </span>
                ) : (
                  <span className="text-muted">No owner: nobody is reminded of renewals</span>
                )}
              </Row>
              {(l.startDate || l.endDate) && (
                <Row label="Term">
                  {l.startDate ? formatDay(l.startDate) : "…"} – {l.endDate ? formatDay(l.endDate) : "open-ended"}
                </Row>
              )}
              <Row label="Renewal">
                {l.renewalDate ? (
                  <>
                    {formatDay(l.renewalDate)}
                    {l.autoRenew ? `, renews by itself${l.noticeBy ? `; give notice by ${formatDay(l.noticeBy)}` : ""}` : ", does not renew by itself"}
                  </>
                ) : (
                  <span className="text-muted">No renewal date</span>
                )}
              </Row>
              {l.reference && <Row label="PO / contract no.">{l.reference}</Row>}
              {l.contractUrl && (
                <Row label="Contract">
                  <a href={l.contractUrl} target="_blank" rel="noreferrer noopener" className="inline-flex items-center gap-1 text-accent hover:underline">
                    Open contract <ExternalLink aria-hidden className="size-3.5" />
                  </a>
                </Row>
              )}
            </dl>
          </section>

          {l.model !== "site" && <Seats licence={l} />}
          {(l.hasKey || l.canManage) && <KeySection licence={l} />}

          {l.notes && (
            <section aria-label="Notes">
              <h3 className="mb-1 text-xs font-semibold tracking-wide text-muted uppercase">Notes</h3>
              <Markdown className="text-sm">{l.notes}</Markdown>
            </section>
          )}

          <Files licence={l} />
          <Comments licence={l} />
          <History licence={l} />
        </div>
      )}
      {editing && l && <LicenceDialog projectKey={l.projectKey} licence={l} onClose={() => setEditing(false)} />}
    </Drawer>
  );
}

function Seats({ licence: l }: { licence: Licence }) {
  const { assignSeat, removeSeat } = useLicenceMutations();
  const [adding, setAdding] = useState(false);
  const [person, setPerson] = useState<User | null>(null);
  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const seats = l.seats ?? [];
  const full = l.seatsPurchased != null && seats.length >= l.seatsPurchased;

  const reset = () => {
    setPerson(null);
    setName("");
    setEmail("");
    setAdding(false);
    assignSeat.reset();
  };
  const add = (e: FormEvent) => {
    e.preventDefault();
    assignSeat.mutate({ id: l.id, body: person ? { userId: person.id } : { name, email: email || undefined } }, { onSuccess: reset });
  };

  return (
    <section aria-label="Seats">
      <div className="mb-1 flex items-center justify-between gap-2">
        <h3 className="text-xs font-semibold tracking-wide text-muted uppercase">
          Seats{" "}
          <span className="font-normal normal-case">
            {l.seatsUsed != null ? `${l.seatsUsed} used` : "use not recorded"}
            {l.seatsPurchased != null ? ` of ${l.seatsPurchased}` : ""}
          </span>
        </h3>
        {l.model === "named" && l.canManage && !adding && (
          <Button size="sm" icon={<UserPlus className="size-3.5" />} disabled={full} title={full ? "Every purchased seat is taken" : undefined} onClick={() => setAdding(true)}>
            Assign a seat
          </Button>
        )}
      </div>
      {l.model === "floating" ? (
        <p className="text-sm text-muted">A floating licence is shared: record how many seats are in use by editing the licence.</p>
      ) : (
        <>
          {adding && (
            <form onSubmit={add} className="mb-2 flex flex-col gap-2 rounded-md border border-line bg-surface-2 p-3">
              <div className="flex flex-wrap items-center gap-2">
                <div className="w-56">
                  <UserPicker label="Person" value={person} onChange={setPerson} customers={false} noneLabel="Someone without an account" />
                </div>
                {!person && (
                  <>
                    <Input aria-label="Holder's name" placeholder="Name" value={name} onChange={(e) => setName(e.target.value)} required maxLength={200} className="w-40" />
                    <Input aria-label="Holder's email (optional)" type="email" placeholder="Email (optional)" value={email} onChange={(e) => setEmail(e.target.value)} maxLength={320} className="w-52" />
                  </>
                )}
              </div>
              {assignSeat.error && <ErrorBox error={assignSeat.error} />}
              <div className="flex gap-2">
                <Button size="sm" variant="primary" type="submit" loading={assignSeat.isPending}>
                  Assign
                </Button>
                <Button size="sm" onClick={reset}>
                  Cancel
                </Button>
              </div>
            </form>
          )}
          {seats.length === 0 ? (
            <p className="text-sm text-muted">Nobody holds a seat yet.</p>
          ) : (
            <ul className="divide-y divide-line rounded-md border border-line">
              {seats.map((s) => (
                <li key={s.id} className="flex items-center gap-2.5 px-3 py-2 text-sm">
                  <UserAvatar user={s.user ?? { displayName: s.name }} size={24} decorative />
                  <span className="min-w-0 flex-1">
                    <span className="block truncate font-medium">{s.name}</span>
                    <span className="block truncate text-xs text-muted">{[s.email, s.user ? null : "no account", s.note].filter(Boolean).join(" · ")}</span>
                  </span>
                  {l.canManage && (
                    <IconButton label={`Remove ${s.name}'s seat`} size="sm" disabled={removeSeat.isPending} onClick={() => removeSeat.mutate({ id: l.id, seatId: s.id })}>
                      <X className="size-4" />
                    </IconButton>
                  )}
                </li>
              ))}
            </ul>
          )}
          {removeSeat.error && <ErrorBox className="mt-2" error={removeSeat.error} />}
        </>
      )}
    </section>
  );
}

function KeySection({ licence: l }: { licence: Licence }) {
  const [key, setKey] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const reveal = async () => {
    setBusy(true);
    setError(null);
    try {
      setKey(await revealKey(l.id));
    } catch (e) {
      setError(e);
    } finally {
      setBusy(false);
    }
  };
  return (
    <section aria-label="Licence key">
      <h3 className="mb-1 text-xs font-semibold tracking-wide text-muted uppercase">Licence key</h3>
      {!l.hasKey ? (
        <p className="text-sm text-muted">No key is stored. Edit the licence to add one.</p>
      ) : key != null ? (
        <div className="flex flex-col gap-2">
          <CopyField value={key} />
          <div>
            <Button size="sm" icon={<EyeOff className="size-3.5" />} onClick={() => setKey(null)}>
              Hide
            </Button>
          </div>
        </div>
      ) : (
        <div className="flex flex-wrap items-center gap-3 text-sm">
          <span className="inline-flex items-center gap-1.5 font-mono text-muted">
            <KeyRound aria-hidden className="size-4" /> {l.keyHint === "stored" ? "••••••••" : `••••${l.keyHint.replace("…", "")}`}
          </span>
          {l.canManage ? (
            <Button size="sm" icon={<Eye className="size-3.5" />} loading={busy} onClick={reveal}>
              Reveal
            </Button>
          ) : (
            <span className="text-muted">Only people who manage licences can see it.</span>
          )}
          {l.canManage && <span className="text-xs text-muted">Each reveal is recorded in the audit log.</span>}
        </div>
      )}
      {error != null && <ErrorBox className="mt-2" error={error} />}
    </section>
  );
}
