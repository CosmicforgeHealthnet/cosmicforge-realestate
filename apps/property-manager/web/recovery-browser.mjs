import { chromium, expect } from "@playwright/test";
const {
  PM_TEST_ORIGIN: origin,
  PM_TEST_OTP: delivery,
  PM_TEST_EMAIL: email,
} = process.env;
for (const target of [origin, delivery])
  if (new URL(target).hostname !== "127.0.0.1")
    throw Error("Loopback fixture only");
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
try {
  await page.goto(origin + "/manager/home");
  const PM_TEST_OTP = delivery;
  const PM_TEST_EMAIL = process.env.PM_TEST_PREVIOUS;
  const saved = async (op, action) => {
    step = op;
    const pending = page.waitForResponse((r) =>
      r.url().endsWith("/session/" + op),
    );
    await action();
    const res = await pending;
    if (!res.ok()) throw Error(op);
    return res;
  };
  const contact = async (phase) => {
    const reply = await fetch(delivery + "/review", {
      method: "POST",
      headers: { "X-PM-Test": phase },
    });
    expect(reply.ok).toBeTruthy();
    return reply.text();
  };
  await page.getByText("Welcome back").waitFor();
  const sample = await page.locator("img.mark").screenshot();
  await click("Lost access to your contact details?");
  await page.getByLabel("Previous email or phone").fill(PM_TEST_EMAIL);
  await page.getByLabel("Contact you can access now").fill(email);
  await saved("P025", () => click("Request recovery code"));
  let recovery = "";
  await expect
    .poll(
      async () => {
        recovery = await (await fetch(PM_TEST_OTP + "/otp")).text();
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
    if (kind === "Identity document") {
      await page.reload();
      await click("Lost access to your contact details?");
      await saved("P029", () => click("Check existing recovery"));
      await page
        .getByText("Identity document · Uploaded for scanning")
        .waitFor();
    }
  }
  await page.getByLabel("Full name on document").fill("Ada Person");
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

  await page.getByText(/reviewing your documents/).waitFor();
  await contact("review");
  step = "wait for contact protection period";
  await expect
    .poll(
      async () => {
        const r = await saved("P029", () => click("Refresh recovery status"));
        const data = (await r.json()).data;
        if (!["IN_REVIEW", "APPROVED", "COMPLETED"].includes(data.status))
          throw Error("unexpected decision");
        if (data.status === "APPROVED") expect(data.ready_at).toBeTruthy();
        return data.status;
      },
      { timeout: 180000, intervals: [2000, 3500, 5000] },
    )
    .toBe("COMPLETED");
  await page.getByText(/Previous sessions have been closed/).waitFor();
  await expect(button("Cancel my recovery")).toHaveCount(0);
  expect(
    (await page.context().cookies()).some((c) => c.name.endsWith("-recovery")),
  ).toBe(false);
  const account = await contact("completed");
  if (process.env.PM_REVIEW_DIR)
    await page.screenshot({
      path: process.env.PM_REVIEW_DIR + "/pm-restored.png",
      animations: "disabled",
      fullPage: true,
    });
  await click("Back to sign in");
  await page.getByLabel("Email or verified phone").fill(email);
  await saved("P034", () => click("Send code"));
  let next = "";
  await expect
    .poll(
      async () => {
        next = await (await fetch(delivery + "/otp")).text();
        return /^\d{6}$/.test(next) && next !== recovery;
      },
      { timeout: 45000 },
    )
    .toBeTruthy();
  await page.getByLabel("Verification code").fill(next);
  const me = page.waitForResponse((r) => r.url().endsWith("/session/P142"));
  await saved("P035", () => click("Verify code"));
  const user = (await (await me).json()).data;
  if (user.id !== account || user.email !== email)
    throw Error("recovered account mismatch");
  const restored = page.waitForResponse((r) =>
    r.url().endsWith("/session/P142"),
  );
  await page.reload();
  if ((await (await restored).json()).data.id !== account)
    throw Error("restore changed account");
  await click("Skip tour");
  await click("Sign out");
  await page.getByText("Welcome back").waitFor();
  console.log(JSON.stringify(seen));
} catch (error) {
  console.error(JSON.stringify(seen));
  throw Error(
    "Recovery failed at " +
      step +
      " (" +
      error.name +
      ") " +
      error.stack
        ?.split("recovery-browser.mjs:")
        .pop()
        ?.split(")")[0]
        .slice(0, 8),
  );
} finally {
  await browser.close();
}
