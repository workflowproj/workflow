import AxeBuilder from "@axe-core/playwright";
import { expect, test, type Page } from "@playwright/test";
import { api, projectKey, run, signIn } from "./helpers";

// Accessibility: every main page (the admin pages need the first user, an organisation admin), in light and dark mode, has no serious or critical axe
// violations against WCAG 2.1 A/AA. Less severe findings are printed for follow-up.

async function audit(page: Page, name: string) {
  // Let data load and animations settle before scanning.
  await page.waitForLoadState("networkidle");
  const results = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa"]).analyze();
  const blocking = results.violations.filter((v) => v.impact === "serious" || v.impact === "critical");
  for (const v of results.violations.filter((x) => !blocking.includes(x))) {
    console.log(`[${name}] ${v.impact}: ${v.id} (${v.nodes.length}) ${v.help}`);
  }
  const summary = blocking.map(
    (v) => `${v.id} (${v.impact}): ${v.help}\n${v.nodes.slice(0, 4).map((n) => `  ${n.target.join(" ")} — ${(n.failureSummary ?? "").split("\n").slice(1).join(" ").trim()}`).join("\n")}`,
  );
  expect.soft(summary, `${name}: accessibility violations`).toEqual([]);
}

test("accessibility: main pages in light and dark mode", async ({ page, browser }) => {
  test.setTimeout(360_000);
  // The sign-in page, signed out.
  const ctx = await browser.newContext();
  const anon = await ctx.newPage();
  await anon.goto("/login");
  await audit(anon, "login");
  await anon.goto("/forgot-password");
  await expect(anon.getByRole("heading", { name: "Reset your password" })).toBeVisible();
  await audit(anon, "forgot password");
  await ctx.close();

  await signIn(page, "e2e-admin@example.com", "E2E Admin");
  const a = api(page.request);
  const key = projectKey("AX");
  await a.post("/projects", { key, name: `Accessible ${key}`, template: "scrum" });
  // A release with published notes, overdue so its readiness has warnings to show.
  const yesterday = new Date(Date.now() - 86_400_000).toISOString().slice(0, 10);
  const release = await a.post(`/projects/${key}/releases`, { name: "1.0", description: "The first one", releaseDate: yesterday, notes: "## Features\n\n- Pay by card", notesPublished: true });
  const epic = await a.post("/issues", { projectKey: key, typeKey: "epic", summary: "Checkout" });
  const story = await a.post("/issues", { projectKey: key, typeKey: "story", summary: "Pay by card", parentKey: epic.key, storyPoints: 3, releaseIds: [release.id] });
  await a.post(`/issues/${story.key}/comments`, { body: "Looks **good**" });
  // The risk register and decision log (Scrum projects keep them).
  const risk = await a.post("/issues", { projectKey: key, typeKey: "risk", summary: "Card scheme fees rise", fields: { risk_likelihood: 4, risk_impact: 5, risk_response: "Reduce", risk_mitigation: "Negotiate a cap." } });
  await a.post(`/issues/${story.key}/links`, { type: "mitigates", targetKey: risk.key });
  await a.post("/issues", { projectKey: key, typeKey: "risk", summary: "Office move delays", fields: { risk_likelihood: 1, risk_impact: 2 } });
  const decision = await a.post("/issues", { projectKey: key, typeKey: "decision", summary: "Take cards through one provider", fields: { decision_context: "Two providers double the work.", decision_outcome: "One provider." } });
  await a.post(`/issues/${decision.key}/transitions`, { transitionId: "accept" });
  const dashboard = await a.post("/dashboards", {
    name: `Accessible ${key}`,
    gadgets: [
      { id: "s", type: "stat", width: 1, config: { projectKeys: [key], stat: "open" } },
      { id: "b", type: "breakdown", width: 1, config: { projectKeys: [key], by: "status" } },
      { id: "l", type: "issue_list", width: 2, config: { projectKeys: [key] } },
    ],
  });
  // A saved timeline of the project.
  const timeline = await a.post("/timeline-views", { name: `Accessible ${key}`, projects: [key] });
  // A programme with the project as a team: an initiative with the project's epic under it, and a
  // cross-team dependency from the programme's action to the story.
  const prog = projectKey("AXPG");
  await a.post("/projects", { key: prog, name: `Programme ${prog}`, template: "programme" });
  await a.post(`/projects/${prog}/programme/teams`, { projectKey: key });
  const initiative = await a.post("/issues", { projectKey: prog, typeKey: "initiative", summary: "Self-serve checkout", dueDate: yesterday });
  await a.patch(`/issues/${epic.key}`, { parentKey: initiative.key });
  const action = await a.post("/issues", { projectKey: prog, typeKey: "action", summary: "Agree the card provider" });
  await a.post(`/issues/${action.key}/links`, { type: "blocks", targetKey: story.key });
  // A service desk with a request (a reply to the customer and an internal note) and one waiting for the admin's approval.
  const sd = projectKey("AXSD");
  await a.post("/projects", { key: sd, name: `Help ${sd}`, template: "service" });
  const me = await a.get("/me");
  // A licence register: a named licence with a seat holder, a key, a comment, a file and a renewal coming up.
  await a.patch(`/projects/${key}`, { licences: true });
  const soon = new Date(Date.now() + 20 * 24 * 60 * 60 * 1000).toISOString().slice(0, 10);
  const licence = await a.post(`/projects/${key}/licences`, {
    name: "Editor Pro", vendor: "Acme", seatsPurchased: 3, cost: 10, currency: "GBP", costBasis: "per_seat", billingPeriod: "monthly",
    ownerId: me.id, renewalDate: soon, autoRenew: true, noticeDays: 14, key: "AAAA-BBBB-CCCC-DDDD", notes: "Renew with the **design** team.",
  });
  await a.post(`/licences/${licence.id}/seats`, { userId: me.id });
  await a.post(`/licences/${licence.id}/comments`, { body: "Renew for **another** year?" });
  await page.request.post(`/api/v1/licences/${licence.id}/attachments`, {
    headers: { "X-Requested-With": "e2e" },
    multipart: { file: { name: "contract.txt", mimeType: "text/plain", buffer: Buffer.from("Terms") } },
  });
  await a.post(`/projects/${key}/licences`, { name: "CAD Suite", model: "floating", seatsPurchased: 20, seatsInUse: 15, cost: 5000, currency: "EUR", costBasis: "total", status: "trial" });
  // A comment with a mention (of yourself, so nobody is notified).
  await a.post(`/issues/${story.key}/comments`, { body: `Thanks [@${me.displayName}](mention:${me.id})` });
  const types: { id: string; name: string; description: string; icon: string; issueType: { key: string }; group: string; position: number; fields: { field: string; label: string; required: boolean }[] }[] =
    await a.get(`/projects/${sd}/request-types`);
  const help = types.find((t) => t.name === "Get IT help")!;
  const hardware = types.find((t) => t.name === "Request new hardware")!;
  const request = await a.post(`/portal/projects/${sd}/requests`, { requestTypeId: help.id, values: { summary: "The printer is jammed", description: "Paper stuck in tray 2." } });
  await a.post(`/issues/${request.key}/comments`, { body: "On my way with a screwdriver.", visibility: "public" });
  await a.post(`/issues/${request.key}/comments`, { body: "Tray 2 roller is worn.", visibility: "internal" });
  const put = await page.request.put(`/api/v1/request-types/${hardware.id}`, {
    headers: { "X-Requested-With": "e2e" },
    data: {
      name: hardware.name,
      description: hardware.description,
      icon: hardware.icon,
      issueTypeKey: hardware.issueType.key,
      group: hardware.group,
      position: hardware.position,
      fields: hardware.fields.map((f) => ({ field: f.field, label: f.label, required: f.required })),
      approval: { mode: "any", approverIds: [me.id], approvedStatus: "Waiting for support", declinedStatus: "Declined" },
    },
  });
  expect(put.ok(), await put.text()).toBeTruthy();
  const pending = await a.post(`/portal/projects/${sd}/requests`, { requestTypeId: hardware.id, values: { summary: "A standing desk" } });
  // An email address, so the help centre settings show the email callout and recent emails.
  await a.patch(`/projects/${sd}/service-desk`, { selfSignup: true, releaseNotesProjectKeys: [key], emailAddress: `${sd.toLowerCase()}@desk.test` });
  // A pale brand colour and a banner: the help centre has to stay readable with it.
  await a.patch(`/projects/${sd}`, { color: "#fde047" });
  await a.patch(`/projects/${sd}/service-desk`, { portalHeading: "How can we help?" });
  // An archived project, and an archived service desk with a request its customer can still read.
  const arch = projectKey("AXAR");
  await a.post("/projects", { key: arch, name: `Archived ${arch}`, template: "kanban" });
  const archIssue = await a.post("/issues", { projectKey: arch, typeKey: "task", summary: "Hand over the keys" });
  await a.post(`/projects/${arch}/archive`);
  const archSd = projectKey("AXAS");
  await a.post("/projects", { key: archSd, name: `Closed desk ${archSd}`, template: "service" });
  const archTypes: { id: string; name: string }[] = await a.get(`/projects/${archSd}/request-types`);
  const closedRequest = await a.post(`/portal/projects/${archSd}/requests`, {
    requestTypeId: archTypes.find((t) => t.name === "Get IT help")!.id,
    values: { summary: "My badge stopped working" },
  });
  await a.post(`/projects/${archSd}/archive`);

  const pages: [string, string][] = [
    ["projects", "/projects"],
    ["board", `/projects/${key}/board`],
    ["backlog", `/projects/${key}/backlog`],
    ["timeline", `/projects/${key}/timeline`],
    ["issues", `/projects/${key}/issues`],
    ["issue", `/browse/${story.key}`],
    ["reports", `/projects/${key}/reports`],
    ["releases", `/projects/${key}/releases`],
    ["release", `/projects/${key}/releases/${release.id}`],
    ["risks", `/projects/${key}/risks`],
    ["risks filtered by a cell", `/projects/${key}/risks?cell=4-5`],
    ["decisions", `/projects/${key}/decisions`],
    ["risk", `/browse/${risk.key}`],
    ["decision", `/browse/${decision.key}`],
    ["issue types settings", `/projects/${key}/settings/issue-types`],
    ["project settings", `/projects/${key}/settings`],
    ["release settings", `/projects/${key}/settings/releases`],
    ["board settings", `/projects/${key}/settings/boards`],
    ["automation", `/projects/${key}/settings/automation`],
    ["search", `/issues?jql=${encodeURIComponent(`project = ${key}`)}`],
    ["dashboards", "/dashboards"],
    ["dashboard", `/dashboards/${dashboard.id}`],
    ["timeline of chosen projects", `/timeline?projects=${key}`],
    ["saved timeline", `/timeline?view=${timeline.id}`],
    ["programme roadmap", `/projects/${prog}/roadmap?done=true`],
    ["programme timeline", `/projects/${prog}/timeline`],
    ["programme dependencies", `/projects/${prog}/dependencies`],
    ["programme reports", `/projects/${prog}/reports`],
    ["programme teams settings", `/projects/${prog}/settings/teams`],
    ["initiative", `/browse/${initiative.key}`],
    ["epic with an initiative", `/browse/${epic.key}`],
    ["profile", "/profile"],
    ["notifications", "/notifications"],
    ["timesheet", "/timesheet"],
    ["licences across projects", "/licences"],
    ["project licences", `/projects/${key}/licences`],
    ["licence drawer", `/projects/${key}/licences?licence=${licence.id}`],
    ["admin users", "/admin/users"],
    ["admin email", "/admin/email"],
    ["admin slack", "/admin/slack"],
    ["admin branding", "/admin/branding"],
    ["admin connected apps", "/admin/connected-apps"],
    ["admin import", "/admin/import"],
    ["queues", `/projects/${sd}/queues`],
    ["queue with an open request", `/projects/${sd}/queues?issue=${request.key}`],
    ["customers", `/projects/${sd}/customers`],
    ["service request", `/browse/${request.key}`],
    ["help centre settings", `/projects/${sd}/settings/portal`],
    ["request types settings", `/projects/${sd}/settings/request-types`],
    ["queues settings", `/projects/${sd}/settings/queues`],
    ["SLA settings", `/projects/${sd}/settings/slas`],
    ["portal home", "/portal"],
    ["portal desk", `/portal/${sd}`],
    ["portal what's new", `/portal/${sd}/whats-new`],
    ["portal form", `/portal/${sd}/new/${help.id}`],
    ["portal requests", "/portal/requests"],
    ["portal request", `/portal/requests/${request.key}?created=true`],
    ["portal approval", `/portal/requests/${pending.key}`],
    ["portal approvals", "/portal/approvals"],
    ["portal profile", "/portal/profile"],
    ["archived projects", "/projects?show=archived"],
    ["archived project board", `/projects/${arch}/board`],
    ["issue in an archived project", `/browse/${archIssue.key}`],
    ["archived project settings", `/projects/${arch}/settings`],
    ["archived project, other settings", `/projects/${arch}/settings/workflows`],
    ["portal request on a closed desk", `/portal/requests/${closedRequest.key}`],
  ];
  for (const theme of ["light", "dark"] as const) {
    await page.evaluate((t) => localStorage.setItem("wfm.theme", t), theme);
    for (const [name, path] of pages) {
      await page.goto(path);
      await audit(page, `${name} (${theme})`);
    }
    // The create dialog preset to a risk.
    await page.goto(`/projects/${key}/risks`);
    await page.getByRole("button", { name: "New risk" }).click();
    await expect(page.getByRole("dialog", { name: "Create issue" })).toBeVisible();
    await audit(page, `new risk dialog (${theme})`);
    // The request type form builder, open.
    await page.goto(`/projects/${sd}/settings/request-types`);
    await page.getByRole("button", { name: `Edit ${hardware.name}` }).click();
    await expect(page.getByRole("dialog", { name: `Edit ${hardware.name}` })).toBeVisible();
    await audit(page, `request type form builder (${theme})`);
    // The Release dialog, with its readiness warnings.
    await page.goto(`/projects/${key}/releases/${release.id}`);
    await page.getByRole("button", { name: "Release", exact: true }).click();
    await expect(page.getByRole("dialog", { name: "Release 1.0" }).getByText(/not done/)).toBeVisible();
    await audit(page, `release dialog (${theme})`);
    // Bulk changes: the bar, the edit dialog and the summary afterwards.
    await page.goto(`/issues?jql=${encodeURIComponent(`project = ${key} ORDER BY key ASC`)}`);
    await page.getByRole("checkbox", { name: `Select ${story.key}`, exact: true }).click();
    const bulkBar = page.getByRole("region", { name: "Bulk changes" });
    await expect(bulkBar.getByText("1 issue selected")).toBeVisible();
    await audit(page, `bulk bar (${theme})`);
    await bulkBar.getByRole("button", { name: "Edit" }).click();
    const bulkEdit = page.getByRole("dialog", { name: "Edit 1 issue" });
    await bulkEdit.getByLabel("Add labels").fill("checked");
    await audit(page, `bulk edit dialog (${theme})`);
    await bulkEdit.getByRole("button", { name: "Edit 1 issue" }).click();
    await expect(page.getByRole("dialog", { name: "Editing issues" }).getByRole("status")).toHaveText("Edited 1 issue.");
    await audit(page, `bulk change summary (${theme})`);
    // The mention list, open in the comment composer.
    await page.goto(`/browse/${story.key}`);
    await page.getByRole("button", { name: "Add a comment…" }).click();
    await page.getByRole("textbox", { name: "Comment" }).pressSequentially("@E2E");
    await expect(page.getByRole("listbox", { name: "People to mention" })).toBeVisible();
    await audit(page, `mention list (${theme})`);
    // The saved timeline's edit dialog.
    await page.goto(`/timeline?view=${timeline.id}`);
    await page.getByRole("button", { name: "Edit", exact: true }).click();
    await expect(page.getByRole("dialog", { name: "Edit timeline" })).toBeVisible();
    await audit(page, `edit timeline dialog (${theme})`);
    // The archive dialog, which lists what archiving does.
    await page.goto(`/projects/${key}/settings`);
    await page.getByRole("button", { name: "Archive project" }).click();
    await expect(page.getByRole("dialog", { name: `Archive Accessible ${key}?` })).toBeVisible();
    await audit(page, `archive dialog (${theme})`);
  }
  // The Timeline page for someone without saved timelines: what timelines are, and the project picker.
  const fresh = await browser.newContext();
  const newcomer = await fresh.newPage();
  await signIn(newcomer, `e2e-a11y-${run.toLowerCase()}@example.com`, "Nia Newcomer");
  // Nia mentions the admin, whose notifications then list it.
  await api(newcomer.request).post(`/issues/${story.key}/comments`, { body: `Over to you [@${me.displayName}](mention:${me.id})` });
  for (const theme of ["light", "dark"] as const) {
    await newcomer.evaluate((t) => localStorage.setItem("wfm.theme", t), theme);
    await newcomer.goto("/timeline");
    await expect(newcomer.getByText("Timelines show a group of projects together")).toBeVisible();
    await audit(newcomer, `timeline without saved timelines (${theme})`);
  }
  await fresh.close();
  for (const theme of ["light", "dark"] as const) {
    await page.evaluate((t) => localStorage.setItem("wfm.theme", t), theme);
    await page.goto("/notifications");
    await expect(page.getByText("Nia Newcomer mentioned you").first()).toBeVisible();
    await audit(page, `notifications with a mention (${theme})`);
  }
  // The help centre's sign-up page, signed out.
  const anonDesk = await browser.newContext();
  const visitor = await anonDesk.newPage();
  for (const theme of ["light", "dark"] as const) {
    await visitor.goto("/login");
    await visitor.evaluate((t) => localStorage.setItem("wfm.theme", t), theme);
    await visitor.goto(`/portal/signup/${sd}`);
    // The form, or (on a server without email, as in development) why sign-up isn't available.
    await expect(visitor.getByRole("heading", { name: /Get help from|Sign-up is not available/ })).toBeVisible();
    await audit(visitor, `portal sign-up (${theme})`);
  }
  await anonDesk.close();
});
