import { expect, test } from "@playwright/test";
import { api, projectKey, signIn } from "./helpers";

// Branding: an organisation admin gives the site its own name, logo, colour and sign-in
// message; a project has its own logo and colour, which its help centre wears.

// A 64x64 teal square.
const logo = {
  name: "logo.png",
  mimeType: "image/png",
  buffer: Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAEAAAABACAIAAAAlC+aJAAAAT0lEQVR42u3PQQkAAAgEsGtgU5/mN4JvYbACS02/FgEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQGBywK5GzDiT2zg+gAAAABJRU5ErkJggg==", "base64"),
};

// Evaluated in the page (a string, as the specs are compiled without the DOM types).
const accent = 'getComputedStyle(document.documentElement).getPropertyValue("--color-accent").trim()';

test("branding: organisation name, logo, colour and sign-in message; project logo, colour and help centre banner", async ({ page, browser }) => {
  const key = projectKey("BR");
  await signIn(page, "e2e-admin@example.com", "E2E Admin");
  const a = api(page.request);
  try {
    // The organisation's branding.
    await page.goto("/admin/branding");
    await page.getByLabel("Name").fill("Acme Desk");
    await page.getByRole("textbox", { name: "Colour", exact: true }).fill("#0f766e");
    await expect(page.getByText("Shown as it will be used")).toBeVisible();
    await page.getByLabel("Sign-in message").fill("Staff only.\nAsk IT for access.");
    await page.getByRole("button", { name: "Save changes" }).click();
    await expect(page.getByText("Branding saved")).toBeVisible();
    await expect(page.getByRole("link", { name: "Acme Desk" })).toBeVisible();
    await expect(page).toHaveTitle("Acme Desk");
    expect(await page.evaluate<string>(accent)).toBe("#0f766e");

    // A colour that would be hard to read is refused nothing, but is adjusted when used.
    await page.getByRole("textbox", { name: "Colour", exact: true }).fill("#ffdd00");
    await expect(page.getByText(/darkened or lightened a little/)).toBeVisible();
    await page.getByRole("textbox", { name: "Colour", exact: true }).fill("#0f766e");

    await page.getByLabel("Logo: choose an image").setInputFiles(logo);
    await expect(page.getByText("Logo updated")).toBeVisible();
    await expect(page.getByRole("link", { name: "Acme Desk" }).locator("img")).toBeVisible();
    // Not an image: refused.
    await page.getByLabel("Logo: choose an image").setInputFiles({ name: "logo.png", mimeType: "image/png", buffer: Buffer.from("<svg onload=alert(1)>") });
    await expect(page.getByText(/a logo is a PNG, JPEG, GIF or WebP image/i)).toBeVisible();

    // Signed out, the sign-in page wears it and shows the message.
    const visitor = await browser.newContext();
    const login = await visitor.newPage();
    await login.goto("/login");
    await expect(login.getByRole("heading", { name: "Sign in to Acme Desk" })).toBeVisible();
    await expect(login.getByText("Ask IT for access.")).toBeVisible();
    await expect.poll(() => login.evaluate<string>(accent)).toBe("#0f766e");
    await visitor.close();

    // A project's own logo and colour, and its help centre's banner.
    await a.post("/projects", { key, name: `People ${key}`, template: "service", deskStarter: "hr" });
    await page.goto(`/projects/${key}/settings`);
    const appearance = page.getByRole("region", { name: "Appearance" }).or(page.locator("section").filter({ hasText: "Appearance" })).first();
    await appearance.getByRole("textbox", { name: "Colour", exact: true }).fill("#be123c");
    await appearance.getByRole("button", { name: "Save colour" }).click();
    await expect(page.getByText("Colour saved")).toBeVisible();
    await appearance.getByLabel("Logo: choose an image").setInputFiles(logo);
    await expect(page.getByText("Logo updated")).toBeVisible();

    await page.goto(`/projects/${key}/settings/portal`);
    await page.getByLabel("Banner heading").fill("How can the People team help?");
    await page.getByRole("button", { name: "Save changes" }).first().click();
    await expect(page.getByText("Help centre saved")).toBeVisible();

    await page.goto(`/portal/${key}`);
    await expect(page.getByRole("heading", { level: 1, name: "How can the People team help?" })).toBeVisible();
    // Inside the desk the colour is the project's; outside it is still the organisation's.
    const banner = page.getByRole("heading", { level: 1 }).locator("xpath=ancestor::div[contains(@class,'bg-accent')]");
    await expect(banner).toHaveCSS("background-color", "rgb(190, 18, 60)");
    expect(await page.evaluate<string>(accent)).toBe("#0f766e");
  } finally {
    // Branding is shared by every test: put the defaults back.
    await a.patch("/admin/branding", { productName: "", color: "", loginMessage: "" });
    await a.delete("/admin/branding/logo");
  }
  await page.goto("/projects");
  await expect(page).toHaveTitle("Workflow");
});
