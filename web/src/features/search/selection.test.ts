import { describe, expect, it } from "vitest";
import { emptySelection, isSelected, pageState, selectedCount, selectionReducer, type Selection } from "./selection";

const loaded = ["A-1", "A-2", "A-3", "A-4", "A-5"];
const run = (s: Selection, ...actions: Parameters<typeof selectionReducer>[1][]) => actions.reduce(selectionReducer, s);

describe("selection", () => {
  it("toggles one issue at a time", () => {
    let s = run(emptySelection, { type: "toggle", key: "A-2", loaded }, { type: "toggle", key: "A-4", loaded });
    expect(s.keys).toEqual(["A-2", "A-4"]);
    expect(s.anchor).toBe("A-4");
    s = selectionReducer(s, { type: "toggle", key: "A-2", loaded });
    expect(s.keys).toEqual(["A-4"]);
  });

  it("selects a range from the anchor with shift-click, either way", () => {
    let s = run(emptySelection, { type: "toggle", key: "A-2", loaded }, { type: "range", key: "A-4", loaded });
    expect(s.keys).toEqual(["A-2", "A-3", "A-4"]);
    s = run(emptySelection, { type: "toggle", key: "A-4", loaded }, { type: "range", key: "A-1", loaded });
    expect([...s.keys].sort()).toEqual(["A-1", "A-2", "A-3", "A-4"]);
  });

  it("clears a range when the clicked issue was selected", () => {
    const s = run({ keys: [...loaded], all: false, anchor: "A-1" }, { type: "range", key: "A-3", loaded });
    expect(s.keys).toEqual(["A-4", "A-5"]);
  });

  it("treats shift-click without an anchor as a toggle", () => {
    const s = selectionReducer(emptySelection, { type: "range", key: "A-3", loaded });
    expect(s.keys).toEqual(["A-3"]);
  });

  it("selects or clears the loaded page from the header", () => {
    const s = selectionReducer(emptySelection, { type: "page", loaded, on: true });
    expect(pageState(s, loaded)).toBe("all");
    expect(pageState(selectionReducer(s, { type: "toggle", key: "A-1", loaded }), loaded)).toBe("some");
    expect(selectionReducer(s, { type: "page", loaded, on: false })).toEqual(emptySelection);
    expect(pageState(emptySelection, loaded)).toBe("none");
    expect(pageState(emptySelection, [])).toBe("none");
  });

  it("selects every matching issue, and narrows to keys when one is unticked", () => {
    let s = selectionReducer({ keys: ["A-1"], all: false }, { type: "all" });
    expect(s.all).toBe(true);
    expect(isSelected(s, "A-99")).toBe(true);
    expect(selectedCount(s, 240)).toBe(240);
    expect(pageState(s, loaded)).toBe("all");
    s = selectionReducer(s, { type: "toggle", key: "A-3", loaded });
    expect(s.all).toBe(false);
    expect(s.keys).toEqual(["A-1", "A-2", "A-4", "A-5"]);
    expect(selectedCount(s, 240)).toBe(4);
  });

  it("counts keys picked on pages no longer loaded as some", () => {
    expect(pageState({ keys: ["B-9"], all: false }, loaded)).toBe("some");
  });
});
