import { expect, test } from "@playwright/test";
import { api, projectKey, signIn } from "./helpers";

// Archiving a project end to end: archive it from its settings, see it leave the project list
// and read-only everywhere (banner, issue note, no create or edit controls, writes refused),
// find it under Archived, and restore it from there.

test("archive a project, browse it read-only, restore it", async ({ page }) => {
  await signIn(page, "e2e-admin@example.com", "E2E Admin");
  const a = api(page.request);
  const key = projectKey("ARC");
  const name = `Archive ${key}`;
  await a.post("/projects", { key, name, template: "kanban" });
  const issue = await a.post("/issues", { projectKey: key, typeKey: "task", summary: "Write the handover notes" });

  // Archive it from General settings; the dialog says what that means.
  await page.goto(`/projects/${key}/settings`);
  await page.getByRole("button", { name: "Archive project" }).click();
  const dialog = page.getByRole("dialog", { name: `Archive ${name}?` });
  await expect(dialog.getByText("Its help centre takes no new requests, replies or approvals.")).toBeVisible();
  await dialog.getByRole("button", { name: "Archive project" }).click();
  await expect(page.getByText(`Archived ${name}`)).toBeVisible();

  // Settings shrink to General, with Restore and Delete.
  await expect(page.getByText("This project is archived: its settings can't change until it's restored.")).toBeVisible();
  await expect(page.getByRole("button", { name: "Restore project" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Delete project" })).toBeVisible();
  await page.goto(`/projects/${key}/settings/workflows`);
  await expect(page.getByText("This project is archived", { exact: true })).toBeVisible();

  // The project's pages stay readable, under a banner, with nothing to create or edit.
  await page.goto(`/projects/${key}/board`);
  await expect(page.getByText("This project is archived.")).toBeVisible();
  await expect(page.getByText("Write the handover notes")).toBeVisible();
  await page.goto(`/projects/${key}/issues`);
  await expect(page.getByRole("link", { name: issue.key })).toBeVisible();
  await page.goto(`/browse/${issue.key}`);
  await expect(page.getByText(`${name} is archived, so this issue is read-only.`)).toBeVisible();
  await expect(page.getByRole("button", { name: "Link issue" })).toHaveCount(0);

  // Changes are refused with a 409 that names the way out.
  const res = await page.request.patch(`/api/v1/issues/${issue.key}`, { data: { summary: "Changed" }, headers: { "X-Requested-With": "e2e" } });
  expect(res.status()).toBe(409);
  expect((await res.json()).code).toBe("project_archived");

  // It leaves the project list and shows under Archived, with who archived it.
  await page.goto("/projects");
  await expect(page.getByRole("link", { name: name })).toHaveCount(0);
  await page.getByRole("link", { name: "Archived", exact: true }).click();
  await expect(page).toHaveURL(/show=archived/);
  const row = page.getByRole("row", { name: new RegExp(name) });
  await expect(row.getByText(/by E2E Admin/)).toBeVisible();

  // Restore it from the list: it's back among the active projects and editable again.
  await row.getByRole("button", { name: `Restore ${name}` }).click();
  await expect(page.getByText(`Restored ${name}`)).toBeVisible();
  await expect(page.getByRole("row", { name: new RegExp(name) })).toHaveCount(0);
  await page.getByRole("link", { name: "Active", exact: true }).click();
  await expect(page.getByRole("link", { name }).first()).toBeVisible();
  await page.goto(`/projects/${key}/board`);
  await expect(page.getByText("Write the handover notes")).toBeVisible();
  await expect(page.getByText("This project is archived.")).toHaveCount(0);
  const project = await a.get(`/projects/${key}`);
  expect(project.archivedAt).toBeUndefined();
});
