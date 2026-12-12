import { expect, test } from "@playwright/test";
import { api, projectKey, signIn } from "./helpers";

// A service desk for an HR team: the new-project dialog offers starters, the HR one brings HR
// request types and calls the people it supports employees, and the wording is a setting.

test("HR service desk: starter, request types and wording", async ({ page }) => {
  const key = projectKey("HR");
  await signIn(page, "e2e-admin@example.com", "E2E Admin");

  await page.goto("/projects");
  await page.getByRole("button", { name: "New project" }).first().click();
  const create = page.getByRole("dialog", { name: "New project" });
  await create.getByLabel("Name").fill(`People ${key}`);
  await create.getByLabel("Key").fill(key);
  await create.getByRole("button", { name: /Service desk/ }).click();
  // The IT starter is the default; choose HR.
  await expect(create.getByRole("button", { name: /IT help desk/ })).toHaveAttribute("aria-pressed", "true");
  await create.getByRole("button", { name: /HR service desk/ }).click();
  await create.getByRole("button", { name: "Create project" }).click();
  await expect(page).toHaveURL(new RegExp(`/projects/${key}/queues`));

  // Employees, not customers; a queue for requests waiting on them.
  await expect(page.getByRole("link", { name: "Employees" })).toBeVisible();
  await expect(page.getByRole("link", { name: "Customers" })).toHaveCount(0);
  await expect(page.getByRole("navigation", { name: "Queues" }).getByRole("button", { name: /^Waiting for requester/ })).toBeVisible();

  // HR request types, with the new icons.
  await page.goto(`/projects/${key}/settings/request-types`);
  for (const name of ["Ask HR a question", "Leave or absence", "Change my details", "Request a letter", "New starter or leaver", "Raise a concern"]) {
    await expect(page.getByText(name).first()).toBeVisible();
  }

  // A request, raised in the help centre by a member of the project; the agent replies to the employee.
  const a = api(page.request);
  const types: { id: string; name: string }[] = await a.get(`/projects/${key}/request-types`);
  const leave = types.find((t) => t.name === "Leave or absence")!;
  const r = await a.post(`/portal/projects/${key}/requests`, { requestTypeId: leave.id, values: { summary: "Parental leave from March" } });
  await page.goto(`/browse/${r.key}`);
  await expect(page.getByRole("button", { name: "Reply to employee" })).toBeVisible();
  await page.getByRole("button", { name: "Reply to employee" }).click();
  await expect(page.getByRole("radio", { name: "Reply to employee" })).toBeChecked();

  // "Raise a concern" is confidential: its creator is the only agent, and a request says so.
  const concernRow = page.getByRole("listitem").filter({ hasText: "Raise a concern" });
  await page.goto(`/projects/${key}/settings/request-types`);
  await expect(concernRow.getByText("Confidential")).toBeVisible();
  await concernRow.getByRole("button", { name: /Edit/ }).click();
  const edit = page.getByRole("dialog");
  await expect(edit.getByRole("switch", { name: "Only named agents see these requests" })).toBeChecked();
  await expect(edit.getByRole("button", { name: "Remove E2E Admin" })).toBeVisible();
  await page.keyboard.press("Escape");
  const concern = types.find((t) => t.name === "Raise a concern")!;
  const c = await a.post(`/portal/projects/${key}/requests`, { requestTypeId: concern.id, values: { summary: "Something is wrong", description: "Details" } });
  await page.goto(`/browse/${c.key}`);
  await expect(page.getByText("Only this request type's agents see it.")).toBeVisible();

  // The wording is a setting of the help centre.
  await page.goto(`/projects/${key}/settings/portal`);
  await page.getByLabel("The people you support are called").selectOption("colleague");
  await page.getByRole("button", { name: "Save changes" }).first().click();
  await expect(page.getByText("Help centre saved")).toBeVisible();
  await expect(page.getByRole("link", { name: "Colleagues" })).toBeVisible();
});
