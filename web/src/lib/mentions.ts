/**
 * Mentions are stored in Markdown as links with the mention scheme, `[@Ada Lovelace](mention:<user id>)`.
 * The server finds them the same way (internal/mention), so keep the two patterns in step.
 */

const UUID = "[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}";
const MENTION = new RegExp(`^\\[@([^\\[\\]\\n]{1,200})\\]\\(mention:(${UUID})\\)`);
const START = new RegExp(`\\[@[^\\[\\]\\n]{1,200}\\]\\(mention:${UUID}\\)`);
const HREF = new RegExp(`^mention:(${UUID})$`);

/** mentionMarkdown writes a mention of the person with this id, labelled with their name. */
export function mentionMarkdown(id: string, label: string): string {
  const clean = label.replace(/[[\]\n\r]/g, " ").replace(/\s+/g, " ").trim().slice(0, 200) || "someone";
  return `[@${clean}](mention:${id})`;
}

/** parseMention reads a mention at the start of src: its full text, the person's id and the label. */
export function parseMention(src: string): { raw: string; id: string; label: string } | undefined {
  const m = MENTION.exec(src);
  return m ? { raw: m[0], id: m[2].toLowerCase(), label: m[1] } : undefined;
}

/** mentionStart is where the first mention in src begins, or -1. */
export function mentionStart(src: string): number {
  return src.search(START);
}

/** mentionId is the person's id when href is a mention link. */
export function mentionId(href: string | undefined): string | undefined {
  const m = href ? HREF.exec(href) : null;
  return m ? m[1].toLowerCase() : undefined;
}
