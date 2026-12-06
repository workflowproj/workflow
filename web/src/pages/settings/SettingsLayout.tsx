import { getRouteApi, Link, Outlet, useMatchRoute } from "@tanstack/react-router";
import { Bot, CalendarClock, FolderGit2, GitBranch, Inbox, KanbanSquare, Layers, LifeBuoy, ListFilter, MessagesSquare, Network, Package, Settings, Users, Webhook } from "lucide-react";
import { hasPermission, useProject } from "@/api/queries";
import { EmptyState } from "@/components/ui";

const route = getRouteApi("/app/projects/$projectKey/settings");

const sections = [
  { label: "General", to: "/projects/$projectKey/settings" as const, exact: true, icon: Settings },
  { label: "Members", to: "/projects/$projectKey/settings/members" as const, icon: Users },
  { label: "Issue types", to: "/projects/$projectKey/settings/issue-types" as const, icon: Layers },
  { label: "Workflows", to: "/projects/$projectKey/settings/workflows" as const, icon: GitBranch },
  { label: "Boards", to: "/projects/$projectKey/settings/boards" as const, icon: KanbanSquare },
  { label: "Repositories", to: "/projects/$projectKey/settings/repositories" as const, icon: FolderGit2, team: true },
  { label: "Releases", to: "/projects/$projectKey/settings/releases" as const, icon: Package, software: true, team: true },
  { label: "Automation", to: "/projects/$projectKey/settings/automation" as const, icon: Bot },
  { label: "Chat", to: "/projects/$projectKey/settings/chat" as const, icon: MessagesSquare },
  { label: "Webhooks", to: "/projects/$projectKey/settings/webhooks" as const, icon: Webhook },
];

// Service projects also configure their help centre, request types, queues and SLAs.
const serviceSections = [
  { label: "Help centre", to: "/projects/$projectKey/settings/portal" as const, icon: LifeBuoy },
  { label: "Request types", to: "/projects/$projectKey/settings/request-types" as const, icon: Inbox },
  { label: "Queues", to: "/projects/$projectKey/settings/queues" as const, icon: ListFilter },
  { label: "SLAs", to: "/projects/$projectKey/settings/slas" as const, icon: CalendarClock },
];

// Programmes choose their team projects; they have no repositories or releases of their own.
const programmeSections = [{ label: "Teams", to: "/projects/$projectKey/settings/teams" as const, icon: Network }];

function sectionsFor(template: string | undefined) {
  if (template === "service") return [sections[0], ...serviceSections, ...sections.slice(1).filter((s) => !("software" in s))];
  if (template === "programme") return [sections[0], ...programmeSections, ...sections.slice(1).filter((s) => !("team" in s))];
  return sections;
}

export function SettingsLayout() {
  const { projectKey } = route.useParams();
  const { data: project } = useProject(projectKey);
  const matchRoute = useMatchRoute();
  if (project && !hasPermission(project, "project.admin") && !project.canRestore) {
    return <EmptyState title="Project administrators only" body="You need the project admin permission to change these settings." />;
  }
  // An archived project's other settings can't change: General shows how to restore or delete it.
  const archived = !!project?.archivedAt;
  // The workflow editor needs the whole width for its canvas; it has its own breadcrumb back.
  if (matchRoute({ to: "/projects/$projectKey/settings/workflows/$workflowId" })) {
    return (
      <div className="p-6">
        <Outlet />
      </div>
    );
  }
  return (
    <div className="flex flex-col gap-6 p-6 md:flex-row">
      <nav aria-label="Project settings" className="flex shrink-0 gap-1 overflow-x-auto md:w-48 md:flex-col">
        {(archived ? sections.slice(0, 1) : sectionsFor(project?.template)).map((s) => (
          <Link
            key={s.to}
            to={s.to}
            params={{ projectKey }}
            activeOptions={{ exact: ("exact" in s && s.exact) || false }}
            className="flex items-center gap-2 rounded-md px-3 py-1.5 text-sm whitespace-nowrap text-muted hover:bg-surface-2 hover:text-ink"
            activeProps={{ className: "!bg-accent-soft !text-accent font-medium" }}
          >
            <s.icon className="size-4 shrink-0" aria-hidden />
            {s.label}
          </Link>
        ))}
      </nav>
      <div className="min-w-0 flex-1">
        {archived && !matchRoute({ to: "/projects/$projectKey/settings", params: { projectKey } }) ? (
          <EmptyState
            title="This project is archived"
            body="Its settings can't change while it's archived. Restore it from General to change them."
            action={
              <Link to="/projects/$projectKey/settings" params={{ projectKey }} className="text-sm font-medium text-accent hover:underline">
                Go to General
              </Link>
            }
          />
        ) : (
          <Outlet />
        )}
      </div>
    </div>
  );
}
