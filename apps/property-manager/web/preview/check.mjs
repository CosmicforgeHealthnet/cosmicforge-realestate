import { chromium, webkit, firefox, expect } from "@playwright/test";
import { AxeBuilder } from "@axe-core/playwright";
import { readFileSync, mkdirSync } from "node:fs";
import { join } from "node:path";
const data = JSON.parse(readFileSync("../preview/scenarios.json", "utf8"));
const results = process.env.PM_PREVIEW_REPORT_DIR || "dist-preview/reviews";
mkdirSync(results, { recursive: true });
const widths = [
  320, 360, 375, 390, 414, 430, 480, 600, 620, 621, 768, 820, 830, 831, 1024,
  1060, 1061, 1280, 1366, 1440, 1536, 1920, 2560,
];
for (const engine of [chromium, firefox, webkit]) {
  if (process.env.ENGINE && engine.name() !== process.env.ENGINE) continue;
  const b = await engine.launch();
  try {
    const context = await b.newContext({
      reducedMotion: "reduce",
      colorScheme: "light",
    });
    const p = await context.newPage();
    p.setDefaultTimeout(25000);
    async function resize(width, height) {
      console.log(engine.name(), width, height);
      // Wait until the previous resize has painted before changing viewport.
      await p.evaluate(
        () =>
          new Promise((resolve) => requestAnimationFrame(() => resolve(true))),
      );
      await p.setViewportSize({ width, height });
      await expect.poll(() => p.evaluate(() => window.innerWidth)).toBe(width);
    }
    const errors = [];
    p.on("pageerror", (e) => errors.push(e.message));
    p.on("request", (r) => {
      if (
        !r.url().startsWith("http://127.0.0.1:4366/") &&
        !r.url().startsWith("data:")
      )
        errors.push(r.url());
    });
    const btn = (name) =>
      p.getByRole("button", { name, exact: typeof name === "string" });
    const click = async (name) => {
      const dialog = p.locator("dialog[open]");
      if (await dialog.count())
        return dialog
          .getByRole("button", { name, exact: typeof name === "string" })
          .first()
          .click();
      return btn(name).first().click();
    };
    const nav = async (name) => {
      if (
        p.viewportSize().width <= 1060 &&
        !["Overview", "Portfolio", "Work", "Inbox"].includes(name)
      )
        await click("More");
      const root =
        p.viewportSize().width > 1060
          ? "aside"
          : (await p.locator("dialog").count())
            ? "dialog"
            : ".bottom";
      await p
        .locator(root)
        .getByRole("button", { name: new RegExp("^" + name) })
        .first()
        .click();
    };
    async function check(name) {
      await p.evaluate(() => document.fonts.ready);
      const overflow = await p.evaluate(() =>
        [document.documentElement, ...document.querySelectorAll("dialog[open]")]
          .filter((el) => el.scrollWidth > el.clientWidth + 1)
          .map((el) => el.tagName),
      );
      expect(overflow, name).toEqual([]);
      expect(errors).toEqual([]);
    }
    async function snap(name) {
      if (engine === chromium)
        await p.screenshot({ path: join(results, name + ".png") });
    }
    async function axe(name) {
      if (engine !== chromium) return;
      const scan = await new AxeBuilder({ page: p })
        .withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa"])
        .analyze();
      if (scan.violations.length)
        console.log(
          name,
          scan.violations.map((r) => [r.id, r.nodes[0].target.join(" ")]),
        );
      expect(scan.violations.length).toBe(0);
    }
    await p.goto("http://127.0.0.1:4366/");
    await expect(p.getByText("Today, Ada")).toBeVisible();
    for (const width of widths) {
      await resize(width, width < 600 ? 820 : 960);
      await check("Home " + width);
      if ([320, 390, 820, 1440].includes(width))
        await snap("overview-" + width);
    }
    await resize(1440, 940);
    await axe("home");
    await click("Toggle theme");
    await snap("overview-dark");
    await axe("dark");
    await click("Toggle theme");
    await click("New task");
    await p.getByLabel("Title", { exact: true }).fill("Inspect water tank");
    await p
      .locator("dialog")
      .getByRole("combobox", { name: "Priority", exact: true })
      .selectOption("High");
    await p
      .locator("dialog")
      .getByRole("combobox", { name: "Day", exact: true })
      .selectOption("Tomorrow");
    await click("Review details");
    await expect(
      p.locator("dialog dl").getByText("High", { exact: true }),
    ).toBeVisible();
    await click("Create task");
    await expect(
      p.locator("dialog").getByText("Inspect water tank"),
    ).toBeVisible();
    await click("Start inspection");
    await click("Review details");
    await click("Start inspection");
    await expect(p.locator("dialog").getByText("In progress")).toBeVisible();
    await expect(
      p.locator("dialog").getByText("Tomorrow", { exact: true }),
    ).toBeVisible();
    await snap("sample-visit");
    await p.keyboard.press("Escape");
    await nav("Appointments");
    await click(/Palm Court annual extension/);
    await click("Decline");
    await p.getByLabel("Reason").fill("Unavailable next month");
    await click("Review details");
    await click("Decline");
    await expect(
      p.locator("dialog").getByText("Declined", { exact: true }),
    ).toBeVisible();
    await expect(
      p.locator("dialog").getByRole("button", { name: /agreement|accept/i }),
    ).toHaveCount(0);
    await p.keyboard.press("Escape");
    await nav("Finance");
    await click(/Released earnings/);
    for (const action of ["Review payout", "Request payout"]) {
      await click(action);
      await click("Review details");
      await click(action);
    }
    await expect(
      p.locator("dialog").getByText("Pending approval", { exact: true }),
    ).toBeVisible();
    await p.keyboard.press("Escape");
    await expect(
      p.locator("main").getByText("₦860,000", { exact: true }),
    ).toBeVisible();
    await nav("Portfolio");
    await check("Portfolio");
    await snap("portfolio");
    await axe("portfolio");
    await click(/Harbour House/);
    await click("Refresh authority");
    await expect(p.getByText("Fresh", { exact: true }).first()).toBeVisible();
    await nav("Overview");
    await click("Open guide");
    await click(/Explore your portfolio/);
    await click("Mark reviewed");
    await click("Pause guide");
    await click(/Account and workspace/);
    await click(/Company lead/);
    for (const width of [1440, 390, 320]) {
      await resize(width, width === 320 ? 590 : 890);
      for (const m of data.modules) {
        await nav(m.name);
        await check(m.name + " " + width);
        if (width !== 320) await snap(m.id + "-" + width);
        if (!["home", "portfolio"].includes(m.id)) {
          await p.locator("main button.row").first().click();
          await check("Details " + m.name);
          await p.keyboard.press("Escape");
        }
      }
    }
    await click(/Account and workspace/);
    await click(/Field officer/);
    await nav("Work");
    await click("Work offline");
    await p.locator("main button.row").first().click();
    await click("Save for offline");
    await check("field");
    await p.keyboard.press("Escape");
    await click("More");
    await expect(
      p.locator("dialog").getByText("Finance", { exact: true }),
    ).toHaveCount(0);
    await p.keyboard.press("Escape");
    await click(/Account and workspace/);
    await click("Sign out");
    await snap("entry");
    await click("Show sample code");
    await p.getByLabel("Six-digit code").fill("123456");
    await click("Verify code");
    await expect(p.getByText("Today, Ada")).toBeVisible();
    await check("auth");
    console.log(
      engine.name(),
      widths.length,
      "widths,",
      data.modules.length,
      "sections, interactive checks passed",
    );
  } finally {
    await b.close();
  }
}
