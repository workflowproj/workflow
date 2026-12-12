import { describe, expect, it } from "vitest";
import { accentFor, brandCss, contrast, isColor } from "./brand";

describe("brand colour", () => {
  const colours = ["#2563eb", "#ffdd00", "#000000", "#ffffff", "#ff69b4", "#0f766e", "#7f7f7f", "#e11d48"];

  it("is readable as text, on its soft tint and under button text, in both themes", () => {
    for (const c of colours) {
      for (const dark of [false, true]) {
        const a = accentFor(c, dark);
        const surface = dark ? "#171a20" : "#ffffff";
        expect(contrast(a.accent, surface), `${c} on surface (dark ${dark})`).toBeGreaterThanOrEqual(4.5);
        expect(contrast(a.accent, a.soft), `${c} on soft (dark ${dark})`).toBeGreaterThanOrEqual(4.5);
        expect(contrast(a.accent, a.ink), `${c} under ink (dark ${dark})`).toBeGreaterThanOrEqual(4.5);
      }
    }
  });

  it("keeps a readable colour as chosen", () => {
    expect(accentFor("#1d4ed8", false).accent).toBe("#1d4ed8");
  });

  it("writes CSS for both themes, and none for anything that is not a colour", () => {
    const css = brandCss("#0f766e");
    expect(css).toContain(":root{--color-accent:");
    expect(css).toContain(`:root[data-theme="dark"]{--color-accent:`);
    expect(brandCss("#0f766e", ".brand-x")).toContain(`:root[data-theme="dark"] .brand-x{`);
    for (const bad of ["", undefined, "red", "#fff", "#12345g", "#000000;}body{display:none"]) expect(brandCss(bad)).toBe("");
    expect(isColor("#AbCdEf")).toBe(true);
  });
});
