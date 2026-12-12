import { useState, type FormEvent } from "react";
import type { User } from "@/api/types";
import { Button, Checkbox, Field, Input, Modal, Select, Textarea, useToast } from "@/components/ui";
import { ErrorBox } from "@/components/ErrorBox";
import { UserPicker } from "@/components/UserPicker";
import { useLicenceMutations, type Licence, type LicenceInput, type LicencePatch } from "./api";
import { modelHints, modelLabels, statusLabels } from "./model";

const currencies = ["USD", "EUR", "GBP", "CAD", "AUD", "CHF", "JPY", "SEK", "NOK", "DKK", "PLN", "INR", "NZD", "SGD", "ZAR", "BRL", "MXN"];

type Form = {
  name: string;
  vendor: string;
  status: Licence["status"];
  model: Licence["model"];
  seatsPurchased: string;
  seatsInUse: string;
  cost: string;
  currency: string;
  costBasis: Licence["costBasis"];
  billingPeriod: Licence["billingPeriod"];
  startDate: string;
  endDate: string;
  renewalDate: string;
  autoRenew: boolean;
  noticeDays: string;
  owner: User | null;
  costCentre: string;
  reference: string;
  contractUrl: string;
  key: string;
  removeKey: boolean;
  notes: string;
};

const initial = (l?: Licence, currency = "USD"): Form => ({
  name: l?.name ?? "",
  vendor: l?.vendor ?? "",
  status: l?.status ?? "active",
  model: l?.model ?? "named",
  seatsPurchased: l?.seatsPurchased != null ? String(l.seatsPurchased) : "",
  seatsInUse: l?.seatsInUse != null ? String(l.seatsInUse) : "",
  cost: l ? String(l.cost) : "",
  currency: l?.currency ?? currency,
  costBasis: l?.costBasis ?? "per_seat",
  billingPeriod: l?.billingPeriod ?? "annual",
  startDate: l?.startDate ?? "",
  endDate: l?.endDate ?? "",
  renewalDate: l?.renewalDate ?? "",
  autoRenew: l?.autoRenew ?? false,
  noticeDays: l ? String(l.noticeDays) : "30",
  owner: l?.owner ?? null,
  costCentre: l?.costCentre ?? "",
  reference: l?.reference ?? "",
  contractUrl: l?.contractUrl ?? "",
  key: "",
  removeKey: false,
  notes: l?.notes ?? "",
});

const int = (s: string) => (s.trim() === "" ? null : Math.max(0, Math.round(Number(s))));

/**
 * LicenceDialog adds a licence to a project or edits one. The licence key is write-only: when
 * editing, leaving it empty keeps the stored key.
 */
