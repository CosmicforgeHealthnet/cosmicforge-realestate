import { test, expect, type Page } from "@playwright/test";
import axe from "axe-core";

async function inspect(page: Page, target: string) {
  const result = await page.evaluate(async () => {
    const report = await (window as Window & { axe?: typeof axe }).axe!.run(document, {
      runOnly: { type: "tag", values: ["wcag2a","wcag2aa","wcag21a","wcag21aa","wcag22aa"] },
    });
    return report.violations.map(rule => ({
      rule: rule.id,
      targets: rule.nodes.map(n => n.target),
    }));
  });
  expect.soft(result, target).toEqual([]);
  expect.soft(await page.evaluate(()=>document.documentElement.scrollWidth <= innerWidth),target+" fits").toBe(true);
}

test("audits authenticated workspace and tool discovery",async({page},run)=>{
  const timings: Record<string,number>={};
  const button=(name:string)=>page.getByRole("button",{name,exact:true});
  const started=Date.now();
  await page.goto("/");
  await expect(page.getByLabel("Email or phone number")).toBeVisible();
  timings.launch=Date.now()-started;
  const login=Date.now();
  await page.getByLabel("Email or phone number").fill("ada@example.test");
  await button("Send sign-in code").click();
  await page.getByLabel("One-time code").fill("123456");
  await button("Verify code").click();
  await expect(button("Personal Personal · owner")).toBeVisible();
  timings.signIn=Date.now()-login;
  const personal=Date.now();
  await button("Personal Personal · owner").click();
  await button("Maybe later").click();
  await expect(button("Draft")).toBeVisible();
  timings.personal=Date.now()-personal;
  await page.evaluate(axe.source);
  await inspect(page,"Personal dashboard");
  const directory=Date.now();
  await button("All tools").click();
  await expect(page.getByRole("searchbox")).toBeFocused();
  timings.openTools=Date.now()-directory;
  await inspect(page,"Personal tools");
  await page.keyboard.press("Escape");
  const switchStart=Date.now();
  await button("Switch workspace").click();
  await page.getByRole("button",{name:/Lagoon Homes/}).click();
  await expect(page.getByRole("heading",{name:"Overview",exact:true})).toBeVisible();
  timings.switchWorkspace=Date.now()-switchStart;
  await inspect(page,"Staff dashboard");
  await button("All tools").click();
  await inspect(page,"Staff tools");
  console.log(run.project.name+" fixture timings (ms)",JSON.stringify(timings));
  await run.attach("fixture-timings-ms",{body:JSON.stringify(timings),contentType:"application/json"});
});
