import Mention from "@tiptap/extension-mention";
import { PluginKey } from "@tiptap/pm/state";
import type { SuggestionProps } from "@tiptap/suggestion";
import { mentionMarkdown, mentionStart, parseMention } from "@/lib/mentions";

/** The person picked from the mention list, as the mention node stores them. */
export type MentionAttrs = { id: string; label: string };

export type MentionSuggestion = SuggestionProps<unknown, MentionAttrs>;

/** What the editor does while someone types a mention; only `enabled` editors offer the list. */
export type MentionHandlers = {
  enabled: () => boolean;
  onOpen: (props: MentionSuggestion) => void;
  onChange: (props: MentionSuggestion) => void;
  onClose: () => void;
  onKeyDown: (event: KeyboardEvent) => boolean;
};

export const mentionPluginKey = new PluginKey("mention");

const never: MentionHandlers = { enabled: () => false, onOpen: () => {}, onChange: () => {}, onClose: () => {}, onKeyDown: () => false };

/**
 * mentionExtension is Tiptap's Mention node reading and writing the stored Markdown format,
 * `[@Ada Lovelace](mention:<id>)` (see lib/mentions). Every editor loads it, so a mention
 * survives editing anywhere; typing "@" offers people only where the handlers enable it.
 */
export function mentionExtension(h: MentionHandlers = never) {
  return Mention.extend({
    markdownTokenName: "mention",
    markdownTokenizer: {
      name: "mention",
      level: "inline",
      start: (src: string) => mentionStart(src),
      tokenize: (src: string) => {
        const m = parseMention(src);
        return m ? { type: "mention", raw: m.raw, id: m.id, label: m.label } : undefined;
      },
    },
    parseMarkdown: (token, helpers) => helpers.createNode("mention", { id: token.id, label: token.label }),
    renderMarkdown: (node) => (node.attrs?.id ? mentionMarkdown(String(node.attrs.id), String(node.attrs.label ?? "")) : ""),
  }).configure({
    HTMLAttributes: { class: "mention" },
    renderText: ({ node }) => `@${node.attrs.label ?? ""}`,
    renderHTML: ({ options, node }) => ["span", options.HTMLAttributes, `@${node.attrs.label ?? ""}`],
    suggestion: {
      char: "@",
      pluginKey: mentionPluginKey,
      allow: () => h.enabled(),
      items: () => [],
      floatingUi: { strategy: "fixed" },
      render: () => ({
        onStart: (p) => h.onOpen(p as MentionSuggestion),
        onUpdate: (p) => h.onChange(p as MentionSuggestion),
        onExit: () => h.onClose(),
        onKeyDown: ({ event }) => h.onKeyDown(event),
      }),
    },
  });
}
