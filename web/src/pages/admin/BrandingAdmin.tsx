import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, ApiError, unwrap } from "@/api/client";
import { Button, Field, Input, PageHeader, PageSpinner, Textarea, useToast } from "@/components/ui";
import { ErrorBox } from "@/components/ErrorBox";
import { BrandMark } from "@/features/branding/Brand";
import { brandingQuery, DEFAULT_PRODUCT_NAME, type Branding } from "@/features/branding/api";
import { ColorField, fileBody, LogoField } from "@/features/branding/Fields";
import { SettingsSection } from "@/features/settings/common";
import { isColor } from "@/lib/brand";

/** BrandingAdmin sets the organisation's name, logo, colour and sign-in message. */
export function BrandingAdmin() {
  const qc = useQueryClient();
  const toast = useToast();
  const q = useQuery(brandingQuery);
  const [name, setName] = useState("");
  const [color, setColor] = useState("");
  const [message, setMessage] = useState("");
  useEffect(() => {
    if (!q.data) return;
    setName(q.data.productName === DEFAULT_PRODUCT_NAME ? "" : q.data.productName);
    setColor(q.data.color ?? "");
    setMessage(q.data.loginMessage);
  }, [q.data]);
  const done = (text: string) => (b: Branding) => {
    qc.setQueryData(brandingQuery.queryKey, b);
    toast.success(text);
  };
  const save = useMutation({
    mutationFn: () => unwrap(api.PATCH("/admin/branding", { body: { productName: name.trim(), color, loginMessage: message.trim() } })),
    onSuccess: done("Branding saved"),
  });
  const upload = useMutation({
    mutationFn: (file: File) => unwrap(api.PUT("/admin/branding/logo", fileBody(file))),
    onSuccess: done("Logo updated"),
    onError: toast.error,
  });
  const remove = useMutation({
    mutationFn: () => unwrap(api.DELETE("/admin/branding/logo")),
    onSuccess: done("Logo removed"),
    onError: toast.error,
  });
  if (q.isLoading) return <PageSpinner />;
  if (q.error || !q.data) return <ErrorBox error={q.error ?? new Error("Not available")} />;
  const errs = save.error instanceof ApiError ? save.error.fieldErrors() : {};
  const dirty = name.trim() !== (q.data.productName === DEFAULT_PRODUCT_NAME ? "" : q.data.productName) || color !== (q.data.color ?? "") || message.trim() !== q.data.loginMessage;
  return (
    <div className="flex flex-col gap-5">
      <PageHeader title="Branding" subtitle="Your organisation's name, logo and colour, for everyone who uses this site. Projects can have their own logo and colour in their settings." />
      <SettingsSection title="Logo" description="Shown in the sidebar, on the sign-in page, as the browser tab's icon and at the top of emails.">
        <div className="p-4">
          <LogoField
            label="Logo"
            logoUrl={q.data.logoUrl}
            fallback={<BrandMark size={32} />}
            pending={upload.isPending || remove.isPending}
            onUpload={(f) => upload.mutate(f)}
            onRemove={() => remove.mutate()}
            hint="PNG, JPEG, GIF or WebP, up to 512 KB. A square or wide image on a transparent background works best; it also has to read on the dark theme."
          />
        </div>
      </SettingsSection>
      <SettingsSection title="Name, colour and sign-in message">
        <form
          className="flex flex-col gap-5 p-4"
          onSubmit={(e) => {
            e.preventDefault();
            save.mutate();
          }}
        >
          <Field label="Name" hint={`What this site is called: in the sidebar, the browser tab, the sign-in page and emails. Leave empty for "${DEFAULT_PRODUCT_NAME}".`} error={errs.productName} className="max-w-sm">
            {(id) => <Input id={id} value={name} maxLength={40} placeholder={DEFAULT_PRODUCT_NAME} onChange={(e) => setName(e.target.value)} />}
          </Field>
          <ColorField label="Colour" value={color} onChange={setColor} error={errs.color} hint="Used for buttons, links and highlights, and in emails. Leave empty for the default blue." />
          <Field label="Sign-in message" hint="A line or two under the sign-in form: a welcome, who to ask for access, or a notice your organisation requires." error={errs.loginMessage} className="max-w-xl">
            {(id) => <Textarea id={id} rows={3} maxLength={500} value={message} onChange={(e) => setMessage(e.target.value)} />}
          </Field>
          {save.error && !Object.keys(errs).length ? <ErrorBox error={save.error} /> : null}
          <div>
            <Button type="submit" variant="primary" loading={save.isPending} disabled={!dirty || (color !== "" && !isColor(color))}>
              Save changes
            </Button>
          </div>
        </form>
      </SettingsSection>
    </div>
  );
}
