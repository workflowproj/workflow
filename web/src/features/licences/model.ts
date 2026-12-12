import type { Licence, LicenceSummary, LicenceTotal } from "./api";

export const statusLabels: Record<Licence["status"], string> = { active: "Active", trial: "Trial", cancelled: "Cancelled", expired: "Expired" };
export const modelLabels: Record<Licence["model"], string> = { named: "Named users", floating: "Floating", site: "Site" };
export const modelHints: Record<Licence["model"], string> = {
  named: "Seats for named people",
  floating: "A number of people at the same time",
  site: "Everyone; no seats to count",
};
export const periodLabels: Record<Licence["billingPeriod"], string> = { monthly: "month", quarterly: "quarter", annual: "year", one_time: "one-time" };

/** How far ahead a renewal counts as soon, as the server counts it. */
export const RENEWAL_WINDOW = 60;

/** money formats an amount in its own currency; unknown codes fall back to "12.00 XXX". */
export function money(amount: number, currency: string, digits?: number): string {
  try {
    return new Intl.NumberFormat(undefined, { style: "currency", currency, minimumFractionDigits: digits, maximumFractionDigits: digits }).format(amount);
  } catch {
    return `${amount.toFixed(2)} ${currency}`;
  }
}

/** live licences are the ones being paid for; only they count towards seats and costs. */
export const isLive = (l: Licence) => l.status === "active" || l.status === "trial";

const day = 24 * 60 * 60 * 1000;
const utcDay = (iso: string) => Date.parse(`${iso}T00:00:00Z`);

/** daysUntil counts whole days from today (a YYYY-MM-DD date) to another; negative when past. */
export const daysUntil = (iso: string, today: string) => Math.round((utcDay(iso) - utcDay(today)) / day);

/**
 * renewalNote says what needs attention about a live licence's renewal: the last day to give
 * notice when it renews by itself, else the renewal date, once either is within the window.
 */
export function renewalNote(l: Licence, today: string): { text: string; tone: "warning" | "danger" } | null {
  if (!isLive(l) || !l.renewalDate) return null;
  const due = l.noticeBy ?? l.renewalDate;
  const left = daysUntil(due, today);
  const what = l.noticeBy ? "Notice" : "Renews";
  if (left < 0) return daysUntil(l.renewalDate, today) < 0 ? { text: "Renewal date passed", tone: "danger" } : { text: "Notice period passed", tone: "danger" };
  if (left > RENEWAL_WINDOW) return null;
  const when = left === 0 ? "today" : left === 1 ? "tomorrow" : `in ${left} days`;
  return { text: `${what} ${l.noticeBy ? "due " : ""}${when}`, tone: left <= 7 ? "danger" : "warning" };
}

const round2 = (v: number) => Math.round(v * 100) / 100;

/** summarise totals a (filtered) list the way the server totals a whole one. */
export function summarise(items: Licence[], today: string): LicenceSummary {
  const by = new Map<string, LicenceTotal>();
  const s: LicenceSummary = { licences: items.length, live: 0, seatsPurchased: 0, seatsUsed: 0, unusedSeats: 0, renewingSoon: 0, totals: [] };
  for (const l of items) {
    if (!isLive(l)) continue;
    s.live++;
    let t = by.get(l.currency);
    if (!t) by.set(l.currency, (t = { currency: l.currency, licences: 0, yearlyCost: 0, monthlyCost: 0, oneTimeCost: 0, unusedYearlyCost: 0 }));
    t.licences++;
    t.yearlyCost += l.yearlyCost;
    t.oneTimeCost += l.oneTimeCost;
    t.unusedYearlyCost += l.unusedYearlyCost;
    if (l.seatsPurchased != null) {
      s.seatsPurchased += l.seatsPurchased;
      if (l.seatsUsed != null) s.seatsUsed += Math.min(l.seatsUsed, l.seatsPurchased);
    }
    s.unusedSeats += l.unusedSeats ?? 0;
    if (l.renewalDate) {
      const left = daysUntil(l.renewalDate, today);
      if (left >= 0 && left <= RENEWAL_WINDOW) s.renewingSoon++;
    }
  }
  s.totals = [...by.values()]
    .map((t) => ({ ...t, yearlyCost: round2(t.yearlyCost), oneTimeCost: round2(t.oneTimeCost), unusedYearlyCost: round2(t.unusedYearlyCost), monthlyCost: round2(t.yearlyCost / 12) }))
    .sort((a, b) => b.yearlyCost - a.yearlyCost || a.currency.localeCompare(b.currency));
  return s;
}

export type SortKey = "name" | "cost" | "renewal" | "seats";
export type Sort = { key: SortKey; dir: 1 | -1 };

/** sortLicences orders a list; licences without the sorted value go last either way. */
export function sortLicences(items: Licence[], sort: Sort): Licence[] {
  const name = (a: Licence, b: Licence) => a.name.localeCompare(b.name, undefined, { sensitivity: "base" });
  const value = (l: Licence): number | null => {
    switch (sort.key) {
      case "cost":
        return l.yearlyCost || l.oneTimeCost || null;
      case "renewal":
        return l.renewalDate ? utcDay(l.renewalDate) : null;
      case "seats":
        return l.seatsPurchased ?? null;
      default:
        return null;
    }
  };
  return [...items].sort((a, b) => {
    if (sort.key === "name") return sort.dir * name(a, b);
    const x = value(a);
    const y = value(b);
    if (x == null || y == null) return x == null && y == null ? name(a, b) : x == null ? 1 : -1;
    return sort.dir * (x - y) || name(a, b);
  });
}

export type Filters = { q?: string; status?: string; model?: string; vendor?: string; project?: string; renewing?: boolean };

/** filterLicences applies the register's filters. "live" as a status means active or trial. */
export function filterLicences(items: Licence[], f: Filters, today: string): Licence[] {
  const q = f.q?.trim().toLowerCase();
  return items.filter((l) => {
    if (f.project && l.projectKey !== f.project) return false;
    if (f.status === "live" ? !isLive(l) : f.status && l.status !== f.status) return false;
    if (f.model && l.model !== f.model) return false;
    if (f.vendor && l.vendor.toLowerCase() !== f.vendor.toLowerCase()) return false;
    if (f.renewing) {
      if (!isLive(l) || !l.renewalDate) return false;
      const left = daysUntil(l.renewalDate, today);
      if (left < 0 || left > RENEWAL_WINDOW) return false;
    }
    if (q && ![l.name, l.vendor, l.reference, l.costCentre, l.owner?.displayName ?? ""].some((v) => v.toLowerCase().includes(q))) return false;
    return true;
  });
}

export type Group = { key: string; label: string; items: Licence[] };

/** groupLicences splits a sorted list by project or vendor, groups in name order. */
export function groupLicences(items: Licence[], by: "project" | "vendor" | undefined): Group[] {
  if (!by) return [{ key: "", label: "", items }];
  const groups = new Map<string, Group>();
  for (const l of items) {
    const key = by === "project" ? l.projectKey : l.vendor.toLowerCase();
    const label = by === "project" ? `${l.projectKey} — ${l.projectName}` : l.vendor || "No vendor";
    let g = groups.get(key);
    if (!g) groups.set(key, (g = { key, label, items: [] }));
    g.items.push(l);
  }
  return [...groups.values()].sort((a, b) => (a.key === "" ? 1 : b.key === "" ? -1 : a.label.localeCompare(b.label, undefined, { sensitivity: "base" })));
}
