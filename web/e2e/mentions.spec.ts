import { expect, test } from "@playwright/test";
import { api, projectKey, run, signIn } from "./helpers";

// @mentions: typing "@" in a comment offers the people who can browse the project, picked with
// the keyboard; the comment shows the mention as the person's name, and they're notified.

test("mentions: pick a person with the keyboard, post, and they're notified", async ({ page, browser }) => {
  await signIn(page, "e2e-admin@example.com", "E2E Admin");
  const admin = api(page.request);

  // Mira, new each attempt, is the only other member of a private project.
  const ctx = await browser.newContext();
  const mira = await ctx.newPage();
  await signIn(mira, `e2e-mira-${run.toLowerCase()}-${Date.now().toString(36)}@example.com`, "Mira Mention");
  const miraUser = await api(mira.request).get("/me");
  const key = projectKey("MN");
  await admin.post("/projects", { key, name: `Mentions ${key}`, template: "kanban", access: "private" });
  await admin.post(`/projects/${key}/members`, { userId: miraUser.id, roleKey: "member" });
  const issue = await admin.post("/issues", { projectKey: key, typeKey: "task", summary: "Rotate the signing keys" });

  await page.goto(`/browse/${issue.key}`);
  await page.getByRole("button", { name: "Add a comment…" }).click();
  const box = page.getByRole("textbox", { name: "Comment" });
  await box.pressSequentially("Over to you @Mir");
  const list = page.getByRole("listbox", { name: "People to mention" });
  const option = list.getByRole("option", { name: /Mira Mention/ });
  await expect(option).toBeVisible();
  // Focus stays in the editor, which points at the list and the highlighted person.
  await expect(box).toBeFocused();
  await expect(box).toHaveAttribute("aria-controls", (await list.getAttribute("id"))!);
  await expect(box).toHaveAttribute("aria-activedescendant", (await option.getAttribute("id"))!);
  await expect(option).toHaveAttribute("aria-selected", "true");

  // Escape closes the list and nothing else.
  await box.press("Escape");
  await expect(list).toBeHidden();
  await expect(box).toBeVisible();
  await expect(box).not.toHaveAttribute("aria-controls");

  // Start the mention again and pick Mira with Enter.
  for (let i = 0; i < "@Mir".length; i++) await box.press("Backspace");
  await box.pressSequentially("@Mir");
  await expect(option).toBeVisible();
  await box.press("Enter");
  await expect(list).toBeHidden();
  await expect(box.locator(".mention")).toHaveText("@Mira Mention");
  await box.pressSequentially("please review.");
  await page.getByRole("button", { name: "Comment", exact: true }).click();

  // The comment shows the name; it's stored in the mention format.
  await expect(page.locator(".prose-wfm:not(.tiptap) .mention", { hasText: "@Mira Mention" })).toBeVisible();
  const comments: { body: string }[] = await admin.get(`/issues/${issue.key}/comments`);
  expect(comments.map((c) => c.body)).toContain(`Over to you [@Mira Mention](mention:${miraUser.id}) please review.`);

  // Mira is notified, with the comment as plain text.
  await mira.goto("/notifications");
  await expect(mira.getByRole("button", { name: `${issue.key}: Rotate the signing keys, open ${issue.key}` })).toBeVisible();
  await expect(mira.getByText("E2E Admin mentioned you")).toBeVisible();
  await expect(mira.getByText("Over to you @Mira Mention please review.")).toBeVisible();
  await ctx.close();
});
