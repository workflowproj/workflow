import { queryOptions, useQuery } from "@tanstack/react-query";
import { api, unwrap, type Schemas } from "@/api/client";

export type Branding = Schemas["Branding"];

/** The organisation's name, logo, colour and sign-in message; readable signed out. */
export const brandingQuery = queryOptions({
  queryKey: ["branding"],
  queryFn: () => unwrap(api.GET("/branding")),
  staleTime: 5 * 60_000,
});

export const DEFAULT_PRODUCT_NAME = "Workflow";

/** useBrand is the organisation's branding, with the defaults until it has loaded. */
export function useBrand(): Branding {
  const { data } = useQuery(brandingQuery);
  return data ?? { productName: cachedName() ?? DEFAULT_PRODUCT_NAME, loginMessage: "" };
}

// The last seen brand is kept so that the next visit starts in the right colours and name
// (public/theme-init.js applies the CSS before the app loads).
export const BRAND_CSS_KEY = "wfm.brand.css";
const BRAND_NAME_KEY = "wfm.brand.name";

function cachedName() {
  try {
    return localStorage.getItem(BRAND_NAME_KEY);
  } catch {
    return null;
  }
}

export function rememberBrand(css: string, name: string) {
  try {
    if (css) localStorage.setItem(BRAND_CSS_KEY, css);
    else localStorage.removeItem(BRAND_CSS_KEY);
    if (name !== DEFAULT_PRODUCT_NAME) localStorage.setItem(BRAND_NAME_KEY, name);
    else localStorage.removeItem(BRAND_NAME_KEY);
  } catch {
    // Private browsing: the brand simply loads a moment later next time.
  }
}
