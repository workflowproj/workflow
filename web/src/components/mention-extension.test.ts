import { describe, expect, it } from "vitest";
import StarterKit from "@tiptap/starter-kit";
import { MarkdownManager } from "@tiptap/markdown";
import { mentionExtension } from "./mention-extension";

const id = "0b6c3a8e-6f0e-4c58-9a51-2f1d7d3c9e10";
const md = new MarkdownManager({ extensions: [StarterKit, mentionExtension()] });

function roundTrip(text: string) {
  return md.serialize(md.parse(text));
}

describe("mentionExtension", () => {
  it("reads a mention as a mention node", () => {
    const doc = md.parse(`Thanks [@Ada Lovelace](mention:${id})!`);
    const para = doc.content?.[0];
    expect(para?.content?.map((n) => n.type)).toEqual(["text", "mention", "text"]);
    expect(para?.content?.[1].attrs).toMatchObject({ id, label: "Ada Lovelace" });
  });

  it("writes mentions back unchanged", () => {
    const text = `Thanks [@Ada Lovelace](mention:${id}), see **this**.`;
    expect(roundTrip(text)).toBe(text);
  });

  it("keeps mentions in lists and quotes", () => {
    const text = `- ask [@Ada](mention:${id})\n\n> cc [@Ada](mention:${id})`;
    expect(roundTrip(text)).toContain(`- ask [@Ada](mention:${id})`);
    expect(roundTrip(text)).toContain(`> cc [@Ada](mention:${id})`);
  });

  it("leaves ordinary links as links", () => {
    expect(roundTrip("[@Ada](https://example.com)")).toBe("[@Ada](https://example.com)");
  });

  it("leaves mentions in code alone", () => {
    const text = `\`[@Ada](mention:${id})\``;
    expect(md.parse(text).content?.[0].content?.[0].type).toBe("text");
    expect(roundTrip(text)).toBe(text);
  });
});
