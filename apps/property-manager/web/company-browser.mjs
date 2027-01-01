import { chromium, expect } from "@playwright/test";
const {
  PM_TEST_ORIGIN: origin,
  PM_TEST_OTP: delivery,
  PM_REP,
  PM_STAFF,
  PM_REP_PHONE,
  PM_STAFF_PHONE,
} = process.env;
for (const address of [origin, delivery])
  if (new URL(address).hostname !== "127.0.0.1")
    throw Error("Loopback fixture only");
const browser = await chromium.launch();
const seen = [];
let stage = "start";
try {
  const rep = await browser.newPage(),
    staff = await browser.newPage();
  for (const p of [rep, staff]) {
    p.setDefaultTimeout(20000);
    p.on("response", (r) => {
      if (r.url().includes("/session/"))
        seen.push([r.url().split("/").pop(), r.status()]);
    });
  }
  const button = (p, name) => p.getByRole("button", { name, exact: true });
  const click = (p, name) => button(p, name).click();
  const confirm = async (p, name) => {
    await click(p, name);
    await p
      .getByRole("dialog")
      .getByRole("button", { name: "Confirm", exact: true })
      .click();
  };
  const saved = async (p, ref, fn) => {
    stage = ref;
    const response = p.waitForResponse(
      (r) => r.url().endsWith("/session/" + ref),
      { timeout: 45000 },
    );
    await fn();
    if (!(await response).ok()) throw Error(ref);
  };
  const delivered = async (path, prev = "") => {
    let secret = "";
    await expect
      .poll(
        async () => {
          secret = await (await fetch(delivery + "/" + path)).text();
          return !!secret && secret !== prev;
        },
        { timeout: 60000 },
      )
      .toBe(true);
    return secret;
  };
  const register = async (p, manager, query = "") => {
    stage = manager ? "company registration" : "staff registration";
    await p.goto(origin + "/manager/home" + query);
    if (manager) {
      await click(p, "Create a manager account");
      await p
        .getByLabel("How will you work?")
        .selectOption("COMPANY_REPRESENTATIVE");
    }
    await p.getByLabel("Full name").fill(manager ? "Alex Morgan" : "Ivy Banks");
    if (!manager && p.url().includes("token")) throw Error("invite retained");
    await p
      .getByLabel("Email", { exact: true })
      .fill(manager ? PM_REP : PM_STAFF);
    await p
      .getByLabel("Phone with country code")
      .fill(manager ? PM_REP_PHONE : PM_STAFF_PHONE);
    await saved(p, "P039", () => click(p, "Send code"));
    const code = await delivered(manager ? "representative" : "employee");
    await p.getByLabel("Verification code").fill(code);
    await saved(p, "P035", () => click(p, "Verify code"));
    await click(p, "Skip tour");
    await expect(p.getByText("Skip tour")).toHaveCount(0);
    return code;
  };
  const previous = await register(rep, true);
  await click(rep, "Team");
  await rep.getByLabel("Legal name").fill("Field House Ltd");
  await rep.getByLabel("Registration number").fill("RC7654321");
  await rep.getByLabel("Two-letter country code").fill("NG");
  await saved(rep, "P090", () => click(rep, "Create firm"));
  const choose = async (p) => {
    const workspace = p.getByLabel("Workspace", { exact: true });
    await expect(workspace.locator("option")).toHaveCount(2);
    await workspace.selectOption({ index: 1 });
    await click(p, "Skip tour");
    await expect(p.getByText("Skip tour")).toHaveCount(0);
  };
  stage = "choose company";
  await choose(rep);
  await click(rep, "Practice");
  await saved(rep, "P263", () => confirm(rep, "Open verification case"));
  await rep.getByLabel("Verification document").setInputFiles({
    name: "company.pdf",
    mimeType: "application/pdf",
    buffer: Buffer.from(
      "%PDF-1.7\n" + "certificate of incorporation ".repeat(200),
    ),
  });
  await click(rep, "Attach evidence");
  await rep.getByText(/Evidence attached/).waitFor({ timeout: 60000 });
  await saved(rep, "P266", () => confirm(rep, "Submit verification"));
  await expect
    .poll(
      async () => {
        if (await rep.getByText("Verified", { exact: true }).count())
          return true;
        await click(rep, "Refresh");
        return false;
      },
      { timeout: 75000, intervals: [1800, 3000] },
    )
    .toBe(true);
  stage = "team";
  await click(rep, "Team");
  await click(rep, "Company");
  await rep.getByLabel("Trading name").fill("Field House Lagos");
  await saved(rep, "P092", () => click(rep, "Save trading name"));
  await click(rep, "Company");
  await expect(rep.getByLabel("Trading name")).toHaveValue("Field House Lagos");
  await rep.getByText("Add a branch", { exact: true }).click();
  await rep.getByLabel("Branch name").fill("Lekki");
  await rep.getByLabel("Region code").fill("NG-LA");
  await rep.getByLabel("City", { exact: true }).fill("Lagos");
  await saved(rep, "P094", () => click(rep, "Create branch"));
  await click(rep, "Company");
  await rep.getByText("Add a team", { exact: true }).click();
  await rep.getByLabel("Team name").fill("Field");
  await rep.locator('select[name="branch"]:visible').selectOption({ index: 1 });
  await saved(rep, "P106", () => click(rep, "Create team"));
  await click(rep, "Invitations");
  await rep.getByText("Confirm your identity for sensitive changes").click();
  await saved(rep, "P040", () => click(rep, "Request a security code"));
  await rep
    .getByLabel(/Code sent to/)
    .fill(await delivered("representative", previous));
  await saved(rep, "P041", () => click(rep, "Verify security code"));
  await click(rep, "Roles");
  await rep.getByText("Create a role", { exact: true }).click();
  await rep.getByLabel("Role name").fill("Site reviewer");
  await rep.getByLabel("Short code").fill("SITE_REVIEWER");
  await rep.getByLabel("Perform inspections").check();
  await saved(rep, "P099", () => confirm(rep, "Create role"));
  await click(rep, "Roles");
  const reviewer = rep.locator("summary").filter({ hasText: "Site reviewer" });
  await reviewer.click();
  await expect(reviewer.locator("..").getByRole("listitem")).toHaveText([
    "Perform inspections",
  ]);
  await click(rep, "Invitations");
  const withdrawn = PM_STAFF.replace("staff-", "reserve-");
  await rep.getByLabel("Work email").fill(withdrawn);
  await rep
    .locator('select[name="role"]:visible')
    .selectOption({ label: "Site reviewer" });
  await saved(rep, "P103", () => confirm(rep, "Send staff invitation"));
  await click(rep, "Invitations");
  const history = rep.locator("article").filter({ hasText: withdrawn });
  await saved(rep, "P104", () => confirm(rep, "Withdraw invitation"));
  await click(rep, "Invitations");
  await expect(history).toContainText(/revoked/i);
  await expect(history.getByRole("button")).toHaveCount(0);
  await rep.getByLabel("Work email").fill(PM_STAFF);
  await rep
    .locator('select[name="role"]:visible')
    .selectOption({ label: "Field inspector" });
  await rep.locator('select[name="branch"]:visible').selectOption({ index: 1 });
  await rep.locator('select[name="team"]:visible').selectOption({ index: 1 });
  await saved(rep, "P103", () => confirm(rep, "Send staff invitation"));
  stage = "delivery";
  const query = await delivered("invite");
  await register(staff, false, "?" + query);
  await saved(staff, "P257", () => confirm(staff, "Accept staff invitation"));
  stage = "employee";
  await choose(staff);
  await expect(button(staff, "Finance")).toHaveCount(0);
  await expect(button(staff, "Team")).toHaveCount(0);
  await click(rep, "Refresh");
  await click(rep, "Schedule");
  await rep.getByText("Schedule a shift", { exact: true }).click();
  const member = rep.locator('select[name="member"]:visible');
  const employee = await member
    .locator("option")
    .filter({ hasText: "Ivy Banks" })
    .getAttribute("value");
  await member.selectOption(employee);
  const local = (hours) => {
    const date = new Date(Date.now() + hours * 3600000);
    return new Date(date.getTime() - date.getTimezoneOffset() * 60000)
      .toISOString()
      .slice(0, 16);
  };
  await rep.getByLabel("Starts", { exact: true }).fill(local(24));
  await rep.getByLabel("Ends within 24 hours").fill(local(28));
  await saved(rep, "P256", () => click(rep, "Schedule shift"));
  await rep.getByText("Ivy Banks · Regular", { exact: true }).waitFor();
  await click(rep, "Members");
  const ivy = rep.locator("summary").filter({ hasText: "Ivy Banks" });
  await ivy.click();
  await rep
    .locator('select[name="role"]:visible')
    .selectOption({ label: "Site reviewer" });
  await saved(rep, "P096", () => confirm(rep, "Update membership"));
  await click(rep, "Members");
  await expect(ivy).toContainText(/site reviewer/i);
  await ivy.click();
  await rep
    .locator("summary:visible")
    .filter({ hasText: "Remove member" })
    .click();
  await rep
    .getByRole("textbox", { name: "Reason", exact: true })
    .fill("Assignment ended");
  await saved(rep, "P097", () => confirm(rep, "Remove Ivy Banks"));
  stage = "active workspace must close on removal without interaction";
  await staff.getByText(/Access to this firm is no longer available/).waitFor();
  await click(staff, "Return home");
  for (const p of [rep, staff]) {
    await p.locator("aside").getByText("Sign out", { exact: true }).click();
    await p.getByText("Welcome back").waitFor();
  }
} catch (e) {
  console.error(JSON.stringify(seen));
  throw new Error(
    "Company assertion failed at " +
      stage +
      " " +
      e.name +
      " " +
      e.stack?.split("company-browser.mjs:").pop()?.split(")")[0].slice(0, 8),
  );
} finally {
  await browser.close();
}
