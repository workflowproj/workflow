import { expect, test } from "@playwright/test";
import { api, projectKey, signIn } from "./helpers";

// The software licence register: turned on per project, with a view across projects.
// Permissions, validation, reminders and the CSV are covered in internal/integration/licences_test.go.

test("licences: a project's register, seats, the key and the all-projects view", async ({ page }) => {
  await signIn(page, "e2e-admin@example.com", "E2E Admin");
  const key = projectKey("LIC");
  await api(page.request).post("/projects", { key, name: `Licences ${key}`, template: "kanban" });

  // Off by default; a project administrator turns it on in the project's settings.
  await page.goto(`/projects/${key}/settings`);
  await expect(page.getByRole("link", { name: "Licences", exact: true })).toHaveCount(0);
  await page.getByRole("switch", { name: "Licences" }).click();
  await expect(page.getByText("Licences are on: see the Licences tab")).toBeVisible();
  await page.getByRole("navigation").getByRole("link", { name: "Licences", exact: true }).last().click();
  await expect(page).toHaveURL(new RegExp(`/projects/${key}/licences`));
  await expect(page.getByText("No licences yet")).toBeVisible();

  // A licence for named people, priced per seat, with a key.
  await page.getByRole("button", { name: "Add licence" }).first().click();
  const dialog = page.getByRole("dialog", { name: "Add a licence" });
  await dialog.getByLabel("Name").fill("Editor Pro");
  await dialog.getByLabel("Vendor").fill("Acme");
  await dialog.getByLabel("Seats purchased").fill("3");
  await dialog.getByLabel("Cost", { exact: true }).fill("10");
  await dialog.getByLabel("Currency").fill("GBP");
  await dialog.getByLabel("Billed").selectOption("monthly");
  await dialog.getByLabel("Licence key").fill("AAAA-BBBB-CCCC-DDDD");
  await dialog.getByRole("button", { name: "Add licence" }).click();

  // It opens in the drawer: 3 seats × £10 × 12.
  const drawer = page.getByRole("dialog", { name: "Licence Editor Pro" });
  await expect(drawer.getByText("£360.00", { exact: true })).toBeVisible();
  await expect(drawer.getByText("0 used of 3")).toBeVisible();

  // Seats: someone with an account, then someone without.
  await drawer.getByRole("button", { name: "Assign a seat" }).click();
  await drawer.getByRole("button", { name: /Person/ }).click();
  await page.getByPlaceholder("Search people…").fill("e2e-admin@example.com");
  await page.getByRole("button", { name: /e2e-admin@example\.com/ }).click();
  await drawer.getByRole("button", { name: "Assign", exact: true }).click();
  await expect(drawer.getByText("1 used of 3")).toBeVisible();
  await drawer.getByRole("button", { name: "Assign a seat" }).click();
  await drawer.getByLabel("Holder's name").fill("Dana Contractor");
  await drawer.getByRole("button", { name: "Assign", exact: true }).click();
  await expect(drawer.getByText("Dana Contractor")).toBeVisible();
  await expect(drawer.getByText("2 used of 3")).toBeVisible();

  // The key is hidden until revealed.
  await expect(drawer.getByText("AAAA-BBBB-CCCC-DDDD")).toHaveCount(0);
  await drawer.getByRole("button", { name: "Reveal" }).click();
  await expect(drawer.getByText("AAAA-BBBB-CCCC-DDDD")).toBeVisible();
  await drawer.getByRole("button", { name: "Hide" }).click();
  await expect(drawer.getByText("AAAA-BBBB-CCCC-DDDD")).toHaveCount(0);
  await drawer.getByRole("button", { name: "Close" }).click();

  // A floating licence in another currency, through the API.
  await api(page.request).post(`/projects/${key}/licences`, { name: "CAD Suite", vendor: "Draftly", model: "floating", seatsPurchased: 20, seatsInUse: 15, cost: 5000, currency: "EUR", costBasis: "total" });
  await page.reload();
  const row = page.getByRole("row", { name: /Editor Pro/ });
  await expect(row.getByText("2 / 3")).toBeVisible();
  await expect(row.getByText("£360.00")).toBeVisible();
  await expect(page.getByRole("row", { name: /CAD Suite/ }).getByText("15 / 20")).toBeVisible();
  // Totals are per currency: the larger one leads, the other is listed with it.
  await expect(page.getByText("€5,000", { exact: true })).toBeVisible();
  await expect(page.getByText("+ £360")).toBeVisible();

  // Across projects: in the navigation once a project keeps a register.
  await page.getByRole("link", { name: "Licences", exact: true }).first().click();
  await expect(page).toHaveURL(/\/licences$/);
  await page.getByLabel("Project", { exact: true }).selectOption(key);
  await expect(page.getByRole("row", { name: /Editor Pro/ })).toBeVisible();
  await expect(page.getByRole("row", { name: /CAD Suite/ })).toBeVisible();
  await page.getByLabel("Seats I hold").check();
  await expect(page.getByRole("row", { name: /CAD Suite/ })).toHaveCount(0);
  await expect(page.getByRole("row", { name: /Editor Pro/ })).toBeVisible();
  await page.getByLabel("Seats I hold").uncheck();
  await page.getByLabel("Group by").selectOption("vendor");
  await expect(page.getByRole("rowgroup").getByText("Draftly", { exact: false }).first()).toBeVisible();
  const href = await page.getByRole("link", { name: "Export CSV" }).getAttribute("href");
  expect(href).toBe(`/api/v1/licences/export?projects=${key}`);
  const csv = await page.request.get(href!);
  expect(await csv.text()).toContain(`${key},Editor Pro,Acme,active,named,3,2,1,10.00,GBP,per_seat,monthly,360.00`);
});
