/**
 * Selection of search results for a bulk change: either issues picked by key, or every issue the
 * query matches ("all"), including ones not loaded yet. `anchor` is the last issue toggled, the
 * start of a shift-click range.
 */
export type Selection = { keys: string[]; all: boolean; anchor?: string };

export const emptySelection: Selection = { keys: [], all: false };

export type SelectionAction =
  /** Tick or untick one issue; `loaded` is the result list as shown, in order. */
  | { type: "toggle"; key: string; loaded: string[] }
  /** Shift-click: set every issue from the anchor to `key` to the state `key` is toggled to. */
  | { type: "range"; key: string; loaded: string[] }
  /** The header checkbox: every loaded issue, or none. */
  | { type: "page"; loaded: string[]; on: boolean }
  /** Every issue the query matches. */
  | { type: "all" }
  | { type: "clear" };

export function isSelected(s: Selection, key: string) {
  return s.all || s.keys.includes(key);
}

export function selectionReducer(s: Selection, a: SelectionAction): Selection {
  switch (a.type) {
    case "toggle": {
      // Unticking one issue of "all" leaves the loaded ones but that issue picked by key.
      const base = s.all ? a.loaded : s.keys;
      const keys = base.includes(a.key) ? base.filter((k) => k !== a.key) : [...base, a.key];
      return { keys, all: false, anchor: a.key };
    }
    case "range": {
      const from = s.anchor ? a.loaded.indexOf(s.anchor) : -1;
      const to = a.loaded.indexOf(a.key);
      if (from < 0 || to < 0) return selectionReducer(s, { type: "toggle", key: a.key, loaded: a.loaded });
      const on = !isSelected(s, a.key);
      const range = a.loaded.slice(Math.min(from, to), Math.max(from, to) + 1);
      const base = s.all ? a.loaded : s.keys;
      const keys = on ? [...base, ...range.filter((k) => !base.includes(k))] : base.filter((k) => !range.includes(k));
      return { keys, all: false, anchor: a.key };
    }
    case "page":
      return a.on ? { keys: [...a.loaded], all: false, anchor: undefined } : emptySelection;
    case "all":
      return { keys: [], all: true, anchor: undefined };
    case "clear":
      return emptySelection;
  }
}

/** The header checkbox's state for the loaded issues. */
export function pageState(s: Selection, loaded: string[]): "all" | "some" | "none" {
  if (loaded.length === 0) return "none";
  if (s.all) return "all";
  const n = loaded.filter((k) => s.keys.includes(k)).length;
  return n === 0 ? (s.keys.length > 0 ? "some" : "none") : n === loaded.length ? "all" : "some";
}

/** How many issues the selection covers. */
export function selectedCount(s: Selection, total: number) {
  return s.all ? total : s.keys.length;
}
