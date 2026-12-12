// A brand colour, made usable. The colour an organisation (or a project) chooses is used as
// chosen where it is readable, and moved towards black (light theme) or white (dark theme)
// just far enough where it is not: 4.5:1 as text on the surface and on its own soft tint,
// which is also what the text on a button of that colour then has. The server does the same
// sums for emails in internal/branding/color.go; keep the two alike.

type RGB = [number, number, number];

const LIGHT = { surface: "#ffffff", ink: "#ffffff", toward: "#000000" };
const DARK = { surface: "#171a20", ink: "#0b1020", toward: "#ffffff" };
const MIN_CONTRAST = 4.5;

export const isColor = (v: string) => /^#[0-9a-f]{6}$/i.test(v);

function parse(hex: string): RGB {
  const v = parseInt(hex.slice(1), 16);
  return [(v >> 16) & 0xff, (v >> 8) & 0xff, v & 0xff];
}

function hex(c: RGB) {
  return "#" + c.map((v) => Math.round(v).toString(16).padStart(2, "0")).join("");
}

function luminance(c: RGB) {
  const f = (v: number) => {
    v /= 255;
    return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * f(c[0]) + 0.7152 * f(c[1]) + 0.0722 * f(c[2]);
}

/** contrast is the WCAG contrast ratio of two colours. */
export function contrast(a: string, b: string) {
  const [la, lb] = [luminance(parse(a)), luminance(parse(b))].sort((x, y) => y - x);
  return (la + 0.05) / (lb + 0.05);
}

function mix(a: RGB, b: RGB, t: number): RGB {
  return [a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t, a[2] + (b[2] - a[2]) * t];
}

export type Accent = { accent: string; hover: string; soft: string; ink: string };

/** accentFor derives the accent colours of one theme from a brand colour. */
export function accentFor(color: string, dark: boolean): Accent {
  const t = dark ? DARK : LIGHT;
  const base = parse(color);
  const surface = parse(t.surface);
  const toward = parse(t.toward);
  const softOf = (c: RGB) => mix(surface, c, dark ? 0.2 : 0.08);
  let accent = toward;
  for (let step = 0; step <= 50; step++) {
    const c = mix(base, toward, step / 50);
    const h = hex(c);
    if (contrast(h, t.surface) >= MIN_CONTRAST && contrast(h, hex(softOf(c))) >= MIN_CONTRAST && contrast(h, t.ink) >= MIN_CONTRAST) {
      accent = c;
      break;
    }
  }
  return { accent: hex(accent), hover: hex(mix(accent, toward, 0.14)), soft: hex(softOf(accent)), ink: t.ink };
}

function vars(a: Accent) {
  return `--color-accent:${a.accent};--color-accent-hover:${a.hover};--color-accent-soft:${a.soft};--color-accent-ink:${a.ink};`;
}

/**
 * brandCss is the style sheet that gives `scope` (":root" for the whole application, a class
 * for part of a page) a brand colour in both themes. An invalid colour gives no CSS at all,
 * so nothing but a checked #rrggbb ever reaches a style element.
 */
export function brandCss(color: string | undefined | null, scope = ":root") {
  if (!color || !isColor(color)) return "";
  const darkScope = scope === ":root" ? `:root[data-theme="dark"]` : `:root[data-theme="dark"] ${scope}`;
  return `${scope}{${vars(accentFor(color, false))}}${darkScope}{${vars(accentFor(color, true))}}`;
}
