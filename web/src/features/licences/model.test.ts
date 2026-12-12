import { describe, expect, it } from "vitest";
import type { Licence } from "./api";
import { changeText, daysUntil, filterLicences, groupLicences, renewalNote, historyText, sortLicences, summarise } from "./model";

const base: Licence = {
  id: "1", projectId: "p", projectKey: "IT", projectName: "IT", name: "Editor", vendor: "Acme", notes: "", status: "active", model: "named",
  cost: 10, currency: "GBP", costBasis: "per_seat", billingPeriod: "monthly", yearlyCost: 1200, monthlyCost: 100, oneTimeCost: 0, unusedYearlyCost: 360,
  seatsPurchased: 10, seatsUsed: 7, unusedSeats: 3, autoRenew: false, noticeDays: 0, costCentre: "", reference: "", contractUrl: "", hasKey: false,
  keyHint: "", canManage: true, canComment: true, createdAt: "", updatedAt: "",
};
const lic = (over: Partial<Licence>): Licence => ({ ...base, ...over });
const today = "2027-01-01";

describe("licence model", () => {
  it("counts days between dates", () => {
    expect(daysUntil("2027-01-31", today)).toBe(30);
    expect(daysUntil("2026-12-31", today)).toBe(-1);
  });

  it("totals live licences per currency", () => {
    const s = summarise(
      [
        lic({ renewalDate: "2027-02-01" }),
        lic({ id: "2", currency: "EUR", yearlyCost: 5000, unusedYearlyCost: 1250, seatsPurchased: 20, seatsUsed: 15, unusedSeats: 5, renewalDate: "2027-06-01" }),
        lic({ id: "3", status: "trial", model: "site", seatsPurchased: undefined, seatsUsed: undefined, unusedSeats: undefined, yearlyCost: 0, unusedYearlyCost: 0, oneTimeCost: 500 }),
        lic({ id: "4", status: "cancelled", yearlyCost: 99999, renewalDate: "2027-01-10" }),
      ],
      today,
    );
    expect(s).toMatchObject({ licences: 4, live: 3, seatsPurchased: 30, seatsUsed: 22, unusedSeats: 8, renewingSoon: 1 });
    expect(s.totals).toEqual([
      { currency: "EUR", licences: 1, yearlyCost: 5000, monthlyCost: 416.67, oneTimeCost: 0, unusedYearlyCost: 1250 },
      { currency: "GBP", licences: 2, yearlyCost: 1200, monthlyCost: 100, oneTimeCost: 500, unusedYearlyCost: 360 },
    ]);
  });

  it("flags renewals and notice deadlines that are close", () => {
    expect(renewalNote(lic({ renewalDate: "2027-06-01" }), today)).toBeNull();
    expect(renewalNote(lic({ renewalDate: "2027-01-31" }), today)).toEqual({ text: "Renews in 30 days", tone: "warning" });
    expect(renewalNote(lic({ renewalDate: "2027-03-31", noticeBy: "2027-01-05" }), today)).toEqual({ text: "Notice due in 4 days", tone: "danger" });
    expect(renewalNote(lic({ renewalDate: "2027-01-20", noticeBy: "2026-12-21" }), today)).toEqual({ text: "Notice period passed", tone: "danger" });
    expect(renewalNote(lic({ renewalDate: "2026-12-01" }), today)).toEqual({ text: "Renewal date passed", tone: "danger" });
    expect(renewalNote(lic({ status: "cancelled", renewalDate: "2027-01-02" }), today)).toBeNull();
  });

  it("filters, sorts and groups", () => {
    const items = [
      lic({ name: "b", vendor: "Zed", projectKey: "DEV", projectName: "Dev", yearlyCost: 10 }),
      lic({ id: "2", name: "a", vendor: "", yearlyCost: 0, oneTimeCost: 0, status: "expired" }),
      lic({ id: "3", name: "C", vendor: "acme", yearlyCost: 500, renewalDate: "2027-01-15" }),
    ];
    expect(filterLicences(items, { status: "live" }, today).map((l) => l.name)).toEqual(["b", "C"]);
    expect(filterLicences(items, { vendor: "Acme" }, today).map((l) => l.name)).toEqual(["C"]);
    expect(filterLicences(items, { renewing: true }, today).map((l) => l.name)).toEqual(["C"]);
    expect(filterLicences(items, { q: "zed" }, today).map((l) => l.name)).toEqual(["b"]);
    expect(sortLicences(items, { key: "name", dir: 1 }).map((l) => l.name)).toEqual(["a", "b", "C"]);
    expect(sortLicences(items, { key: "cost", dir: -1 }).map((l) => l.name)).toEqual(["C", "b", "a"]);
    expect(sortLicences(items, { key: "cost", dir: 1 }).map((l) => l.name)).toEqual(["b", "C", "a"]);
    expect(groupLicences(items, "project").map((g) => [g.label, g.items.length])).toEqual([["DEV — Dev", 1], ["IT — IT", 2]]);
    expect(groupLicences(items, "vendor").map((g) => g.label)).toEqual(["acme", "Zed", "No vendor"]);
  });

  it("describes history entries", () => {
    expect(changeText({ field: "status", from: "active", to: "trial" })).toBe("Status: Active → Trial");
    expect(changeText({ field: "owner", from: "", to: "Ana" })).toBe("Owner set to Ana");
    expect(changeText({ field: "seatsPurchased", from: "5", to: "" })).toBe("Seats purchased cleared (was 5)");
    expect(changeText({ field: "renewalDate", from: "", to: "2031-03-01" })).toMatch(/^Renewal date set to .*2031/);
    expect(changeText({ field: "notes", from: "", to: "" })).toBe("Notes edited");
    expect(changeText({ field: "key", from: "", to: "set" })).toBe("Licence key set");
    expect(changeText({ field: "autoRenew", from: "false", to: "true" })).toBe("Renews by itself: no → yes");
    const entry = { id: 1, action: "licence.update", actorType: "user", createdAt: "", detail: "", changes: [{ field: "status", from: "active", to: "trial" }] };
    expect(historyText(entry)).toBe("changed 1 field");
    expect(historyText({ ...entry, action: "licence.seat.assign", detail: "Sam", changes: [] })).toBe("gave Sam a seat");
    expect(historyText({ ...entry, action: "licence.attachment.add", detail: "contract.pdf", changes: [] })).toBe("attached contract.pdf");
  });
});
