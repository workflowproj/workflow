import { useId, useRef, type ReactNode } from "react";
import { ImageUp, Trash2 } from "lucide-react";
import { Button, Input } from "@/components/ui";
import { accentFor, isColor } from "@/lib/brand";

const DEFAULT_COLOR = "#2563eb";

/**
 * ColorField picks a brand colour: a swatch picker, the #rrggbb value, and a preview of the
 * colour as it will really be used on light and dark backgrounds (it is adjusted where it
 * would be hard to read). An empty value is "the default".
 */
export function ColorField({ label, value, onChange, hint, error }: { label: string; value: string; onChange: (v: string) => void; hint?: ReactNode; error?: string }) {
  const id = useId();
  const valid = value === "" || isColor(value);
  const shown = isColor(value) ? value.toLowerCase() : DEFAULT_COLOR;
  return (
    <div className="flex flex-col gap-1.5">
      <label htmlFor={id} className="text-[13px] font-medium">
        {label}
      </label>
      <div className="flex flex-wrap items-center gap-2">
        <input
          type="color"
          aria-label={`${label}: pick a colour`}
          value={shown}
          onChange={(e) => onChange(e.target.value)}
          className="h-9 w-11 cursor-pointer rounded-md border border-line bg-surface p-1 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
        />
        <Input id={id} value={value} onChange={(e) => onChange(e.target.value.trim())} placeholder="Default" className="w-32 font-mono" aria-invalid={!valid || !!error} aria-describedby={`${id}-hint`} />
        {value !== "" && (
          <Button size="sm" variant="ghost" onClick={() => onChange("")}>
            Use the default
          </Button>
        )}
      </div>
      <p id={`${id}-hint`} className={!valid || error ? "text-xs text-danger" : "text-xs text-muted"}>
        {error ?? (valid ? hint : "Write a colour as #rrggbb, like #0f766e.")}
      </p>
      {valid && value !== "" && <ColorPreview color={shown} />}
    </div>
  );
}

/** ColorPreview shows a button and a link in the colour, on the light and the dark theme. */
function ColorPreview({ color }: { color: string }) {
  const adjusted = accentFor(color, false).accent !== color || accentFor(color, true).accent !== color;
  return (
    <div className="flex flex-col gap-1.5">
      <div className="flex flex-wrap gap-2" aria-hidden>
        {[false, true].map((dark) => {
          const a = accentFor(color, dark);
          return (
            <div key={String(dark)} style={{ background: dark ? "#171a20" : "#ffffff", borderColor: dark ? "#2a2f39" : "#e2e5eb" }} className="flex items-center gap-3 rounded-md border px-3 py-2">
              <span style={{ background: a.accent, color: a.ink }} className="rounded-md px-3 py-1.5 text-[13px] font-medium">
                Button
              </span>
              <span style={{ color: a.accent }} className="text-[13px] font-medium underline">
                Link
              </span>
              <span style={{ background: a.soft, color: a.accent }} className="rounded px-2 py-1 text-[13px] font-medium">
                Selected
              </span>
            </div>
          );
        })}
      </div>
      <p className="text-xs text-muted">
        {adjusted ? "Shown as it will be used: the colour is darkened or lightened a little where it would be hard to read." : "Shown as it will be used, in the light and the dark theme."}
      </p>
    </div>
  );
}

/** LogoField shows the current logo (or what stands in for it) with upload and remove. */
export function LogoField({
  label,
  logoUrl,
  fallback,
  onUpload,
  onRemove,
  pending,
  hint,
}: {
  label: string;
  logoUrl?: string;
  fallback: ReactNode;
  onUpload: (file: File) => void;
  onRemove: () => void;
  pending?: boolean;
  hint?: ReactNode;
}) {
  const input = useRef<HTMLInputElement>(null);
  return (
    <div className="flex flex-col gap-1.5">
      <span className="text-[13px] font-medium">{label}</span>
      <div className="flex flex-wrap items-center gap-3">
        <span className="flex h-14 min-w-14 items-center justify-center rounded-md border border-line bg-surface-2 px-2">
          {logoUrl ? <img src={logoUrl} alt={`Current ${label.toLowerCase()}`} className="max-h-10 max-w-40 object-contain" /> : fallback}
        </span>
        <input
          ref={input}
          type="file"
          accept="image/png,image/jpeg,image/gif,image/webp"
          className="sr-only"
          aria-label={`${label}: choose an image`}
          tabIndex={-1}
          onChange={(e) => {
            const f = e.target.files?.[0];
            if (f) onUpload(f);
            e.target.value = "";
          }}
        />
        <Button size="sm" icon={<ImageUp className="size-3.5" />} loading={pending} onClick={() => input.current?.click()}>
          {logoUrl ? "Replace" : "Upload"}
        </Button>
        {logoUrl && (
          <Button size="sm" variant="ghost" icon={<Trash2 className="size-3.5" />} disabled={pending} onClick={onRemove}>
            Remove
          </Button>
        )}
      </div>
      <p className="text-xs text-muted">{hint ?? "PNG, JPEG, GIF or WebP, up to 512 KB."}</p>
    </div>
  );
}

/** fileBody is how the API client sends one uploaded file. */
export function fileBody(file: File) {
  return {
    body: { file: file as unknown as string },
    bodySerializer: () => {
      const fd = new FormData();
      fd.append("file", file, file.name);
      return fd;
    },
  };
}
