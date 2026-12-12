import { useState } from "react";
import { getRouteApi, Link, useNavigate } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { KeySquare, Plus } from "lucide-react";
import { hasPermission, useProject } from "@/api/queries";
import { Button, EmptyState, PageHeader, PageSpinner } from "@/components/ui";
import { ErrorBox } from "@/components/ErrorBox";
import { projectLicencesQuery } from "@/features/licences/api";
import { LicenceDialog } from "@/features/licences/LicenceDialog";
import { LicenceDrawer } from "@/features/licences/LicenceDrawer";
import { LicenceRegister, type RegisterView } from "@/features/licences/LicenceRegister";

const route = getRouteApi("/app/projects/$projectKey/licences");

/** LicencesPage is a project's software licence register: what is paid for, who uses it, when it renews. */
export function LicencesPage() {
  const { projectKey } = route.useParams();
  const search = route.useSearch();
  const navigate = useNavigate({ from: "/projects/$projectKey/licences" });
  const { data: project } = useProject(projectKey);
  const { data, isLoading, error } = useQuery(projectLicencesQuery(projectKey));
  const [adding, setAdding] = useState(false);
  const [view, setView] = useState<RegisterView>({});
  const canManage = !!project && hasPermission(project, "licence.manage");
  const open = (licence?: string) => navigate({ search: (prev) => ({ ...prev, licence }), replace: true });

  if (isLoading) return <PageSpinner />;
  if (error || !data)
    return (
      <div className="p-6">
        <ErrorBox error={error ?? new Error("Licences not found")} />
      </div>
    );
  const add = canManage && (
    <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setAdding(true)}>
      Add licence
    </Button>
  );
  return (
    <div className="mx-auto flex max-w-7xl flex-col p-4 md:p-6">
      <PageHeader
        title="Licences"
        subtitle="Software this project pays for: seats, costs and renewals."
        actions={
          <>
            <Link to="/licences" className="text-[13px] text-accent hover:underline">
              All projects
            </Link>
            {add}
          </>
        }
      />
      <LicenceRegister
        items={data.items}
        view={view}
        onView={(next) => setView((v) => ({ ...v, ...next }))}
        onOpen={(l) => open(l.id)}
        empty={
          <EmptyState
            icon={<KeySquare className="size-8" />}
            title="No licences yet"
            body={canManage ? "Add the software this project pays for to see what it costs, who holds the seats and when it renews." : "Nothing has been added to this project's register. People who manage licences can add them."}
            action={add || undefined}
          />
        }
      />
      {adding && <LicenceDialog projectKey={projectKey} defaultCurrency={data.items[0]?.currency} onClose={() => setAdding(false)} onSaved={(l) => open(l.id)} />}
      {search.licence && <LicenceDrawer id={search.licence} onClose={() => open(undefined)} />}
    </div>
  );
}
