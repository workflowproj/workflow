import { describe, expect, it } from "vitest";
import { deskTerms, REQUESTER_TERMS } from "./terms";

describe("deskTerms", () => {
  it("defaults to customers", () => {
    expect(deskTerms()).toEqual({ term: "customer", one: "customer", many: "customers", One: "Customer", Many: "Customers" });
  });
  it("names an HR desk's people", () => {
    const t = deskTerms("employee");
    expect([t.one, t.many, t.One, t.Many]).toEqual(["employee", "employees", "Employee", "Employees"]);
  });
  it("offers every term once, labelled by its plural", () => {
    expect(REQUESTER_TERMS.map((t) => t.label)).toEqual(REQUESTER_TERMS.map((t) => deskTerms(t.value).Many));
    expect(new Set(REQUESTER_TERMS.map((t) => t.value)).size).toBe(REQUESTER_TERMS.length);
  });
});
