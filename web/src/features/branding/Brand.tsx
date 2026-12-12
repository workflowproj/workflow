import { useEffect, useId, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { FolderKanban } from "lucide-react";
import { brandCss } from "@/lib/brand";
import { cn } from "@/lib/cn";
import { brandingQuery, rememberBrand, useBrand } from "./api";

const STYLE_ID = "wfm-brand";

/**
 * BrandStyle gives the whole application the organisation's colour, name (the browser tab)
 * and logo (the tab's icon). It renders nothing.
 */
export function BrandStyle() {
  const { data } = useQuery(brandingQuery);
  useEffect(() => {
    if (!data) return;
    const css = brandCss(data.color);
    let el = document.getElementById(STYLE_ID) as HTMLStyleElement | null;
    if (!el) {
      el = document.createElement("style");
      el.id = STYLE_ID;
      document.head.appendChild(el);
    }
    el.textContent = css;
    document.title = data.productName;
    const icon = document.querySelector<HTMLLinkElement>('link[rel="icon"]');
    if (icon) {
      if (data.logoUrl) {
        icon.removeAttribute("type");
        icon.href = data.logoUrl;
      } else {
        icon.type = "image/svg+xml";
        icon.href = "/favicon.svg";
      }
    }
    rememberBrand(css, data.productName);
  }, [data]);
  return null;
}

/**
 * BrandMark is the organisation's logo, or the default mark on the brand colour. `size` is
 * its height in pixels; a logo keeps its proportions up to twice as wide.
 */
export function BrandMark({ size = 24, className }: { size?: number; className?: string }) {
  const brand = useBrand();
  if (brand.logoUrl) {
    return <img src={brand.logoUrl} alt="" style={{ height: size, maxWidth: size * 4 }} className={cn("w-auto shrink-0 object-contain", className)} />;
  }
  return (
    <span style={{ width: size, height: size }} className={cn("flex shrink-0 items-center justify-center rounded-md bg-accent text-accent-ink", className)}>
      <FolderKanban style={{ width: size * 0.58, height: size * 0.58 }} />
    </span>
  );
}

/**
 * BrandScope gives part of a page (a service desk's help centre) its own colour over the
 * organisation's; without a colour it changes nothing.
 */
export function BrandScope({ color, className, children }: { color?: string | null; className?: string; children: ReactNode }) {
  const scope = "brand-" + useId().replace(/[^a-zA-Z0-9]/g, "");
  const css = brandCss(color, "." + scope);
  return (
    <div className={cn(css && scope, className)}>
      {css && <style>{css}</style>}
      {children}
    </div>
  );
}
