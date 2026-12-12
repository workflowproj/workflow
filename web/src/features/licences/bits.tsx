import { Badge, type Tone } from "@/components/ui";
import { StatTile } from "@/features/reports/ChartBits";
import type { Licence, LicenceSummary } from "./api";
import { money, statusLabels } from "./model";

const statusTones: Record<Licence["status"], Tone> = { active: "success", trial: "accent", cancelled: "neutral", expired: "danger" };

export function StatusBadge({ status }: { status: Licence["status"] }) {
  return <Badge tone={statusTones[status]}>{statusLabels[status]}</Badge>;
}

const dayFmt = new Intl.DateTimeFormat(undefined, { day: "numeric", month: "short", year: "numeric", timeZone: "UTC" });

/** formatDay shows a YYYY-MM-DD date, e.g. 30 Jun 2030. */
export const formatDay = (iso: string) => dayFmt.format(new Date(`${iso}T00:00:00Z`));

/**
 * SummaryTiles are a register's headline figures. Costs are per currency and never converted:
 * the largest total is the headline and the others are listed under it.
 */
export function SummaryTiles({ summary: s }: { summary: LicenceSummary }) {
  const [first, ...rest] = s.totals;
  const others = (pick: (t: LicenceSummary["totals"][number]) => number) =>
    rest
      .filter((t) => pick(t) > 0)
      .map((t) => money(pick(t), t.currency, 0))
      .join(" · ");
  const oneTime = s.totals.filter((t) => t.oneTimeCost > 0).map((t) => money(t.oneTimeCost, t.currency, 0));
  const unused = s.totals.filter((t) => t.unusedYearlyCost > 0);
  return (
    <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
      <StatTile
        label="Cost per year"
        value={first ? money(first.yearlyCost, first.currency, 0) : "—"}
        sub={[others((t) => t.yearlyCost) && `+ ${others((t) => t.yearlyCost)}`, oneTime.length > 0 && `one-time: ${oneTime.join(" · ")}`].filter(Boolean).join("; ") || `${s.live} active ${s.live === 1 ? "licence" : "licences"}`}
      />
      <StatTile label="Seats used" value={s.seatsPurchased ? `${s.seatsUsed} / ${s.seatsPurchased}` : "—"} sub={s.seatsPurchased ? `${Math.round((s.seatsUsed / s.seatsPurchased) * 100)}% of purchased seats` : "No seats counted"} />
      <StatTile
        label="Unused seats, per year"
        value={unused[0] ? money(unused[0].unusedYearlyCost, unused[0].currency, 0) : s.unusedSeats ? `${s.unusedSeats} seats` : "—"}
        sub={
          unused.length > 1
            ? `+ ${unused
                .slice(1)
                .map((t) => money(t.unusedYearlyCost, t.currency, 0))
                .join(" · ")}`
            : s.unusedSeats
              ? `${s.unusedSeats} ${s.unusedSeats === 1 ? "seat" : "seats"} nobody uses`
              : "Every seat is in use"
        }
      />
      <StatTile label="Renewing in 60 days" value={s.renewingSoon} sub={s.renewingSoon ? "Check them before they renew" : "Nothing coming up"} />
    </div>
  );
}
