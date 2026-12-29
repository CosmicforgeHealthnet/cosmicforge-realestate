import { mkdir } from "node:fs/promises";
import { join } from "node:path";
import { expect, test, type Page } from "@playwright/test";

async function enter(page: Page) {
  await page.goto("/");
  await page.getByLabel("Email or phone number").fill("ada@example.test");
  await page.getByRole("button", { name: "Send sign-in code" }).click();
}

async function confirm(page: Page) {
  await page.getByLabel("One-time code").fill("123456");
  await page.getByRole("button", { name: "Verify code" }).click();
  await expect(page.getByRole("heading", { name: "Your workspaces" })).toBeVisible();
}

async function capture(page: Page, file: string) {
  const target = process.env.OWNESTO_BROWSER_EVIDENCE;
  if (!target) return;
  await mkdir(target, { recursive: true });
  await page.screenshot({ path: join(target, file + ".png"), fullPage: true, animations: "disabled" });
}

test("appearance persists across reload and narrow layouts fit", async ({ page }, run) => {
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "Sign in to Ownesto" })).toBeVisible();
  await capture(page, run.project.name + "-welcome");
  await page.getByRole("button", { name: "Settings" }).click();
  await page.getByLabel("Appearance").selectOption("dark");
  await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
  await capture(page, run.project.name + "-dark-settings");
  await page.reload();
  await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
  await expect(page.getByRole("img", { name: "Ownesto", exact: true })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
    await page.evaluate(() => document.documentElement.clientWidth),
  );
});

test("rejects an invalid code before restoring a signed-in browser session", async ({ page, context }) => {
  await enter(page);
  await page.getByLabel("One-time code").fill("654321");
  await page.getByRole("button", { name: "Verify code" }).click();
  await expect(page.getByRole("alert").filter({ hasText: "couldn’t be confirmed" })).toBeVisible();
  await confirm(page);
  const credentials = await context.cookies();
  expect(credentials.find((cookie) => cookie.name === "ownesto-session")).toMatchObject({ httpOnly: true, sameSite: "Strict" });
  expect(await page.evaluate(() => JSON.stringify(localStorage))).not.toContain("fixture-account-token");
  await page.reload();
  await expect(page.getByRole("heading", { name: "Your workspaces" })).toBeVisible();
});

test("switches between personal and two company scopes", async ({ page }) => {
  await enter(page);
  await confirm(page);
  await page.getByRole("button", { name: "Personal Personal" }).click();
  await expect(page.getByRole("heading", { name: "Overview", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Switch workspace" }).click();
  await page.getByRole("button", { name: /Iroko Estates/ }).click();
  await page.getByRole("navigation", { name: "Workspace" }).getByRole("button", { name: "Portfolio" }).click();
  await expect(page.locator("code").filter({ hasText: "0193bc5e-f780-7000-8000-000000000007" })).toBeVisible();
  await page.getByRole("button", { name: "Switch workspace" }).click();
  await page.getByRole("button", { name: /Lagoon Homes/ }).click();
  await expect(page.locator("code").filter({ hasText: "0193bc5e-f780-7000-8000-000000000007" })).toHaveCount(0);
  await page.getByRole("navigation", { name: "Workspace" }).getByRole("button", { name: "Portfolio" }).click();
  await expect(page.locator("code").filter({ hasText: "0193bc5e-f780-7000-8000-000000000008" })).toBeVisible();
  await page.getByRole("button", { name: "Sign out" }).click();
  await expect(page.getByRole("heading", { name: "Sign in to Ownesto" })).toBeVisible();
});

test("opens filtered records from the dashboard and saves a property draft", async ({ page }, run) => {
  await enter(page);
  await confirm(page);
  await page.getByRole("button", { name: "Personal Personal" }).click();
  await page.getByRole("button", { name: "Maybe later" }).click();
  await expect(page.getByRole("button", { name: "Draft", exact: true })).toBeVisible();
  await capture(page, run.project.name + "-overview-fixture");
  await page.getByRole("button", { name: "Draft", exact: true }).click();
  await expect(page.getByLabel("Status")).toHaveValue("DRAFT");
  await expect(page.getByRole("button", { name: "Open property Test apartment" })).toBeVisible();
  await page.getByRole("button", { name: "Add property" }).click();
  await page.getByLabel("Property name").fill("Test apartment");
  await page.getByLabel("Property type").fill("Apartment");
  await page.getByLabel("Street address").fill("12 Fixture Road");
  await page.getByLabel("City or town").fill("Ikeja");
  await page.getByLabel("State or region").fill("Lagos");
  await page.getByRole("button", { name: "Save property draft" }).click();
  await expect(page.getByRole("heading", { name: "Test apartment" })).toBeVisible();
});

test("rejects cross-origin calls", async ({ request }) => {
  const response = await request.post("/api/ownesto/login", {
    headers: { Origin: "https://example.test", "X-Ownesto-Request": "1" },
    data: { identifier: "ada@example.test" },
  });
  expect(response.status()).toBe(403);
});

test("creates a listing draft and shows a blocked publication checklist", async ({ page }) => {
  await enter(page);
  await confirm(page);
  await page.getByRole("button", { name: "Personal Personal" }).click();
  await page.getByRole("navigation", { name: "Workspace" }).getByRole("button", { name: "Listings" }).click();
  await page.getByRole("button", { name: "Create listing" }).click();
  await page.getByLabel("Listing title").fill("Test listing");
  await page.getByLabel("Description").fill("Fictional test description for a personal listing.");
  await page.getByRole("button", { name: "Save listing draft" }).click();
  await page.getByRole("button", { name: "Preview listing" }).click();
  await expect(page.getByText("Add approved ownership evidence.")).toBeVisible();
  await expect(page.getByRole("button", { name: "Review publication" })).toHaveCount(0);
});
