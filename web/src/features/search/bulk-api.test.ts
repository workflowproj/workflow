import { describe, expect, it } from "vitest";
import { exportUrl } from "./bulk-api";

describe("exportUrl", () => {
  it("downloads the query's results", () => {
    expect(exportUrl("project = A ORDER BY key")).toBe("/api/v1/search/export?jql=project+%3D+A+ORDER+BY+key");
  });

  it("includes archived projects only when the search does", () => {
    expect(exportUrl("project = OLD", true)).toBe("/api/v1/search/export?jql=project+%3D+OLD&includeArchived=true");
    expect(exportUrl("project = OLD", false)).not.toContain("includeArchived");
  });
});
