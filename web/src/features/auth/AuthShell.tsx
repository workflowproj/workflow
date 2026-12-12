import type { ReactNode } from "react";
import { BrandMark } from "@/features/branding/Brand";
import { ThemeMenu } from "@/layout/ThemeMenu";

/** AuthShell is the centred card of the signed-out pages (sign in, invitation, reset). */
export function AuthShell({ title, subtitle, children, below }: { title: ReactNode; subtitle?: ReactNode; children: ReactNode; below?: ReactNode }) {
  return (
    <div className="relative flex min-h-full items-center justify-center bg-canvas p-4">
      <div className="absolute top-3 right-3">
        <ThemeMenu />
      </div>
      <div className="w-full max-w-sm py-10">
        <div className="mb-6 flex flex-col items-center gap-3 text-center">
          <BrandMark size={44} className="rounded-xl shadow-sm" />
          <div>
            <h1 className="text-xl font-semibold tracking-tight">{title}</h1>
            {subtitle && <p className="mt-1 text-sm text-muted">{subtitle}</p>}
          </div>
        </div>
        <div className="rounded-lg border border-line bg-surface p-5 shadow-sm">{children}</div>
        {below && <div className="mt-4 text-center text-sm text-muted">{below}</div>}
      </div>
    </div>
  );
}
