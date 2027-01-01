import { chromium, expect } from "@playwright/test";
const {
  PM_TEST_ORIGIN: first,
  PM_TEST_SECOND: second,
  PM_TEST_EMAIL: email,
  PM_TEST_PHONE: phone,
  PM_TEST_OTP: delivery,
} = process.env;
for (const target of [first, second, delivery])
  if (new URL(target).hostname !== "127.0.0.1")
    throw Error("Loopback fixture only");
const browser = await chromium.launch();
const context = await browser.newContext();
const seen = [];
let step = "registration";
async function open(origin) {
  const page = await context.newPage();
  page.on("response", (r) => {
    if (r.url().includes("/session/"))
      seen.push([r.url().split("/").pop(), r.status()]);
  });
  await page.goto(origin);
  return page;
}
const home = (page) =>
  page.getByRole("heading", { name: "Today, Nora" }).waitFor();
try {
  const page = await open(first);
  await page.getByText("Create a manager account").click();
  await page.getByLabel("Full name").fill("Nora Ade");
  await page.getByLabel("Email", { exact: true }).fill(email);
  await page.getByLabel("Phone with country code").fill(phone);
  await page.getByText("Send code").click();
  await page.getByLabel("Verification code").waitFor();
  let otp = "";
  await expect
    .poll(
      async () => {
        otp = await (await fetch(delivery + "/otp")).text();
        return /^\d{6}$/.test(otp);
      },
      { timeout: 45000 },
    )
    .toBe(true);
  await page.getByLabel("Verification code").fill(otp);
  await page.getByText("Verify code").click();
  await home(page);
  await page.getByText("Skip tour").click();
  await expect(page.getByText("Skip tour")).toHaveCount(0);
  await page.close();
  step = "session cookie";
  const cookies = await context.cookies(first);
  const cookie = cookies.find((c) => c.name === "pm_local");
  if (!cookie?.httpOnly || cookie.sameSite !== "Strict") throw Error();
  // Close every tab so foreground polling cannot refresh in advance.
  await new Promise((resolve) => setTimeout(resolve, 47000));
  step = "concurrent restoration";
  const [one, two] = await Promise.all([open(first), open(second)]);
  await Promise.all([home(one), home(two)]);
  for (const tab of [one, two])
    await expect(tab.getByText("Skip tour")).toHaveCount(0);
  step = "session revocation";
  await two.locator("aside").getByText("Sign out", { exact: true }).click();
  await two.getByLabel("Email or verified phone").waitFor();
  await one.reload();
  await one.getByLabel("Email or verified phone").waitFor();
  console.log(JSON.stringify(seen));
} catch (error) {
  console.error(JSON.stringify(seen));
  throw Error("Session test failed at " + step + " " + error.name);
} finally {
  await browser.close();
}
