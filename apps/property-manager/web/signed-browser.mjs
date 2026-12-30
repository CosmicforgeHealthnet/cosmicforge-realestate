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
    await page.getByText("Sign out", { exact: true }).click();
    await page.getByText("Welcome back").waitFor();
    expect(seen).toContainEqual(["P270", 200]);
    expect(seen).toContainEqual(["P035", 200]);
    expect(
      seen
        .slice(seen.findIndex(([ref]) => ref === "P035"))
        .filter(([, s]) => s >= 400),
    ).toEqual([]);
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
