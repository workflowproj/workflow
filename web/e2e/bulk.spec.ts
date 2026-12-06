import { readFileSync } from "node:fs";
import { expect, test } from "@playwright/test";
import { api, projectKey, signIn } from "./helpers";

test("bulk changes: pick issues, edit them, move them, export and delete", async ({ page }) => {
  await signIn(page, "e2e-admin@example.com", "E2E Admin");
  const a = api(page.request);
  const key = projectKey("BLK");
  await a.post("/projects", { key, name: `Bulk ${key}`, template: "bug_tracking" });
  const tasks: { key: string }[] = [];
  for (const summary of ["Alpha", "Bravo", "Charlie", "Delta"]) tasks.push(await a.post("/issues", { projectKey: key, typeKey: "task", summary }));
  // A bug follows the triage workflow, which has no way from Open straight to Done.
  const bug = await a.post("/issues", { projectKey: key, typeKey: "bug", summary: "Echo bug" });

  await page.goto(`/issues?jql=${encodeURIComponent(`project = ${key} ORDER BY key ASC`)}`);
  // A click and a shift-click pick a range.
  await page.getByRole("checkbox", { name: `Select ${tasks[0].key}`, exact: true }).click();
  await page.getByRole("checkbox", { name: `Select ${tasks[2].key}`, exact: true }).click({ modifiers: ["Shift"] });
  const bar = page.getByRole("region", { name: "Bulk changes" });
  await expect(bar.getByText("3 issues selected")).toBeVisible();
  await bar.getByRole("button", { name: "Edit" }).click();
  const edit = page.getByRole("dialog", { name: "Edit 3 issues" });
  await edit.getByLabel("Priority").selectOption({ label: "High" });
  await edit.getByLabel("Add labels").fill("bulk-e2e");
  await edit.getByRole("button", { name: "Edit 3 issues" }).click();
  const editing = page.getByRole("dialog", { name: "Editing issues" });
  await expect(editing.getByRole("status")).toHaveText("Edited 3 issues.");
  await editing.getByRole("button", { name: "Done", exact: true }).click();
  await expect(bar).toHaveCount(0);
  for (const t of tasks.slice(0, 3)) {
    const issue = await a.get(`/issues/${t.key}`);
    expect(issue.priority).toBe("high");
    expect(issue.labels).toContain("bulk-e2e");
  }
  expect((await a.get(`/issues/${tasks[3].key}`)).priority).toBe("medium");

  // Everything loaded, into Done: the bug is skipped, with the reason.
  await page.getByRole("checkbox", { name: "Select all loaded issues" }).click();
  await expect(bar.getByText("5 issues selected")).toBeVisible();
  await bar.getByRole("button", { name: "Change status" }).click();
  const move = page.getByRole("dialog", { name: "Change the status of 5 issues" });
  await move.getByLabel("Move to").selectOption("Done");
  await move.getByRole("button", { name: "Move 5 issues" }).click();
  const moving = page.getByRole("dialog", { name: "Changing status" });
  await expect(moving.getByRole("status")).toHaveText("Moved 4 issues; 1 skipped.");
  await expect(moving.getByRole("row", { name: new RegExp(bug.key) })).toContainText("No transition from Open to Done is available to you.");
  await moving.getByRole("button", { name: "Done", exact: true }).click();
  await expect(page.getByRole("row", { name: new RegExp(tasks[3].key) })).toContainText("Done");

  // The results as a spreadsheet.
  const download = page.waitForEvent("download");
  await page.getByRole("link", { name: "Export CSV" }).click();
  const file = await download;
  expect(file.suggestedFilename()).toMatch(/^issues-\d{4}-\d{2}-\d{2}-\d{4}\.csv$/);
  const csv = readFileSync(await file.path(), "utf8");
  expect(csv.startsWith("﻿Key,Project,Type,Summary,Status")).toBe(true);
  expect(csv).toContain(`${tasks[0].key},${key},Task,Alpha,Done,Done,High`);
  expect(csv.trim().split("\r\n")).toHaveLength(6);

  // Deleting two.
  await page.getByRole("checkbox", { name: `Select ${tasks[0].key}`, exact: true }).click();
  await page.getByRole("checkbox", { name: `Select ${tasks[1].key}`, exact: true }).press("Space");
  await expect(bar.getByText("2 issues selected")).toBeVisible();
  await bar.getByRole("button", { name: "Delete" }).click();
  const del = page.getByRole("dialog", { name: "Delete 2 issues" });
  await del.getByRole("button", { name: "Delete 2 issues" }).click();
  await expect(page.getByRole("dialog", { name: "Deleting issues" }).getByRole("status")).toHaveText("Deleted 2 issues.");
  await page.getByRole("dialog", { name: "Deleting issues" }).getByRole("button", { name: "Done", exact: true }).click();
  await expect(page.getByRole("row", { name: new RegExp(`${tasks[0].key}\\b`) })).toHaveCount(0);
  await expect(page.getByRole("row", { name: new RegExp(`${tasks[2].key}\\b`) })).toBeVisible();
});

test("bulk changes: every issue a search matches, beyond the loaded page", async ({ page }) => {
  await signIn(page, "e2e-admin@example.com", "E2E Admin");
  const a = api(page.request);
  const key = projectKey("BLA");
  await a.post("/projects", { key, name: `Bulk all ${key}`, template: "kanban" });
  for (let n = 1; n <= 52; n++) await a.post("/issues", { projectKey: key, typeKey: "task", summary: `Chore ${n}` });

  await page.goto(`/issues?jql=${encodeURIComponent(`project = ${key}`)}`);
  await expect(page.getByText("Showing 50 of 52 issues")).toBeVisible();
  // Rows can be ticked from the keyboard too: x on a focused row.
  await page.getByRole("row", { name: /Chore 52/ }).focus();
  await page.keyboard.press("x");
  const bar = page.getByRole("region", { name: "Bulk changes" });
  await expect(bar.getByText("1 issue selected")).toBeVisible();
  await page.getByRole("checkbox", { name: "Select all loaded issues" }).click();
  await expect(bar.getByText("50 issues selected")).toBeVisible();
  await bar.getByRole("button", { name: "Select all 52 matching" }).click();
  await expect(bar.getByText("52 issues selected")).toBeVisible();
  await expect(bar.getByText("All issues matching the search are selected.")).toBeVisible();

  // Deleting more than 50 asks for the number.
  await bar.getByRole("button", { name: "Delete" }).click();
  const del = page.getByRole("dialog", { name: "Delete 52 issues" });
  const go = del.getByRole("button", { name: "Delete 52 issues" });
  await expect(go).toBeDisabled();
  await del.getByLabel("Type 52 to confirm").fill("52");
  await go.click();
  const deleting = page.getByRole("dialog", { name: "Deleting issues" });
  await expect(deleting.getByRole("status")).toHaveText("Deleted 52 issues.", { timeout: 30_000 });
  await deleting.getByRole("button", { name: "Done", exact: true }).click();
  await expect(page.getByText("No issues match this search")).toBeVisible();
});