export function LicenceDialog({ projectKey, licence, defaultCurrency, onClose, onSaved }: { projectKey: string; licence?: Licence; defaultCurrency?: string; onClose: () => void; onSaved?: (l: Licence) => void }) {
  const [f, setF] = useState<Form>(() => initial(licence, defaultCurrency));
  const { create, update } = useLicenceMutations();
  const toast = useToast();
  const set = <K extends keyof Form>(k: K, v: Form[K]) => setF((p) => ({ ...p, [k]: v }));
  const site = f.model === "site";
  const saving = create.isPending || update.isPending;
  const error = create.error ?? update.error;

  const submit = (e: FormEvent) => {
    e.preventDefault();
    const seats = site ? null : int(f.seatsPurchased);
    const common = {
      name: f.name,
      vendor: f.vendor,
      notes: f.notes,
      status: f.status,
      model: f.model,
      cost: Number(f.cost) || 0,
      currency: f.currency.trim().toUpperCase(),
      costBasis: site ? ("total" as const) : f.costBasis,
      billingPeriod: f.billingPeriod,
      autoRenew: f.autoRenew,
      noticeDays: int(f.noticeDays) ?? 0,
      costCentre: f.costCentre,
      reference: f.reference,
      contractUrl: f.contractUrl,
    };
    const done = (l: Licence) => {
      toast.success(licence ? "Licence saved" : `${l.name} added`);
      onSaved?.(l);
      onClose();
    };
    if (licence) {
      const body: LicencePatch = {
        ...common,
        ownerId: f.owner?.id ?? null,
        seatsPurchased: seats,
        seatsInUse: f.model === "floating" ? int(f.seatsInUse) : null,
        startDate: f.startDate || null,
        endDate: f.endDate || null,
        renewalDate: f.renewalDate || null,
      };
      if (f.removeKey) body.key = "";
      else if (f.key.trim()) body.key = f.key;
      update.mutate({ id: licence.id, body }, { onSuccess: done });
    } else {
      const body: LicenceInput = {
        ...common,
        ownerId: f.owner?.id,
        seatsPurchased: seats ?? undefined,
        seatsInUse: f.model === "floating" ? (int(f.seatsInUse) ?? undefined) : undefined,
        startDate: f.startDate || undefined,
        endDate: f.endDate || undefined,
        renewalDate: f.renewalDate || undefined,
        key: f.key.trim() ? f.key : undefined,
      };
      create.mutate({ projectKey, body }, { onSuccess: done });
    }
  };

  return (
    <Modal
      open
      onClose={onClose}
      size="lg"
      title={licence ? `Edit ${licence.name}` : "Add a licence"}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" type="submit" form="licence-form" loading={saving}>
            {licence ? "Save" : "Add licence"}
          </Button>
        </>
      }
    >
      <form id="licence-form" onSubmit={submit} className="grid gap-4 sm:grid-cols-6">
        <Field label="Name" required className="sm:col-span-3">
          {(id) => <Input id={id} value={f.name} onChange={(e) => set("name", e.target.value)} required maxLength={200} autoFocus placeholder="e.g. Figma Professional" />}
        </Field>
        <Field label="Vendor" className="sm:col-span-3">
          {(id) => <Input id={id} value={f.vendor} onChange={(e) => set("vendor", e.target.value)} maxLength={200} />}
        </Field>

        <Field label="Licensed to" hint={modelHints[f.model]} className="sm:col-span-2">
          {(id) => (
            <Select id={id} value={f.model} onChange={(e) => set("model", e.target.value as Form["model"])}>
              {Object.entries(modelLabels).map(([v, label]) => (
                <option key={v} value={v}>
                  {label}
                </option>
              ))}
            </Select>
          )}
        </Field>
        {!site && (
          <Field label="Seats purchased" className="sm:col-span-2">
            {(id) => <Input id={id} type="number" min={0} step={1} value={f.seatsPurchased} onChange={(e) => set("seatsPurchased", e.target.value)} />}
          </Field>
        )}
        {f.model === "floating" && (
          <Field label="Seats in use" hint="Your own count, e.g. peak concurrent use" className="sm:col-span-2">
            {(id) => <Input id={id} type="number" min={0} step={1} value={f.seatsInUse} onChange={(e) => set("seatsInUse", e.target.value)} />}
          </Field>
        )}
        <Field label="Status" className="sm:col-span-2">
          {(id) => (
            <Select id={id} value={f.status} onChange={(e) => set("status", e.target.value as Form["status"])}>
              {Object.entries(statusLabels).map(([v, label]) => (
                <option key={v} value={v}>
                  {label}
                </option>
              ))}
            </Select>
          )}
        </Field>

        <Field label="Cost" className="sm:col-span-2">
          {(id) => <Input id={id} type="number" min={0} step="0.01" value={f.cost} onChange={(e) => set("cost", e.target.value)} placeholder="0.00" />}
        </Field>
        <Field label="Currency" className="sm:col-span-1">
          {(id) => (
            <>
              <Input id={id} value={f.currency} onChange={(e) => set("currency", e.target.value.toUpperCase())} list="licence-currencies" maxLength={3} pattern="[A-Za-z]{3}" title="A three-letter currency code" required />
              <datalist id="licence-currencies">
                {currencies.map((c) => (
                  <option key={c} value={c} />
                ))}
              </datalist>
            </>
          )}
        </Field>
        <Field label="Cost is" className="sm:col-span-1">
          {(id) => (
            <Select id={id} value={site ? "total" : f.costBasis} disabled={site} onChange={(e) => set("costBasis", e.target.value as Form["costBasis"])}>
              <option value="per_seat">Per seat</option>
              <option value="total">In total</option>
            </Select>
          )}
        </Field>
        <Field label="Billed" className="sm:col-span-2">
          {(id) => (
            <Select id={id} value={f.billingPeriod} onChange={(e) => set("billingPeriod", e.target.value as Form["billingPeriod"])}>
              <option value="monthly">Monthly</option>
              <option value="quarterly">Quarterly</option>
              <option value="annual">Annually</option>
              <option value="one_time">Once (one-time purchase)</option>
            </Select>
          )}
        </Field>

        <Field label="Start date" className="sm:col-span-2">
          {(id) => <Input id={id} type="date" value={f.startDate} onChange={(e) => set("startDate", e.target.value)} />}
        </Field>
        <Field label="End date" className="sm:col-span-2">
          {(id) => <Input id={id} type="date" value={f.endDate} onChange={(e) => set("endDate", e.target.value)} />}
        </Field>
        <Field label="Renewal date" className="sm:col-span-2">
          {(id) => <Input id={id} type="date" value={f.renewalDate} onChange={(e) => set("renewalDate", e.target.value)} />}
        </Field>
        <div className="flex items-end pb-1.5 sm:col-span-3">
          <Checkbox label="Renews by itself unless cancelled" checked={f.autoRenew} onChange={(e) => set("autoRenew", e.target.checked)} />
        </div>
        <Field label="Notice period (days)" hint="How far ahead the vendor must be told" className="sm:col-span-3">
          {(id) => <Input id={id} type="number" min={0} max={3650} step={1} value={f.noticeDays} disabled={!f.autoRenew} onChange={(e) => set("noticeDays", e.target.value)} />}
        </Field>

        <div className="flex flex-col gap-1.5 sm:col-span-2">
          <span className="text-[13px] font-medium text-ink">Owner</span>
          <UserPicker label="Owner" value={f.owner} onChange={(u) => set("owner", u)} customers={false} noneLabel="No owner" />
          <p className="text-xs text-muted">Reminded before renewals</p>
        </div>
        <Field label="Cost centre" className="sm:col-span-2">
          {(id) => <Input id={id} value={f.costCentre} onChange={(e) => set("costCentre", e.target.value)} maxLength={100} />}
        </Field>
        <Field label="PO or contract number" className="sm:col-span-2">
          {(id) => <Input id={id} value={f.reference} onChange={(e) => set("reference", e.target.value)} maxLength={200} />}
        </Field>
        <Field label="Contract link" className="sm:col-span-6">
          {(id) => <Input id={id} type="url" value={f.contractUrl} onChange={(e) => set("contractUrl", e.target.value)} placeholder="https://…" maxLength={2000} />}
        </Field>
        <Field
          label="Licence key"
          hint={licence?.hasKey ? `A key is stored (${licence.keyHint}). Leave this empty to keep it.` : "Stored encrypted; shown only to people who manage licences, and each reveal is logged."}
          className="sm:col-span-6"
        >
          {(id) => <Textarea id={id} rows={2} value={f.key} disabled={f.removeKey} onChange={(e) => set("key", e.target.value)} className="font-mono text-[13px]" autoComplete="off" spellCheck={false} />}
        </Field>
        {licence?.hasKey && (
          <div className="-mt-2 sm:col-span-6">
            <Checkbox label="Remove the stored key" checked={f.removeKey} onChange={(e) => set("removeKey", e.target.checked)} />
          </div>
        )}
        <Field label="Notes" hint="Markdown" className="sm:col-span-6">
          {(id) => <Textarea id={id} rows={3} value={f.notes} onChange={(e) => set("notes", e.target.value)} />}
        </Field>
        {error && (
          <div className="sm:col-span-6">
            <ErrorBox error={error} />
          </div>
        )}
      </form>
    </Modal>
  );
}
