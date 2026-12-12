import { expect, test } from "@playwright/test";
import { api, projectKey, signIn } from "./helpers";

// The software licence register: turned on per project, with a view across projects.
// Permissions, validation, reminders, how they are delivered and the CSV are covered in
// internal/integration/licences_test.go.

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

  // Files: attach the contract, download it, remove it.
  await drawer.getByLabel("Attach files to the licence").setInputFiles({ name: "contract.txt", mimeType: "text/plain", buffer: Buffer.from("Terms and conditions") });
  const fileLink = drawer.getByRole("link", { name: "contract.txt", exact: true });
  await expect(fileLink).toBeVisible();
  const file = await page.request.get((await fileLink.getAttribute("href"))!);
  expect(await file.text()).toBe("Terms and conditions");
  expect(file.headers()["content-disposition"]).toContain("attachment");

  // Comments: write one, edit it.
  await drawer.getByRole("textbox", { name: "Add a comment" }).fill("Renew for another year?");
  await drawer.getByRole("button", { name: "Comment", exact: true }).click();
  const comments = drawer.getByRole("region", { name: "Comments" });
  await expect(comments.getByText("Renew for another year?")).toBeVisible();
  await comments.getByRole("button", { name: "Edit E2E Admin's comment" }).click();
  await comments.getByRole("textbox", { name: "Edit comment" }).fill("Renew for two years?");
  await comments.getByRole("button", { name: "Save" }).click();
  await expect(comments.getByText("Renew for two years?")).toBeVisible();
  await expect(comments.getByText("edited")).toBeVisible();

  // An edit shows up in the history, field by field; the key never does.
  await drawer.getByRole("button", { name: "Edit", exact: true }).click();
  const edit = page.getByRole("dialog", { name: /Edit/ });
  await edit.getByLabel("Seats purchased").fill("5");
  await edit.getByRole("button", { name: "Save" }).click();
  await expect(drawer.getByText("2 used of 5")).toBeVisible();
  await drawer.getByRole("button", { name: "Show history" }).click();
  const history = drawer.getByRole("region", { name: "History" });
  await expect(history.getByText("Seats purchased: 3 → 5")).toBeVisible();
  await expect(history.getByText("attached contract.txt")).toBeVisible();
  await expect(history.getByText("gave Dana Contractor a seat")).toBeVisible();
  await expect(history.getByText("looked at the licence key")).toBeVisible();
  await expect(history.getByText("AAAA-BBBB")).toHaveCount(0);

  await drawer.getByRole("button", { name: "Remove contract.txt" }).click();
  await page.getByRole("button", { name: "Remove", exact: true }).click();
  await expect(fileLink).toHaveCount(0);
  await drawer.getByRole("button", { name: "Close" }).click();

  // A floating licence in another currency, through the API.
  await api(page.request).post(`/projects/${key}/licences`, { name: "CAD Suite", vendor: "Draftly", model: "floating", seatsPurchased: 20, seatsInUse: 15, cost: 5000, currency: "EUR", costBasis: "total" });
  await page.reload();
  const row = page.getByRole("row", { name: /Editor Pro/ });
  await expect(row.getByText("2 / 5")).toBeVisible();
  await expect(row.getByText("£600.00")).toBeVisible();
  await expect(page.getByRole("row", { name: /CAD Suite/ }).getByText("15 / 20")).toBeVisible();
  // Totals are per currency: the larger one leads, the other is listed with it.
  await expect(page.getByText("€5,000", { exact: true })).toBeVisible();
  await expect(page.getByText("+ £600")).toBeVisible();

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
  expect(await csv.text()).toContain(`${key},Editor Pro,Acme,active,named,5,2,3,10.00,GBP,per_seat,monthly,600.00`);
});

test("licences: reminders and comments are a notification kind people choose a delivery for", async ({ page }) => {
  await signIn(page, "e2e-licence-owner@example.com", "Licence Owner");
  await page.goto("/profile");
  const row = page.getByRole("radio", { name: "Licences: Daily digest" });
  await expect(page.getByRole("radio", { name: "Licences: Immediately" })).toBeChecked();
  await row.check();
  await expect(row).toBeChecked();
  await page.reload();
  await expect(page.getByRole("radio", { name: "Licences: Daily digest" })).toBeChecked();
});
