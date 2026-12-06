import { useEffect, useId, useState, type RefObject } from "react";
import { createPortal } from "react-dom";
import { exitSuggestion } from "@tiptap/suggestion";
import { useUsers } from "@/api/queries";
import { useEscapeLayer } from "@/lib/escape";
import { cn } from "@/lib/cn";
import { UserAvatar } from "./UserAvatar";
import { mentionPluginKey, type MentionSuggestion } from "./mention-extension";

const MAX = 8;

/**
 * MentionList offers people to mention while someone types "@name" in an editor: those who can
 * browse `project`, matching the name. Focus stays in the editor, which points at the list
 * (aria-controls) and at the highlighted person (aria-activedescendant); arrow keys move,
 * Enter or Tab picks and Escape closes. `keys` receives the editor's key presses.
 */
export function MentionList({
  suggestion,
  element,
  project,
  keys,
}: {
  suggestion: MentionSuggestion;
  element: HTMLElement;
  project: string;
  keys: RefObject<(e: KeyboardEvent) => boolean>;
}) {
  const { data = [], isFetching } = useUsers(suggestion.query, project);
  const people = data.filter((u) => u.kind === "human").slice(0, MAX);
  const [active, setActive] = useState(0);
  const id = useId();
  const listId = `${id}-people`;
  const optionId = (i: number) => `${id}-person-${i}`;
  const current = Math.min(active, Math.max(people.length - 1, 0));
  const view = suggestion.editor.view;

  useEffect(() => setActive(0), [suggestion.query]);
  useEscapeLayer(true, () => exitSuggestion(view, mentionPluginKey));

  const pick = (i: number) => {
    const u = people[i];
    if (u) suggestion.command({ id: u.id, label: u.displayName });
  };
  keys.current = (e) => {
    if (e.isComposing) return false;
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      if (people.length) setActive((current + (e.key === "ArrowDown" ? 1 : -1) + people.length) % people.length);
      return true;
    }
    if ((e.key === "Enter" || e.key === "Tab") && people.length) {
      pick(current);
      return true;
    }
    return false;
  };

  // Point the editor at the list while it's open.
  useEffect(() => {
    const dom = view.dom;
    dom.setAttribute("aria-controls", listId);
    return () => {
      dom.removeAttribute("aria-controls");
      dom.removeAttribute("aria-activedescendant");
    };
  }, [view, listId]);
  const activeId = people.length ? optionId(current) : null;
  useEffect(() => {
    if (activeId) view.dom.setAttribute("aria-activedescendant", activeId);
    else view.dom.removeAttribute("aria-activedescendant");
  }, [view, activeId]);

  return createPortal(
    <div className="w-72 rounded-md border border-line bg-surface p-1 text-ink shadow-lg">
      {people.length > 0 ? (
        <ul id={listId} role="listbox" aria-label="People to mention" className="max-h-64 overflow-y-auto">
          {people.map((u, i) => (
            <li
              key={u.id}
              id={optionId(i)}
              role="option"
              aria-selected={i === current}
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => pick(i)}
              onMouseEnter={() => setActive(i)}
              className={cn("flex cursor-pointer items-center gap-2 rounded px-2 py-1.5 text-sm", i === current && "bg-surface-2")}
            >
              <UserAvatar user={u} size={20} decorative />
              <span className="min-w-0 flex-1 truncate">
                {u.displayName}
                <span className="ml-1.5 text-xs text-muted">{u.email}</span>
              </span>
            </li>
          ))}
        </ul>
      ) : (
        <p id={listId} role="status" className="px-2 py-1.5 text-sm text-muted">
          {isFetching ? "Searching…" : "No one here matches"}
        </p>
      )}
    </div>,
    element,
  );
}
