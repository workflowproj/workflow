import { getRouteApi, Link, useNavigate } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { Download, KeySquare } from "lucide-react";
import { useMe } from "@/api/queries";
import { Checkbox, EmptyState, PageHeader, PageSpinner } from "@/components/ui";
import { ErrorBox } from "@/components/ErrorBox";
import { allLicencesQuery } from "@/features/licences/api";
import { LicenceDrawer } from "@/features/licences/LicenceDrawer";
import { LicenceRegister, type RegisterView } from "@/features/licences/LicenceRegister";
import { RENEWAL_WINDOW } from "@/features/licences/model";

const route = getRouteApi("/app/licences");

/** exportUrl is the CSV of what the filters show (the search box and "active or trial" are not server filters). */
function exportUrl(view: RegisterView, holderId?: string) {
  const q = new URLSearchParams();
  if (view.project) q.set("projects", view.project);
  if (view.status && view.status !== "live") q.set("status", view.status);
  if (view.model) q.set("model", view.model);
  if (view.vendor) q.set("vendor", view.vendor);
  if (view.renewing) q.set("renewingWithin", String(RENEWAL_WINDOW));
  if (holderId) q.set("holderId", holderId);
  const s = q.toString();
  return `/api/v1/licences/export${s ? `?${s}` : ""}`;
}

/**
 * LicencesPage lists the licences of every project the viewer can browse that keeps a register,
 * with totals per currency, filters, grouping and a CSV export.
 */
export function LicencesPage() {
  const search = route.useSearch();
  const navigate = useNavigate({ from: "/licences" });
  const { data: me } = useMe();
  const holderId = search.mine ? me?.id : undefined;
  const { data, isLoading, error } = useQuery({ ...allLicencesQuery(holderId), enabled: !search.mine || !!me });
  const go = (next: Partial<typeof search>) => navigate({ search: (prev) => ({ ...prev, ...next }), replace: true });
  const view: RegisterView = { q: search.q, project: search.project, status: search.status, model: search.model, vendor: search.vendor, renewing: search.renewing, group: search.group };

  if (isLoading) return <PageSpinner />;
  if (error || !data)
    return (
      <div className="p-6">
        <ErrorBox error={error ?? new Error("Licences not found")} />
      </div>
    );
  const none = data.projects.length === 0;
  return (
    <div className="mx-auto flex max-w-7xl flex-col p-4 md:p-6">
      <PageHeader
        title="Licences"
        subtitle={none ? "Software licences across your projects." : `Software licences across ${data.projects.length} ${data.projects.length === 1 ? "project" : "projects"}. Costs are totalled per currency.`}
        actions={
          !none && (
            <a
              href={exportUrl(view, holderId)}
              download
              className="inline-flex h-8.5 items-center gap-1.5 rounded-md border border-line-strong bg-surface px-3 text-sm font-medium hover:bg-surface-2"
            >
              <Download aria-hidden className="size-4" /> Export CSV
            </a>
          )
        }
      />
      {none ? (
        <EmptyState
          icon={<KeySquare className="size-8" />}
          title="No project keeps a licence register yet"
          body={
            <>
              A project administrator turns <strong>Licences</strong> on under the project&rsquo;s Settings → General. Its licences then show here for everyone who can see the project.
            </>
          }
          action={
            <Link to="/projects" className="text-sm text-accent hover:underline">
              Go to projects
            </Link>
          }
        />
      ) : (
        <LicenceRegister
          items={data.items}
          view={view}
          onView={go}
          projects={data.projects}
          onOpen={(l) => go({ licence: l.id })}
          extraFilters={<Checkbox label="Seats I hold" checked={!!search.mine} onChange={(e) => go({ mine: e.target.checked || undefined })} className="text-[13px]" />}
          empty={
            <EmptyState
              icon={<KeySquare className="size-8" />}
              title={search.mine ? "You don't hold a seat of any licence" : "No licences yet"}
              body={search.mine ? "Seats assigned to you by name show here." : "Add licences from a project's Licences tab."}
              action={search.mine ? <Checkbox label="Seats I hold" checked onChange={() => go({ mine: undefined })} /> : undefined}
            />
          }
        />
      )}
      {search.licence && <LicenceDrawer id={search.licence} onClose={() => go({ licence: undefined })} />}
    </div>
  );
}
