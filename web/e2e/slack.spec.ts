import { expect, test } from "@playwright/test";
import { api, projectKey, signIn } from "./helpers";

// The Slack app. No Slack workspace is reachable from the tests, so the pages are checked as
// they are on this server, and the channel picker against stubbed answers of the two calls it
// makes. Installing, posting, previews, forms and direct messages are covered against a fake
// Slack API in internal/integration/slack_test.go.

test("slack admin: setup instructions with this server's addresses", async ({ page }) => {
  await signIn(page, "e2e-admin@example.com", "E2E Admin");
  const status = await api(page.request).get("/admin/slack");
  await page.goto("/admin/slack");
  await expect(page.getByRole("heading", { name: "Slack", exact: true })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Set up the Slack app" })).toBeVisible();
  await expect(page.getByText(status.configured ? "Configured" : "Not configured", { exact: true })).toBeVisible();
  await expect(page.getByRole("link", { name: "Add to Slack" })).toHaveCount(status.configured ? 1 : 0);
  // The manifest and the addresses to check name this server's hooks URL.
  await expect(page.getByText("wfm_create_issue_from_message")).toBeVisible();
  await expect(page.getByText(status.eventsUrl, { exact: true })).toBeVisible();
  await expect(page.getByText(status.interactivityUrl, { exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Copy manifest" })).toBeVisible();

  // What Slack sends the administrator back with is shown once.
  await page.goto("/admin/slack?error=" + encodeURIComponent("Adding the app was cancelled in Slack."));
  await expect(page.getByText("The Slack app was not added")).toBeVisible();
  await expect(page.getByText("Adding the app was cancelled in Slack.")).toBeVisible();
  await expect(page).toHaveURL(/\/admin\/slack$/);
});

test("slack app channels: pick a channel by name", async ({ page }) => {
  await signIn(page, "e2e-admin@example.com", "E2E Admin");
  const key = projectKey("SL");
  await api(page.request).post("/projects", { key, name: `Slack ${key}`, template: "kanban" });
  const workspaceId = "7b1f1f5e-0c44-4b0e-9a55-1d2c3b4a5f60";
  const all = [
    { workspaceId, workspace: "Acme", id: "C0BUGS", name: "bugs", private: false },
    { workspaceId, workspace: "Acme", id: "C0TEAM", name: "team-payments", private: false },
    { workspaceId, workspace: "Acme", id: "G0SECRET", name: "secret-bugs", private: true },
  ];
  await page.route("**/api/v1/projects/*/chat-channels/slack-channels*", (route) => {
    const query = new URL(route.request().url()).searchParams.get("query") ?? "";
    return route.fulfill({ json: { workspaces: [{ id: workspaceId, name: "Acme" }], channels: all.filter((c) => c.name.includes(query)) } });
  });
  let sent: Record<string, unknown> | undefined;
  await page.route(`**/api/v1/projects/${key}/chat-channels`, (route) => {
    if (route.request().method() !== "POST") return route.fallback();
    sent = route.request().postDataJSON();
    return route.fulfill({
      status: 201,
      json: { id: "0d0c0b0a-0000-4000-8000-000000000001", provider: "slack", delivery: "slack_app", name: sent?.name, events: sent?.events, jql: "", active: true, urlHint: "", connected: true, createdAt: new Date().toISOString() },
    });
  });

  await page.goto(`/projects/${key}/settings/chat`);
  await page.getByRole("button", { name: "Add channel" }).first().click();
  const dialog = page.getByRole("dialog", { name: "Add a chat channel" });
  // With a workspace connected the Slack app is the default; the webhook stays available.
  await expect(dialog.getByRole("radio", { name: "Slack app (pick a channel)" })).toBeChecked();
  await expect(dialog.getByLabel(/^Webhook URL/)).toHaveCount(0);
  await expect(dialog.getByRole("button", { name: "Add channel" })).toBeDisabled();
  await dialog.getByRole("textbox", { name: /^Slack channel/ }).fill("bug");
  await expect(dialog.getByRole("radio", { name: "team-payments" })).toHaveCount(0);
  await expect(dialog.getByRole("radio", { name: /secret-bugs/ })).toBeVisible();
  await dialog.getByRole("radio", { name: "bugs", exact: true }).click();
  await expect(dialog.getByLabel(/^Name/)).toHaveValue("#bugs");
  await dialog.getByRole("button", { name: "Add channel" }).click();
  await expect(dialog).toBeHidden();
  expect(sent).toMatchObject({ provider: "slack", name: "#bugs", slackWorkspaceId: workspaceId, slackChannelId: "C0BUGS" });
  expect(sent).not.toHaveProperty("webhookUrl");

  // Mattermost and the webhook choice still ask for a URL.
  await page.getByRole("button", { name: "Add channel" }).first().click();
  await dialog.getByRole("radio", { name: "Incoming webhook URL" }).check();
  await expect(dialog.getByLabel(/^Webhook URL/)).toBeVisible();
  await dialog.getByRole("radio", { name: "Mattermost" }).click();
  await expect(dialog.getByRole("radio", { name: "Slack app (pick a channel)" })).toHaveCount(0);
  await expect(dialog.getByLabel(/^Webhook URL/)).toBeVisible();
});
