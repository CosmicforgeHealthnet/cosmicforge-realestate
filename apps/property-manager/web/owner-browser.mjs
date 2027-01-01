import { chromium, expect } from "@playwright/test";
const {
  PM_TEST_ORIGIN: origin,
  PM_TEST_OTP: delivery,
  PM_TEST_EMAIL: email,
  PM_TEST_PROPERTY: property,
} = process.env;
for (const target of [origin, delivery])
  if (new URL(target).hostname !== "127.0.0.1")
    throw Error("Loopback fixture only");
const business = process.env.PM_TEST_SOURCE === "BUSINESS";
const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1366, height: 960 } });
page.setDefaultTimeout(18000);
const seen = [];
let step = "sign in";
page.on("response", (response) => {
  if (response.url().includes("/session/"))
    seen.push([response.url().split("/").pop(), response.status()]);
});
const button = (name) => page.getByRole("button", { name, exact: true });
const click = (name) => button(name).click();
const confirm = async (name) => {
  await click(name);
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Confirm", exact: true })
    .click();
};
async function submit(op, name, review = false) {
  step = name;
  const done = page.waitForResponse((r) => r.url().endsWith("/session/" + op));
  if (review) await confirm(name);
  else await click(name);
  const r = await done;
  if (!r.ok()) throw Error(op);
}
async function journey() {
  await page.goto(origin + "/manager/home");
  await page.getByLabel("Email or verified phone").fill(email);
  await click("Send code");
  await page.getByLabel("Verification code").waitFor();
  let code = "";
  await expect
    .poll(
      async () => {
        code = await (await fetch(delivery + "/otp")).text();
        return /^\d{6}$/.test(code);
      },
      { timeout: 45000 },
    )
    .toBe(true);
  await page.getByLabel("Verification code").fill(code);
  await click("Verify code");
  await click("Skip tour");
  await expect(button("Skip tour")).toHaveCount(0);
  step = "review mandate";
  await click("Portfolio");
  await click(business ? "Business mandates" : "Owner mandates");
  await page
    .getByText(business ? "Delegated management" : "Full management", {
      exact: true,
    })
    .click();
  await expect(
    page.getByText("Property " + property, { exact: true }),
  ).toBeVisible();
  if (process.env.PM_TEST_MODE === "decline") {
    const details = page.locator(
      business ? "[data-guide=P130]" : "[data-guide=P150]",
    );
    await details.getByText("Decline mandate", { exact: true }).click();
    await details
      .getByLabel("Reason", { exact: true })
      .fill("Capacity is fully committed this quarter.");
    await submit(business ? "P133" : "P154", "Confirm decline", true);
    step = "verify final response";
    const declined = details.getByText(
      business ? /Declined · Organisation status/ : /Your response · Decline/,
    );
    await expect(declined).toBeVisible();
    await page.reload();
    await click(business ? "Business mandates" : "Owner mandates");
    await page
      .getByText(business ? "Delegated management" : "Full management", {
        exact: true,
      })
      .click();
    await expect(declined).toBeVisible();
    await expect(button("Accept mandate")).toHaveCount(0);
    await expect(
      details.getByText("Decline mandate", { exact: true }),
    ).toHaveCount(0);
    return;
  }
  await submit(business ? "P131" : "P151", "Accept mandate", true);
  step = "checklist";
  await click("Work");
  await click("Manage checklists");
  await page.getByText("New checklist", { exact: true }).click();
  await page.getByLabel("Checklist name").fill("Arrival inspection");
  await page.getByLabel("What should be checked?").fill("Check entry lighting");
  await submit("P115", "Create checklist", true);
  step = "active property";
  await click("Portfolio");
  const row = page.getByText("Property · " + property.slice(-8).toUpperCase(), {
    exact: true,
  });
  await expect
    .poll(
      async () => {
        await page.reload();
        await page
          .getByRole("heading", { name: "Managed properties" })
          .waitFor();
        return row.locator("xpath=ancestor::button").count();
      },
      { timeout: 60000, intervals: [1200, 2400] },
    )
    .toBe(1);
  step = "verify current terms";
  const terms = async () => {
    await click(business ? "Business mandates" : "Owner mandates");
    await page
      .getByText(business ? "Delegated management" : "Full management", {
        exact: true,
      })
      .click();
    await expect(
      page.getByText("Property " + property, { exact: true }),
    ).toBeVisible();
  };
  await terms();
  const live = page.waitForResponse((r) =>
    r.url().endsWith("/session/" + (business ? "P132" : "P153")),
  );
  const permission = business ? "maintenance:write" : "property.view";
  await page.getByLabel("Check live permission").selectOption(permission);
  const decision = (await (await live).json()).data;
  expect(decision.allowed).toBe(true);
  await page.getByText(/The source permits this capability now/).waitFor();
  if (business) {
    expect(decision.capability).toBe(permission);
    await page
      .locator("summary")
      .filter({ hasText: "Request property maintenance" })
      .click();
    await page
      .getByLabel("What needs attention?")
      .fill("Repair the courtyard drain");
    await page
      .getByLabel("Reason for maintenance")
      .fill("Water is collecting near the door");
    const result = page.waitForResponse((r) =>
      r.url().endsWith("/session/P134"),
    );
    await submit("P134", "Send maintenance request", true);
    const record = (await (await result).json()).data.business_record;
    expect(record.property_id).toBe(property);
    expect(record.state).toBe("OPEN");
    expect(record.title).toBe("Repair the courtyard drain");
    await page.reload();
    await terms();
    await expect(page.getByText(new RegExp(record.id))).toBeVisible();
  } else {
    expect(decision.reason).toBe("GRANTED");
    expect(decision.permission_version).toBeGreaterThan(0);
    const note = "Confirmed entrance access for the upcoming inspection";
    await page
      .locator("summary")
      .filter({ hasText: "Record an activity" })
      .click();
    await page.locator('select[name="type"]').selectOption("OWNER_UPDATE");
    await page.getByLabel("Activity summary").fill(note);
    await submit("P152", "Share activity with owner", true);
    await page.reload();
    await terms();
    await expect(page.getByText(note, { exact: true })).toHaveCount(1);
  }
  await page.reload();
  await row.click();
  await page.getByRole("heading", { name: "Manage this property" }).waitFor();
  if (!business) {
    const owner = process.env.PM_TEST_PARTY;
    expect(owner).toMatch(/^[a-f0-9-]{36}$/);
    const topic = "Verify entrance lighting";
    const reopen = async () => {
      await expect(button("CF Meet conversations")).toHaveAttribute(
        "aria-expanded",
        "false",
      );
      await click("CF Meet conversations");
      const history = page.locator('[data-guide="P046"]');
      const detail = page.locator('[data-guide="P048"]');

      const result = page.waitForResponse(
        (r) => r.url().endsWith("/session/P048") && r.ok(),
      );
      await history.getByText(topic, { exact: true }).click();
      const c = (await (await result).json()).data;
      expect(c.property_id).toBe(property);
      expect(c.join_available).toBe(false);
      expect(c.external_ref).toBeFalsy();
      await detail.getByText(topic, { exact: true }).waitFor();
      return { c, detail };
    };
    step = "authorised participant list";
    await submit("P046", "CF Meet conversations");
    await page.getByText("New conversation", { exact: true }).click();
    const create = page
      .locator("details")
      .filter({ has: page.locator('summary:text-is("New conversation")') })
      .last();
    await create.locator("input[name=title]").fill(topic);
    await create.locator("select[name=purpose]").selectOption("INSPECTION");
    await submit("P047", "Create conversation", true);
    let { c, detail } = await reopen();
    expect(c.state).toBe("PENDING_EXTERNAL");
    expect(c.participants).toHaveLength(1);
    expect(c.join_reason).toBe("CF_MEET_NOT_ACTIVATED");
    await detail.getByText("Add participant", { exact: true }).click();
    await detail.locator("select[name=role]").selectOption("OWNER");
    await detail.locator("input[name=ref]").fill(owner);
    await submit("P050", "Grant participant access", true);
    ({ c, detail } = await reopen());
    expect(
      c.participants.filter(
        (p) =>
          p.participant_ref === owner && p.role === "OWNER" && !p.revoked_at,
      ),
    ).toHaveLength(1);
    const member = detail
      .locator("article")
      .filter({ hasText: owner.slice(-8) })
      .last();
    await member.getByText("Remove participant").click();
    await member
      .locator("input[name=reason]")
      .fill("Property visit is complete");
    await submit("P051", "Revoke access", true);
    ({ c, detail } = await reopen());
    expect(
      c.participants.find((p) => p.participant_ref === owner).revoked_at,
    ).toBeTruthy();
    await detail.getByText("Close conversation", { exact: true }).click();
    await detail
      .locator("input[name=reason]:visible")
      .fill("Inspection arranged by the owner");
    await submit("P049", "Close and revoke everyone", true);
    ({ c, detail } = await reopen());
    expect(c.state).toBe("CLOSED");
    expect(c.participants.every((p) => !!p.revoked_at)).toBe(true);
    await expect(detail.getByText("Add participant")).toHaveCount(0);
    if (process.env.PM_REVIEW_DIR)
      await detail.screenshot({
        path: process.env.PM_REVIEW_DIR + "/pm-conversation-closed.png",
        animations: "disabled",
      });
  }
  step = "source listings";
  const listings = page.waitForResponse((r) =>
    r.url().endsWith("/session/P126"),
  );
  await click("Listings");
  if (!(await listings).ok()) throw Error("listings");
  if (!business) {
    step = "owner listing pause";
    await page.locator("summary").filter({ hasText: "Pause listing" }).click();
    await submit("P059", "Pause listing", true);
    await page.getByRole("heading", { name: "Command receipt" }).waitFor();
    await expect(page.getByText("Committed", { exact: true })).toBeVisible();
    await click("Portfolio");
    await row.click();
    await click("Listings");
    await expect(
      page.getByText("Paused", { exact: true }).first(),
    ).toBeVisible();
    for (const [name, op] of [
      ["Buyer offers", "P247"],
      ["Sales", "P247"],
      ["Temporary access", "P290"],
      ["Review access", "P290"],
      ["Insurance claims", "P290"],
    ]) {
      step = name;
      await submit(op, name);
      await page.getByRole("heading", { name, exact: true }).waitFor();
    }
    await click("Key custody");
    await page
      .locator("summary")
      .filter({ hasText: "Record key received" })
      .click();
    const label = page.getByLabel("Key label");
    await label.fill("Entrance gate key");
    await label
      .locator("xpath=ancestor::form")
      .getByRole("combobox")
      .selectOption("PHYSICAL_KEY");
    await submit("P121", "Record receipt", true);
    await click("Key custody");
    await expect(
      page.getByText("Entrance gate key", { exact: true }),
    ).toBeVisible();
    const back = page.locator("summary").filter({ hasText: "Return to owner" });
    await back.click();
    await back
      .locator("..")
      .getByLabel("Details")
      .fill("Handed back to owner at the property");
    await submit("P123", "Record return", true);
    await click("Key custody");
    await expect(page.getByText("Returned", { exact: true })).toBeVisible();
    await page
      .locator("summary")
      .filter({ hasText: "Record key received" })
      .click();
    await label.fill("Spare entrance key");
    await label
      .locator("xpath=ancestor::form")
      .getByRole("combobox")
      .selectOption("PHYSICAL_KEY");
    await submit("P121", "Record receipt", true);
    await click("Key custody");
    const missing = page
      .locator("summary")
      .filter({ hasText: "Lost or compromised" });
    await missing.click();
    await missing
      .locator("..")
      .getByLabel("Details")
      .fill("Spare key missing after the visit. Owner notified.");
    await submit("P122", "Report compromise", true);
    await click("Key custody");
    await expect(page.getByText("Compromised", { exact: true })).toBeVisible();
    await click("Insurance incidents");
    const report = page
      .locator("summary")
      .filter({ hasText: "Report an incident" });
    await report.click();
    await report
      .locator("..")
      .getByRole("combobox")
      .selectOption("WATER_DAMAGE");
    const occurred = new Date(Date.now() - 3600000);
    await report
      .locator("..")
      .getByLabel("When it happened")
      .fill(
        new Date(+occurred - occurred.getTimezoneOffset() * 60000)
          .toISOString()
          .slice(0, 16),
      );
    await report
      .locator("..")
      .getByLabel("What happened")
      .fill("Small leak below the sink cabinet");
    await submit("P118", "Record incident", true);
    await click("Insurance incidents");
    await expect(
      page.getByText("Small leak below the sink cabinet", { exact: true }),
    ).toBeVisible();
  }
  step = "schedule inspection";
  await page.getByLabel("Task title").fill("Inspect the entry");
  await page.getByLabel("Visit type").selectOption("INSPECTION");
  await page
    .getByLabel("Inspection template")
    .selectOption({ label: "Arrival inspection" });
  const next = new Date(Date.now() + 3600000);
  await page
    .getByLabel("Starts in your local time")
    .fill(
      new Date(+next - next.getTimezoneOffset() * 60000)
        .toISOString()
        .slice(0, 16),
    );
  await submit("P075", "Create task");
  await page.getByText("Inspect the entry", { exact: true }).first().click();
  await submit("P086", "Start work");
  await submit("P081", "Open inspection");
  if (business) {
    step = "download the live inspection";
    const item = page
      .locator("summary")
      .filter({ hasText: "Check entry lighting" });
    await expect(item).toContainText("Pending");
    await click("Save for offline use");
    const local = page.getByRole("region", { name: "Offline visits" });
    await local.getByText(/Saved locally/).click();
    step = "queue the offline observation";
    await page.context().setOffline(true);
    await local.getByLabel("Offline finding").selectOption("PASS");
    await local
      .getByLabel("Field notes")
      .fill("Confirmed offline that the timer works");
    await local.getByText("Queue observation").click();
    await expect(local.getByText(/Awaiting upload/)).toBeVisible();
    expect(seen.filter(([id]) => id === "P147")).toHaveLength(0);
    if (process.env.PM_REVIEW_DIR)
      await page.screenshot({
        path: process.env.PM_REVIEW_DIR + "/pm-business-offline.png",
        fullPage: true,
      });
    step = "reconnect and confirm the same observation";
    const uploaded = page.waitForResponse((r) =>
      r.url().endsWith("/session/P147"),
    );
    await page.context().setOffline(false);
    expect((await uploaded).ok()).toBe(true);
    await expect(local.getByText(/· Confirmed/)).toBeVisible();
    await local.getByText("Remove local copy").click();
    await expect(local).toHaveCount(0);
    const synced = page.waitForResponse((r) =>
      r.url().endsWith("/session/P076"),
    );
    await page.reload();
    step = "authoritative note";
    const current = (await (await synced).json()).data;
    expect(current.inspection.responses[0].note).toBe(
      "Confirmed offline that the timer works",
    );
    step = "saved observation editor";
    await expect(item).toContainText("Pass");
    await item.click();
    await expect(item.locator("..").locator("textarea[name=note]")).toHaveValue(
      "Confirmed offline that the timer works",
    );
    expect(seen.filter(([id]) => id === "P147")).toHaveLength(1);
  } else {
    await page
      .locator("summary")
      .filter({ hasText: "Check entry lighting" })
      .click();
    await page.getByRole("combobox", { name: "Result" }).selectOption("PASS");
    await page
      .getByLabel("Notes", { exact: true })
      .fill("Entry light and timer working");
    await submit("P083", "Save observation");
  }
  if (business) {
    step = "task evidence";
    await page
      .locator("summary")
      .filter({ hasText: "Add task evidence" })
      .click();
    const captured = new Date(Date.now() - 120000);
    await page
      .getByLabel("When was this captured?")
      .fill(
        new Date(+captured - captured.getTimezoneOffset() * 60000)
          .toISOString()
          .slice(0, 16),
      );
    const fixture = await (await page.request.get(origin + "/mark.png")).body();
    await page.getByLabel("Supporting file", { exact: true }).setInputFiles({
      name: "test.png",
      mimeType: "image/png",
      buffer: fixture,
    });
    await submit("P080", "Attach evidence");
    step = "attached photo readback";
    await expect(page.getByText("Photo", { exact: true })).toHaveCount(1);
  }
  await submit("P082", "Finish inspection", true);
  await submit("P087", "Submit for review", true);
  await expect(
    page.getByText("Evidence submitted", { exact: true }).first(),
  ).toBeVisible();
  if (process.env.PM_REVIEW_DIR)
    await page.screenshot({
      path:
        process.env.PM_REVIEW_DIR +
        (business
          ? "/pm-business-inspection.png"
          : "/pm-inspection-signed.png"),
      fullPage: true,
    });
  step = "activity chart";
  await click("Home");
  await page.getByLabel("Task activity period").selectOption("7");
  const day = page
    .locator(".readout")
    .getByRole("button", { name: /^Completed/ });
  const filtered = page.waitForResponse(
    (r) =>
      r.url().endsWith("/session/P074") &&
      r.request().postDataJSON().query.activity === "COMPLETED",
  );
  await day.click();
  expect((await filtered).status()).toBe(200);
  await page.getByRole("heading", { name: /Completed on .* UTC/ }).waitFor();
  step = "work order";
  await click("Portfolio");
  await row.click();
  await page
    .locator("summary")
    .filter({ hasText: "Request maintenance" })
    .click();
  await page.getByLabel("Issue", { exact: true }).fill("Kitchen leak");
  await page
    .getByLabel("Describe the problem")
    .fill("Water is collecting below the kitchen sink");
  await submit("P059", "Request maintenance", true);
  await page.getByRole("heading", { name: "Command receipt" }).waitFor();
  await expect
    .poll(
      async () => {
        if (await page.getByText("Committed", { exact: true }).count())
          return true;
        await click("Check progress");
        return false;
      },
      { timeout: 45000, intervals: [1200, 2500] },
    )
    .toBe(true);
  await click("Return to inbox");
  step = "check scoped command history";
  await page.getByLabel("Action status").selectOption("COMMITTED");
  const history = page.locator('section[data-guide="P058"]');
  await history
    .getByText("Maintenance create", { exact: true })
    .first()
    .click();
  await page.getByRole("heading", { name: "Command receipt" }).waitFor();
  await expect(page.getByText("Committed", { exact: true })).toBeVisible();
  await expect(page.getByText(/Only the outcome is available/)).toHaveCount(0);
  await click("Return to inbox");
  await click("Portfolio");
  await row.click();
  await click("Maintenance");
  await expect(
    page.getByText("Kitchen leak", { exact: true }).first(),
  ).toBeVisible();
  if (business) {
    const read = page.waitForResponse((r) => r.url().endsWith("/session/P127"));
    await click("Work orders");
    expect((await read).status()).toBe(200);
    await page
      .getByRole("heading", { name: "Work orders", exact: true })
      .waitFor();
  }
  if (business) {
    step = "inspection report";
    await click("Reports");
    const properties = page.getByLabel("Filter by property");
    await expect(properties).toContainText(property.slice(-8));
    await properties.selectOption({ index: 1 });
    await page.getByLabel("Report type").selectOption("INSPECTION");
    const localDate = (offset) => {
      const t = new Date(Date.now() + offset);
      return new Date(+t - t.getTimezoneOffset() * 60000)
        .toISOString()
        .slice(0, 16);
    };
    await page.getByLabel("Period start").fill(localDate(-3600000));
    await page.getByLabel("Period end").fill(localDate(120000));
    await page
      .getByLabel("Summary", { exact: true })
      .fill("Arrival inspection and follow-up");
    await submit("P240", "Generate draft");
    await page.getByRole("heading", { name: "Review draft" }).waitFor();
    await expect(
      page.getByText("Inspect the entry", { exact: true }).first(),
    ).toBeVisible();
    const refreshed = page.waitForResponse((r) =>
      r.url().endsWith("/session/P241"),
    );
    await submit("P244", "Regenerate snapshot", true);
    expect((await refreshed).ok()).toBe(true);
    await page.getByLabel(/I have reviewed this version/).check();
    await submit("P245", "Submit report", true);
    await page.getByRole("heading", { name: "Submitted report" }).waitFor();
    await page
      .getByLabel("Comment", { exact: true })
      .fill("Cabinet leak was reported for maintenance.");
    await submit("P242", "Post reply");
    await expect(
      page.getByText("Cabinet leak was reported for maintenance.", {
        exact: true,
      }),
    ).toBeVisible();
    if (process.env.PM_REVIEW_DIR)
      await page.screenshot({
        path: process.env.PM_REVIEW_DIR + "/pm-business-report.png",
        fullPage: true,
      });
    step = "render and scan the submitted report";
    let downloaded;
    page.on("download", (d) => {
      downloaded = d;
    });
    for (let i = 0; i < 36; i++) {
      const waiting = page.waitForResponse((r) =>
        r.url().endsWith("/session/P243"),
      );
      await click("Download PDF");
      const result = await waiting;
      if (result.ok()) break;
      if (
        result.status() !== 409 ||
        (await result.json()).error?.code !== "DOCUMENT_NOT_READY"
      )
        throw Error("Report unavailable");
      await page.waitForTimeout(3000);
    }
    await expect.poll(() => !!downloaded, { timeout: 20000 }).toBe(true);
    const stream = await downloaded.createReadStream();
    const chunks = [];
    for await (const chunk of stream) chunks.push(chunk);
    const raw = Buffer.concat(chunks).toString("latin1");
    expect(raw.startsWith("%PDF-")).toBe(true);
    expect(raw.includes("Content digest")).toBe(true);
    expect(raw.trim().endsWith("%%EOF")).toBe(true);
    await downloaded.delete();
  }
}
try {
  await journey();
  await click("Sign out");
  await page.getByText("Welcome back").waitFor();
  console.log(JSON.stringify(seen));
} catch (error) {
  console.error(JSON.stringify(seen));
  throw Error(
    "Mandate journey failed at " +
      step +
      " (" +
      error.name +
      ") " +
      error.stack?.split("owner-browser.mjs:").pop()?.split(")")[0].slice(0, 8),
  );
} finally {
  await browser.close();
}
