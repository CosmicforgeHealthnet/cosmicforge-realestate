import { chromium, expect } from "@playwright/test";
const { PM_TEST_ORIGIN, PM_TEST_EMAIL, PM_TEST_PHONE, PM_TEST_OTP } =
  process.env;
for (const address of [PM_TEST_ORIGIN, PM_TEST_OTP])
  if (new URL(address).hostname !== "127.0.0.1")
    throw Error("Disposable loopback harness required");
const browser = await chromium.launch();
try {
  const page = await browser.newPage();
  const seen = [];
  page.on("response", (r) => {
    if (r.url().includes("/session/"))
      seen.push([r.url().split("/").pop(), r.status()]);
  });
  page.on("pageerror", (err) => console.error(err.name));
  try {
    await page.goto(PM_TEST_ORIGIN);
    await page.getByText("Create a manager account").click();
    await page.getByLabel("Full name").fill("Nora Ade");
    await page.getByLabel("Email", { exact: true }).fill(PM_TEST_EMAIL);
    await page.getByLabel("Phone with country code").fill(PM_TEST_PHONE);
    await page.getByText("Send code").click();
    await page.getByLabel("Verification code").waitFor();
    let code = "";
    await expect
      .poll(
        async () => {
          code = await (await fetch(PM_TEST_OTP + "/otp")).text();
          return /^\d{6}$/.test(code);
        },
        { timeout: 60000 },
      )
      .toBe(true);
    await page.getByLabel("Verification code").fill(code);
    await page.getByText("Verify code").click();
    await page.getByRole("heading", { name: "Today, Nora" }).waitFor();
    await page.getByText("Skip tour").click();
    await expect(page.getByText("Skip tour")).toHaveCount(0);
    await page.reload();
    await page.getByRole("heading", { name: "Today, Nora" }).waitFor();
    await expect
      .poll(() => seen.filter(([id, s]) => id === "P269" && s === 200).length)
      .toBeGreaterThanOrEqual(2);
    await expect(page.getByText("Skip tour")).toHaveCount(0);
    page.setDefaultTimeout(15000);
    const click = async (name) =>
      page.getByRole("button", { name, exact: true }).click();
    const confirm = async (name) => {
      await click(name);
      await page
        .getByRole("dialog")
        .getByRole("button", { name: "Confirm", exact: true })
        .click();
    };
    const saved = async (ref, fn) => {
      const result = page.waitForResponse(
        (r) => r.url().endsWith("/session/" + ref),
        { timeout: 25000 },
      );
      await fn();
      const r = await result;
      if (!r.ok()) throw Error(ref + " failed");
      if (
        [
          "P263",
          "P266",
          "P229",
          "P251",
          "P043",
          "P156",
          "P159",
          "P172",
          "P175",
          "P231",
          "P230",
        ].includes(ref)
      )
        await page.getByRole("heading", { name: "Your practice" }).waitFor();
    };
    await page.getByText("Customise dashboard", { exact: true }).click();
    await page.getByLabel("Move Mandate health up").click();
    await page.getByLabel("Display density").selectOption("COMPACT");
    await page.getByLabel("Open work by assignee", { exact: true }).uncheck();
    await saved("P289", () => click("Save dashboard"));
    await expect(
      page.getByText("Dashboard saved for this workspace."),
    ).toBeVisible();
    await page.reload();
    await expect(page.locator(".grid.dense section h2").first()).toHaveText(
      "Mandate health",
    );
    await expect(
      page.getByRole("heading", { name: "Open work by assignee" }),
    ).toHaveCount(0);
    await page.getByText("Customise dashboard", { exact: true }).click();
    await click("Restore defaults");
    await saved("P289", () => click("Save dashboard"));
    await expect(
      page.getByRole("heading", { name: "Open work by assignee" }),
    ).toBeVisible();
    // Fresh cookies, no copied storage or injected access token.
    const phone = await browser.newPage({
      viewport: { width: 390, height: 844 },
    });
    const press = async (name) =>
      phone.getByRole("button", { name, exact: true }).click();
    await phone.goto(PM_TEST_ORIGIN);
    await phone.getByLabel("Email or verified phone").fill(PM_TEST_EMAIL);
    await press("Send code");
    await phone.getByLabel("Verification code").waitFor();
    let another = "";
    await expect
      .poll(
        async () => {
          another = await (await fetch(PM_TEST_OTP + "/otp")).text();
          return /^\d{6}$/.test(another) && another !== code;
        },
        { timeout: 60000 },
      )
      .toBe(true);
    await phone.getByLabel("Verification code").fill(another);
    const guideRead = phone.waitForResponse(
      (r) => r.url().endsWith("/session/P269") && r.ok(),
    );
    await press("Verify code");
    await guideRead;
    await expect(phone.getByText("Skip tour")).toHaveCount(0);
    await press("Interactive guide");
    await press("Help centre");
    const help = phone.getByRole("dialog", { name: "Help centre" });
    await help.getByRole("button", { name: "What's new" }).click();
    await help.getByLabel("Search help").fill("link ownesto");
    await expect(help.getByRole("status")).toHaveText("1 topic");
    await help.getByText("Link two Ownesto accounts").click();
    if (process.env.PM_REVIEW_DIR)
      await phone.screenshot({
        path: process.env.PM_REVIEW_DIR + "/pm-help-phone.png",
        animations: "disabled",
      });
    await press("Open guide · Review your sign-in details");
    await phone
      .getByRole("heading", { name: "Review your sign-in details" })
      .waitFor();
    await press("Check my progress");
    await phone.getByText(/Guide checklist · 1 verified/).waitFor();
    await page.reload();
    await page.getByText(/Guide checklist · 1 verified/).waitFor();
    await saved("P270", () => click("Remind me later"));
    const race = phone.waitForResponse((r) =>
      r.url().endsWith("/session/P270"),
    );
    await press("Skip step");
    expect((await race).status()).toBe(409);
    const resume = phone.waitForResponse(
      (r) => r.url().endsWith("/session/P269") && r.ok(),
    );
    await phone.reload();
    await resume;
    await expect(phone.getByText("Skip tour")).toHaveCount(0);
    await phone.context().close();
    await click("Practice");
    await saved("P263", () => confirm("Open verification case"));
    await page.getByLabel("Verification document").setInputFiles({
      name: "test.pdf",
      mimeType: "application/pdf",
      buffer: Buffer.from(
        "%PDF-1.7\n" + "manager identity fixture ".repeat(200),
      ),
    });
    await click("Attach evidence");
    await page.getByText(/Evidence attached/).waitFor({ timeout: 55000 });
    await saved("P266", () => confirm("Submit verification"));
    await expect
      .poll(
        async () => {
          if (await page.getByText("Verified", { exact: true }).count())
            return true;
          await click("Refresh");
          return false;
        },
        { timeout: 75000, intervals: [1200, 2200, 4000] },
      )
      .toBe(true);
    await saved("P229", () => click("Save profile"));
    await page.getByLabel("Service region").fill("NG-LA");
    await saved("P251", () => click("Add service area"));
    await saved("P252", () => confirm("Pause service area"));
    await saved("P252", () => confirm("Resume service area"));
    await page.getByLabel("Capacity region").fill("NG-LA");
    await page.getByLabel("Maximum units").fill("20");
    await saved("P043", () => click("Set capacity"));
    await page.getByText("Adjust capacity", { exact: true }).click();
    await page
      .locator("details")
      .filter({ hasText: "Adjust capacity" })
      .getByLabel("Maximum units")
      .fill("24");
    await saved("P044", () => confirm("Update capacity"));
    await page.getByText("0 of 24 units in use").waitFor();
    await page.getByText("Create service package", { exact: true }).click();
    await page.getByLabel("Package name").fill("Nora management");
    await page.getByLabel("Short code").fill("LONG_LET");
    await saved("P156", () => click("Save package"));
    await saved("P157", () => click("Terms and revisions"));
    await page
      .getByLabel("Terms", { exact: true })
      .fill("Monthly service with quarterly visits.");
    await saved("P158", () => confirm("Save revised draft"));
    await saved("P159", () => confirm("Publish package"));
    await page.getByText("Add a price book", { exact: true }).click();
    await page.getByLabel("Pricing region").fill("NG-LA");
    await page.getByLabel("Fee in selected currency").fill("50000");
    await saved("P172", () => click("Save price"));
    await saved("P175", () => confirm("Publish price"));
    await page.getByText("Add a price book", { exact: true }).click();
    await page
      .getByRole("combobox", { name: "Price book", exact: true })
      .selectOption({ index: 1 });
    await page.getByLabel("Fee in selected currency").fill("52000");
    await saved("P174", () => click("Preview revision"));
    await saved("P177", () => confirm("Save new price version"));
    await saved("P175", () => confirm("Publish price"));
    await page
      .getByRole("checkbox", { name: /I consent to public directory/ })
      .check();
    await saved("P231", () => confirm("Publish profile"));
    await page.getByRole("button", { name: "Pause public profile" }).waitFor();
    await saved("P065", () => click("View public profile"));
    await page.getByRole("heading", { name: "Public availability" }).waitFor();
    await page.getByRole("heading", { name: "Public packages" }).waitFor();
    await page.getByLabel("Check directory visibility by region").fill("NG-LA");
    await saved("P064", () => click("Check visibility"));
    await page.getByText(/appears in this region/).waitFor();
    for (const ref of ["P066", "P067"])
      expect(seen.some(([id, status]) => id === ref && status === 200)).toBe(
        true,
      );
    await saved("P230", () => confirm("Pause public profile"));
    await saved("P157", () => click("Terms and revisions"));
    await saved("P161", () => confirm("Start new package version"));
    await page.getByRole("button", { name: "Publish profile" }).waitFor();
    await page.locator("button.avatar").click();
    await page.getByText("Link another Ownesto account").click();
    await page.getByLabel("Other application").selectOption("marketplace");
    await page
      .getByLabel("Other Ownesto ID")
      .fill(process.env.PM_TEST_CUSTOMER);
    await page
      .getByLabel("Reason for sharing")
      .fill("Confirm the status of my account");
    await page.getByLabel("Verification status", { exact: true }).check();
    await confirm("Request link");
    await page.getByRole("button", { name: "Cancel request" }).waitFor();
    await confirm("Cancel request");
    await page.getByText("Cancelled", { exact: true }).waitFor();
    await click("Linked accounts");
    await page
      .getByText("No records here yet.", { exact: true })
      .first()
      .waitFor();
    await click("Consent history");
    await page.getByText(/Cancelled · Marketplace/).waitFor();
    const customer = async (path) => {
      const result = await fetch(PM_TEST_OTP + path, {
        method: "POST",
        headers: { "X-Browser-Test": "customer" },
      });
      expect(result.status).toBe(204);
    };
    await customer("/request");
    await click("Requests");
    const proposal = page
      .locator("article")
      .filter({ hasText: "Use my own accounts together" });
    await expect(proposal).toContainText(process.env.PM_TEST_CUSTOMER);
    await expect(proposal).toContainText("Verification status");
    await saved("P281", () => confirm("Approve sharing"));
    await customer("/verify");
    await click("Linked accounts");
    await expect(
      page.getByText("Active", { exact: true }).first(),
    ).toBeVisible();
    await saved("P276", () => confirm("End sharing"));
    await customer("/ended");
    await expect(
      page.getByText("Revoked", { exact: true }).first(),
    ).toBeVisible();
    await click("Alerts");
    await expect
      .poll(() => seen.some(([ref, s]) => ref === "P273" && s === 200))
      .toBe(true);
    await page.getByLabel("Defer routine email during quiet hours").check();
    await saved("P170", () => click("Save preferences"));
    await expect(
      page.getByLabel("Defer routine email during quiet hours"),
    ).toBeChecked();
    await page.reload();
    await expect(
      page.getByLabel("Defer routine email during quiet hours"),
    ).toBeChecked();
    await page.locator("aside").getByText("Sign out", { exact: true }).click();
    await page.getByText("Welcome back").waitFor();
    expect(seen).toContainEqual(["P270", 200]);
    expect(seen).toContainEqual(["P035", 200]);
    expect(
      seen
        .slice(seen.findIndex(([ref]) => ref === "P035"))
        .filter(([ref, s]) => s >= 400 && !(ref === "P228" && s === 404)),
    ).toEqual([]);
    const sample = await page.locator("img.mark").screenshot();
    await click("Lost access to your contact details?");
    await page.getByLabel("Previous email or phone").fill(PM_TEST_EMAIL);
    await page
      .getByLabel("Contact you can access now")
      .fill("new-" + PM_TEST_EMAIL);
    await saved("P025", () => click("Request recovery code"));
    let recovery = "";
    await expect
      .poll(
        async () => {
          recovery = await (await fetch(PM_TEST_OTP + "/recovery")).text();
          return /^\d{6}$/.test(recovery);
        },
        { timeout: 60000 },
      )
      .toBe(true);
    await page.getByLabel("Verification code").fill(recovery);
    await saved("P031", () => click("Verify contact"));
    for (const kind of ["Identity document", "Photo with document"]) {
      await page.getByLabel(kind, { exact: true }).setInputFiles({
        name: "evidence.png",
        mimeType: "image/png",
        buffer: sample,
      });
      await saved("P028", () => click("Upload " + kind.toLowerCase()));
    }
    await page.getByLabel("Full name on document").fill("Nora Ade");
    await expect
      .poll(
        async () => {
          const reply = page.waitForResponse((r) =>
            r.url().endsWith("/session/P030"),
          );
          await confirm("Submit for identity review");
          const status = (await reply).status();
          if (![409, 202].includes(status)) throw Error("recovery submission");
          return status;
        },
        { timeout: 60000, intervals: [2000, 3000] },
      )
      .toBe(202);
    await page.reload();
    await click("Lost access to your contact details?");
    await saved("P029", () => click("Check existing recovery"));
    await saved("P026", () => confirm("Cancel my recovery"));
    await page.getByText("Welcome back").waitFor();
  } catch (error) {
    console.error(JSON.stringify(seen));
    throw Error(
      "Browser assertion failed: " +
        error.name +
        " at " +
        error.stack
          ?.split("signed-browser.mjs:")
          .pop()
          ?.split(")")[0]
          .slice(0, 8),
    );
  }
} finally {
  await browser.close();
}
