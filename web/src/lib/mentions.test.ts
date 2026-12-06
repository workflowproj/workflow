import { describe, expect, it } from "vitest";
import { mentionId, mentionMarkdown, mentionStart, parseMention } from "./mentions";

const id = "0b6c3a8e-6f0e-4c58-9a51-2f1d7d3c9e10";

describe("mentionMarkdown", () => {
  it("writes the stored format", () => {
    expect(mentionMarkdown(id, "Ada Lovelace")).toBe(`[@Ada Lovelace](mention:${id})`);
  });
  it("drops brackets and line breaks, which would end the label", () => {
    expect(mentionMarkdown(id, "Ada [ops]\nLovelace")).toBe(`[@Ada ops Lovelace](mention:${id})`);
  });
  it("never writes an empty label", () => {
    expect(mentionMarkdown(id, " [] ")).toBe(`[@someone](mention:${id})`);
  });
  it("round-trips through parseMention", () => {
    expect(parseMention(mentionMarkdown(id, "Grace Hopper") + " thanks")).toEqual({ raw: `[@Grace Hopper](mention:${id})`, id, label: "Grace Hopper" });
  });
});

describe("parseMention", () => {
  it("reads only a mention at the start", () => {
    expect(parseMention(`hi [@Ada](mention:${id})`)).toBeUndefined();
  });
  it("needs a user id", () => {
    expect(parseMention("[@Ada](mention:ada)")).toBeUndefined();
  });
  it("ignores ordinary links", () => {
    expect(parseMention("[@Ada](https://example.com)")).toBeUndefined();
  });
  it("lower-cases the id", () => {
    expect(parseMention(`[@Ada](mention:${id.toUpperCase()})`)?.id).toBe(id);
  });
});

describe("mentionStart", () => {
  it("finds the first mention", () => {
    expect(mentionStart(`ping [@Ada](mention:${id}) and [@Bo](mention:${id})`)).toBe(5);
  });
  it("is -1 without one", () => {
    expect(mentionStart("[@Ada](https://example.com) @ada")).toBe(-1);
  });
});

describe("mentionId", () => {
  it("reads mention links", () => {
    expect(mentionId(`mention:${id}`)).toBe(id);
  });
  it("ignores other links", () => {
    expect(mentionId("https://example.com")).toBeUndefined();
    expect(mentionId(undefined)).toBeUndefined();
    expect(mentionId(`mention:${id}x`)).toBeUndefined();
  });
});
