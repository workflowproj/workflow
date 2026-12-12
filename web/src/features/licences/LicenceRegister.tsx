import { Fragment, useMemo, useState, type ReactNode } from "react";
import { ArrowDown, ArrowUp, KeyRound, Search } from "lucide-react";
import { Badge, Card, Checkbox, EmptyState, Input, Select, table } from "@/components/ui";
import { UserAvatar } from "@/components/UserAvatar";
import { localDate } from "@/features/board/card-fields";
import { cn } from "@/lib/cn";
import type { Licence } from "./api";
import { formatDay, StatusBadge, SummaryTiles } from "./bits";
import { filterLicences, groupLicences, modelLabels, money, renewalNote, sortLicences, statusLabels, summarise, type Filters, type Sort, type SortKey } from "./model";

export type RegisterView = Filters & { group?: "project" | "vendor" };

/**
 * LicenceRegister is the tiles, filters and table of a list of licences: one project's, or
 * (with `projects`) every project's. Filtering happens here, and the tiles total what is shown.
 */
export function LicenceRegister({
  items,
  view,
  onView,
  projects,
  onOpen,
  extraFilters,
  empty,
}: {
  items: Licence[];
  view: RegisterView;
  onView: (next: Partial<RegisterView>) => void;
  /** The projects to offer as a filter; also adds the Project column and grouping. */
  projects?: { key: string; name: string }[];
  onOpen: (l: Licence) => void;
  extraFilters?: ReactNode;
  empty: ReactNode;
}) {
  const today = localDate(new Date());
  const [sort, setSort] = useState<Sort>({ key: "name", dir: 1 });
  const shown = useMemo(() => sortLicences(filterLicences(items, view, today), sort), [items, view, today, sort]);
  const summary = useMemo(() => summarise(shown, today), [shown, today]);
  const groups = groupLicences(shown, view.group);
  const vendors = useMemo(() => [...new Map(items.filter((l) => l.vendor).map((l) => [l.vendor.toLowerCase(), l.vendor])).values()].sort((a, b) => a.localeCompare(b)), [items]);
  const all = !!projects;
  const columns = all ? 8 : 7;

  const header = (key: SortKey, label: string, className?: string) => {
    const active = sort.key === key;
    return (
      <th scope="col" aria-sort={active ? (sort.dir === 1 ? "ascending" : "descending") : undefined} className={className}>
        <button type="button" className="inline-flex items-center gap-1 hover:text-ink" onClick={() => setSort({ key, dir: active && sort.dir === 1 ? -1 : 1 })}>
          {label}
          {active && (sort.dir === 1 ? <ArrowUp aria-hidden className="size-3" /> : <ArrowDown aria-hidden className="size-3" />)}
        </button>
      </th>
    );
  };

  if (items.length === 0) return <Card>{empty}</Card>;
  return (
    <div className="flex flex-col gap-4">
      <SummaryTiles summary={summary} />
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative w-56">
          <Search aria-hidden className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-faint" />
          <Input aria-label="Search licences" placeholder="Search licences" value={view.q ?? ""} onChange={(e) => onView({ q: e.target.value || undefined })} className="h-8 pl-8 text-[13px]" />
        </div>
        {all && (
          <Select aria-label="Project" value={view.project ?? ""} onChange={(e) => onView({ project: e.target.value || undefined })} className="h-8 w-48 text-[13px]">
            <option value="">All projects</option>
            {projects.map((p) => (
              <option key={p.key} value={p.key}>
                {p.key} — {p.name}
              </option>
            ))}
          </Select>
        )}
        <Select aria-label="Status" value={view.status ?? ""} onChange={(e) => onView({ status: e.target.value || undefined })} className="h-8 w-40 text-[13px]">
          <option value="">Any status</option>
          <option value="live">Active or trial</option>
          {Object.entries(statusLabels).map(([v, label]) => (
            <option key={v} value={v}>
              {label}
            </option>
          ))}
        </Select>
        <Select aria-label="Licence type" value={view.model ?? ""} onChange={(e) => onView({ model: e.target.value || undefined })} className="h-8 w-36 text-[13px]">
          <option value="">Any type</option>
          {Object.entries(modelLabels).map(([v, label]) => (
            <option key={v} value={v}>
              {label}
            </option>
          ))}
        </Select>
        {vendors.length > 1 && (
          <Select aria-label="Vendor" value={view.vendor ?? ""} onChange={(e) => onView({ vendor: e.target.value || undefined })} className="h-8 w-40 text-[13px]">
            <option value="">Any vendor</option>
            {vendors.map((v) => (
              <option key={v} value={v}>
                {v}
              </option>
            ))}
          </Select>
        )}
        <Checkbox label="Renewing in 60 days" checked={!!view.renewing} onChange={(e) => onView({ renewing: e.target.checked || undefined })} className="text-[13px]" />
        {extraFilters}
        {all && (
          <Select aria-label="Group by" value={view.group ?? ""} onChange={(e) => onView({ group: (e.target.value || undefined) as RegisterView["group"] })} className="ml-auto h-8 w-40 text-[13px]">
            <option value="">No grouping</option>
            <option value="project">Group by project</option>
            <option value="vendor">Group by vendor</option>
          </Select>
        )}
      </div>
      <Card>
        {shown.length === 0 ? (
          <EmptyState title="No licences match" body="Change or clear the filters to see more." />
        ) : (
          <div className="overflow-x-auto" tabIndex={0} role="region" aria-label="Licences">
            <table className={table}>
              <thead>
                <tr>
                  {header("name", "Licence")}
                  {all && <th scope="col">Project</th>}
                  <th scope="col">Type</th>
                  {header("seats", "Seats")}
                  {header("cost", "Cost per year", "text-right [&>button]:flex-row-reverse")}
                  {header("renewal", "Renewal")}
                  <th scope="col">Owner</th>
                  <th scope="col">Status</th>
                </tr>
              </thead>
              <tbody>
                {groups.map((g) => (
                  <Fragment key={g.key}>
                    {view.group && (
                      <tr className="bg-surface-2">
                        <th scope="colgroup" colSpan={columns} className="!py-1.5 !text-[13px] !text-ink">
                          {g.label}
                          <span className="ml-2 font-normal text-muted">
                            {g.items.length} {g.items.length === 1 ? "licence" : "licences"}
                            {summarise(g.items, today)
                              .totals.filter((t) => t.yearlyCost > 0)
                              .map((t) => ` · ${money(t.yearlyCost, t.currency, 0)} a year`)}
                          </span>
                        </th>
                      </tr>
                    )}
                    {g.items.map((l) => (
                      <LicenceRow key={l.id} licence={l} today={today} showProject={all} onOpen={() => onOpen(l)} />
                    ))}
                  </Fragment>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>
    </div>
  );
}

function LicenceRow({ licence: l, today, showProject, onOpen }: { licence: Licence; today: string; showProject: boolean; onOpen: () => void }) {
  const note = renewalNote(l, today);
  const pct = l.seatsPurchased && l.seatsUsed != null ? Math.min(100, Math.round((l.seatsUsed / l.seatsPurchased) * 100)) : null;
  const dim = l.status === "cancelled" || l.status === "expired";
  return (
    <tr className={cn("hover:bg-surface-2", dim && "text-muted")}>
      <td className="max-w-72">
        <button type="button" onClick={onOpen} className="block max-w-full truncate text-left font-medium text-accent hover:underline">
          {l.name}
        </button>
        <span className="flex items-center gap-1.5 text-xs text-muted">
          <span className="truncate">{l.vendor || "No vendor"}</span>
          {l.hasKey && <KeyRound aria-label="Key stored" className="size-3 shrink-0" />}
        </span>
      </td>
      {showProject && <td className="font-mono text-[13px]">{l.projectKey}</td>}
      <td className="whitespace-nowrap">{modelLabels[l.model]}</td>
      <td className="whitespace-nowrap">
        {l.model === "site" ? (
          <span className="text-muted">Everyone</span>
        ) : l.seatsPurchased == null ? (
          <span>{l.seatsUsed != null ? `${l.seatsUsed} used` : <span className="text-muted">—</span>}</span>
        ) : (
          <span className="inline-flex flex-col gap-1">
            <span className="tabular-nums">
              {l.seatsUsed != null ? `${l.seatsUsed} / ${l.seatsPurchased}` : l.seatsPurchased}
              {l.seatsUsed == null && <span className="text-muted"> purchased</span>}
            </span>
            {pct != null && (
              <span className="block h-1 w-20 overflow-hidden rounded-full bg-surface-2" aria-hidden>
                <span className={cn("block h-full rounded-full", pct >= 100 ? "bg-warning" : "bg-accent")} style={{ width: `${pct}%` }} />
              </span>
            )}
          </span>
        )}
      </td>
      <td className="text-right whitespace-nowrap tabular-nums">
        {l.billingPeriod === "one_time" ? (
          <>
            {money(l.oneTimeCost, l.currency)}
            <span className="block text-xs text-muted">one-time</span>
          </>
        ) : (
          <>
            {money(l.yearlyCost, l.currency)}
            {l.costBasis === "per_seat" && <span className="block text-xs text-muted">{money(l.cost, l.currency)} per seat</span>}
          </>
        )}
      </td>
      <td className="whitespace-nowrap">
        {l.renewalDate ? formatDay(l.renewalDate) : <span className="text-muted">—</span>}
        {note && (
          <span className="mt-0.5 block">
            <Badge tone={note.tone}>{note.text}</Badge>
          </span>
        )}
      </td>
      <td className="whitespace-nowrap">
        {l.owner ? (
          <span className="inline-flex items-center gap-1.5">
            <UserAvatar user={l.owner} size={20} decorative /> {l.owner.displayName}
          </span>
        ) : (
          <span className="text-muted">—</span>
        )}
      </td>
      <td>
        <StatusBadge status={l.status} />
      </td>
    </tr>
  );
}
