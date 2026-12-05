import { expect, test, type APIRequestContext } from "@playwright/test";
import { api, projectKey, run, signIn } from "./helpers";

// Email to the service desk: a project admin gives the desk an address; an email to it (posted
// to the inbound webhook, as a mail service would) raises a request; the customer's answer to the
// desk's email is added to the request as a reply, without the quoted text; an auto-reply is
// ignored. Needs the development mailbox (no SMTP) and the server's inbound email token
// (WFM_INBOUND_EMAIL_TOKEN; deploy/k3d/values-dev.yaml sets the one below).

const token = process.env.E2E_INBOUND_EMAIL_TOKEN ?? "development-inbound-email-token";

type Mail = { subject: string; text: string; headers?: Record<string, string> };

async function mailbox(request: APIRequestContext, to: string): Promise<Mail[]> {
  return (await request.get(`/api/v1/dev/mailbox?to=${encodeURIComponent(to)}`)).json();
}

function eml(lines: string[], body: string): string {
  return [...lines, "MIME-Version: 1.0", 'Content-Type: text/plain; charset="UTF-8"', "", body].join("\r\n");
}

test("service desk email: a request by email and a reply to the desk's email", async ({ page }) => {
  test.setTimeout(120_000);
  const key = projectKey("SDM");
  const address = `help-${run.toLowerCase()}@desk.test`;
  const customer = `e2e-mailer-${run.toLowerCase()}@customer.test`;
  await signIn(page, "e2e-admin@example.com", "E2E Admin");
  const a = api(page.request);
  await a.post("/projects", { key, name: `Mail ${key}`, template: "service" });
  await a.post(`/projects/${key}/customers`, { email: customer, displayName: `Mo Mailer ${run}` });

  // The project admin gives the desk an address and a request type for new requests.
  await page.goto(`/projects/${key}/settings/portal`);
  const section = page.locator("section").filter({ has: page.getByRole("heading", { name: "Email", exact: true }) });
  await section.getByLabel("Email address").fill(address);
  await section.getByLabel("New requests by email").selectOption({ label: "Get IT help" });
  await section.getByRole("button", { name: "Save email settings" }).click();
  await expect(page.getByText("Email settings saved")).toBeVisible();
  await expect(section.getByText("Forward the address's mail to Workflow")).toBeVisible();
  await expect(section.getByText("No emails yet.")).toBeVisible();
  const desk = await a.get(`/projects/${key}/service-desk`);
  expect(desk.email.receiving).toBe(true);
  const webhook: string = desk.email.webhookUrl;

  // In CI the hooks host is hooks.localhost (Traefik). *.localhost is the loopback address, but
  // Node doesn't always resolve it as browsers do: post to 127.0.0.1 with the host in Host.
  const target = new URL(webhook);
  const headers: Record<string, string> = { "Content-Type": "message/rfc822" };
  if (target.hostname.endsWith(".localhost")) {
    headers.Host = target.host;
    target.hostname = "127.0.0.1";
  }
  const post = async (raw: string, auth = `Bearer ${token}`) => page.request.post(target.toString(), { headers: { ...headers, Authorization: auth }, data: raw });
  expect((await post("x", "Bearer not-the-token-0123456789")).status()).toBe(401);

  // A customer emails the desk: a request, and the "received" email to answer.
  const first = eml([`From: Mo Mailer <${customer}>`, `To: ${address}`, `Subject: Fwd: Projector in room ${run} is dead`, `Message-ID: <first-${run}@customer.test>`], "It shows *no signal*.");
  expect((await post(first)).status()).toBe(202);
  let received: Mail | undefined;
  await expect
    .poll(async () => {
      received = (await mailbox(page.request, customer)).find((m) => m.subject.includes(`Projector in room ${run} is dead`));
      return received?.subject ?? "";
    })
    .toMatch(new RegExp(`^\\[${key}-1\\] `));
  expect(received!.headers?.["Reply-To"]).toBe(address);
  expect(received!.text).toContain("##- Reply above this line -##");
  const replyTo = received!.headers!["Message-ID"];

  // Mo answers the email; the reply joins the request without the quoted text.
  const reply = eml(
    [`From: ${customer}`, `To: ${address}`, `Subject: Re: [${key}-1] Projector in room ${run} is dead`, `Message-ID: <reply-${run}@customer.test>`, `In-Reply-To: ${replyTo}`, `References: ${replyTo}`],
    `The spare one works for now.\n\nOn Fri, 4 Dec 2026 at 10:00, Mail ${key} <${address}> wrote:\n> ##- Reply above this line -##\n> We received your request`,
  );
  expect((await post(reply)).status()).toBe(202);
  // An out-of-office answer is ignored.
  const ooo = eml([`From: ${customer}`, `To: ${address}`, "Subject: Out of office", `Message-ID: <ooo-${run}@customer.test>`, "Auto-Submitted: auto-replied"], "Back on Monday.");
  expect((await post(ooo)).status()).toBe(202);

  await page.goto(`/browse/${key}-1`);
  await expect(page.getByText("The spare one works for now.")).toBeVisible({ timeout: 30_000 });
  await expect(page.getByText("We received your request")).toHaveCount(0);
  await expect(page.getByText("via email").first()).toBeVisible();
  await expect(page.getByText("Raised by email.")).toBeVisible();
  await expect(page.getByRole("heading", { name: `Projector in room ${run} is dead` })).toBeVisible();

  // The settings list what became of each email.
  // The out-of-office answer may still be queued when the page loads: load it until all three show.
  const recent = page.getByRole("table", { name: "The last 50 emails to the desk" });
  await expect(async () => {
    await page.goto(`/projects/${key}/settings/portal`);
    await expect(recent.getByRole("row")).toHaveCount(4, { timeout: 3_000 });
  }).toPass({ timeout: 30_000 });
  await expect(recent.getByRole("row", { name: /Out of office/ })).toContainText("Ignored");
  await expect(recent.getByRole("row", { name: /Re: \[/ })).toContainText(`Reply on ${key}-1`);
  await expect(recent.getByRole("row", { name: /Fwd: Projector/ })).toContainText(`Request ${key}-1`);
});
