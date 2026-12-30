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
  await page.getByRole("button", { name: /^Iroko Estates Company/ }).click();
  await page.getByRole("button", { name: "Team and access" }).click();
  await expect(page.getByText("Fixture employee", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Back to overview" }).click();
  await page.getByRole("navigation", { name: "Workspace" }).getByRole("button", { name: "Portfolio" }).click();
  await expect(page.locator("code").filter({ hasText: "0193bc5e-f780-7000-8000-000000000007" })).toBeVisible();
  await page.getByRole("button", { name: "Switch workspace" }).click();
  await page.getByRole("button", { name: /Lagoon Homes/ }).click();
  await expect(page.getByRole("heading", { name: "Overview", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Team and access" })).toHaveCount(0);
  await expect(page.getByText("Fixture employee", { exact: true })).toHaveCount(0);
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

test("enquiries respect current stages and only offer allowed decisions", async ({page})=>{
  await enter(page);
  await confirm(page);
  const button = (name:string)=>page.getByRole("button",{name,exact:true});
  await page.getByRole("button", { name: "Personal Personal" }).click();
  await button("Enquiries").click();
  await page.getByLabel("Stage").selectOption("QUALIFIED");
  await expect(page.getByText(/^No enquiries match/)).toBeVisible();
  await page.getByLabel("Stage").selectOption("NEW");
  await page.getByRole("button",{name:/Enquiry fixture/}).click();
  await expect(button("Acknowledge enquiry")).toBeVisible();
  await expect(button("Mark as qualified")).toHaveCount(0);
  await page.getByText("Close enquiry",{exact:true}).click();
  await expect(button("Confirm closure")).toBeDisabled();
  await expect(page.getByLabel("Outcome").locator("option[value=CLOSED_WON]")).toHaveCount(0);
  await page.getByLabel("Outcome").selectOption("CLOSED_LOST");
  await expect(page.getByLabel("Reason")).toHaveAttribute("required","");
});

test("viewing decisions require consent evidence and customer acceptance of a proposed time",async({page})=>{
  await enter(page);
  await confirm(page);
  const button=(name:string)=>page.getByRole("button",{name,exact:true});
  await page.getByRole("button",{name:"Personal Personal"}).click();
  await button("Viewings").click();
  await page.getByRole("button",{name:/Appointment fixture/}).click();
  await expect(button("Confirm no-show")).toHaveCount(0);
  await page.getByLabel("Occupant consent reference").fill("notice-11");
  await button("Record consent").click();
  await expect(page.getByText("Occupant consent recorded")).toBeVisible();
  await page.getByText("Propose a new time",{exact:true}).click();
  await page.getByLabel("Proposed start").fill("2035-02-03T11:00");
  await page.getByLabel("Proposed end").fill("2035-02-03T18:00");
  await button("Send time proposal").click();
  await expect(page.getByText(/up to four hours long/)).toBeVisible();
  await page.getByLabel("Proposed end").fill("2035-02-03T12:00");
  await button("Send time proposal").click();
  await expect(page.getByText(/Awaiting customer response/)).toBeVisible();
  await expect(button("Approve viewing")).toHaveCount(0);
  await page.getByText("Cancel viewing",{exact:true}).click();
  await page.getByLabel("Cancellation reason").selectOption("CUSTOMER_REQUEST");
  await button("Confirm viewing cancellation").click();
  await expect(page.getByText(/^Cancelled · Customer request/i)).toBeVisible();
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
  await page.getByRole("button",{name:"Availability",exact:true}).click();
  const status=page.getByLabel("Market status");
  await expect(status).toHaveValue("AVAILABLE");
  await expect(status.locator("option[value='SOLD'],option[value='APPLICATION_UNDER_REVIEW']")).toHaveCount(0);
  await page.getByLabel("Available from").fill("2028-07-14");
  await page.getByLabel("Available until").fill("2028-07-13");
  await page.getByRole("button",{name:"Save availability"}).click();
  await expect(page.getByRole("region", {name: "Listing tools"}).getByRole("alert")).toHaveText("Choose an end date on or after the start date.");
});

test("finds a professional and sends a property-scoped quote request", async ({ page },run) => {
  await enter(page);
  await confirm(page);
  await page.getByRole("button", { name: "Personal Personal" }).click();
  await page.getByRole("navigation", { name: "Workspace" }).getByRole("button", { name: "Professionals" }).click();
  const tour=(name:string)=>page.getByRole("button",{name,exact:true}).click();
  const marker=(name:string)=>page.locator('[data-professional-step="'+name+'"][data-coached]');
  await tour("Professional guides");
  await tour("Request a professional quote");
  await expect(marker("service")).toBeVisible();
  await page.getByRole("button", { name: "View service Test valuation service" }).click();
  await expect(marker("brief")).toBeVisible();
  await tour("Pause guide");
  await expect(marker("brief")).toHaveCount(0);
  await tour("Resume professional guide");
  await expect(marker("brief")).toBeVisible();
  await page.getByRole("button", { name: "Request a quote" }).click();
  await expect(marker("send")).toBeVisible();
  await page.getByLabel("Your name").fill("Test Owner");
  await page.getByLabel("Purpose of the work").fill("Test valuation purpose");
  await page.getByLabel("Scope of work").fill("A fixture request about a test property.");
  await page.getByRole("button", { name: "Send quote request" }).click();
  await expect(page.getByRole("heading", { name: "Quote requests", exact: true })).toBeVisible();
  await expect(page.getByText("Test valuation purpose", { exact: true })).toBeVisible();
  const button=(name:string)=>page.getByRole("button",{name,exact:true});
  await expect(page.getByText(/Guide complete/)).toBeVisible();
  await tour("Professional guides");
  await expect(button("Replay · Request a professional quote")).toBeVisible();
  await tour("Review a professional quote");
  await expect(marker("request-item")).toBeVisible();
  await button("Review request Test valuation purpose").click();
  await expect(marker("terms")).toBeVisible();
  await tour("Finish review");
  await expect(page.getByText("The valuer has reviewed the parties.")).toBeVisible();
  await expect(page.getByText(/Revision 2/)).toContainText("50,000.00");
  await capture(page,run.project.name+"-proposal");
  await button("Accept quote").click();
  await page.getByLabel("Full name",{exact:true}).fill("Test Owner");
  await page.getByLabel("Signing capacity").fill("Property owner");
  const writes:string[]=[];
  page.on("request",r=>{if(r.method()==="POST")writes.push(new URL(r.url()).pathname);});
  await button("Confirm accept quote").click();
  await expect(page.getByRole("checkbox",{name:/I reviewed this decision/})).not.toBeChecked();
  expect(writes).toEqual([]);
  await page.getByRole("checkbox",{name:/I reviewed this decision/}).check();
  await button("Confirm accept quote").click();
  await expect(page.getByText(/awaits the professional’s acceptance/)).toBeVisible();
  expect(writes.filter(p=>p.endsWith("/proposal-accept"))).toHaveLength(1);
  expect(writes.some(p=>/charge|payment|checkout/.test(p))).toBe(false);
});

test("reports a maintenance issue and reads personal short-let reservations", async ({ page },run) => {
  await enter(page);
  await confirm(page);
  await page.getByRole("button", { name: "Personal Personal" }).click();
  const nav = page.getByRole("navigation", { name: "Workspace" });
  await nav.getByRole("button", { name: "Maintenance", exact: true }).click();
  await page.getByRole("button", { name: "Report a maintenance need" }).click();
  await page.getByLabel("Issue title").fill("Test water leak");
  await page.getByLabel("Describe the issue").fill("Fixture water leak in the kitchen.");
  await page.getByLabel("Priority").selectOption("HIGH");
  await page.getByRole("button", { name: "Create maintenance request" }).click();
  await expect(page.getByRole("heading", { name: "Test water leak", exact: true })).toBeVisible();
  const action=(name:string)=>page.getByRole("button",{name,exact:true});
  await action("Assess request").click();
  await page.getByLabel("Budget (NGN)").fill("15000");
  await action("Save assessment").click();
  await action("Choose providers").click();
  await action("Open quoting").click();
  const confirmWork=page.getByRole("checkbox",{name:/I reviewed this action/});
  await expect(confirmWork).toBeFocused();
  await confirmWork.check();
  await action("Open quoting").click();
  await action("Add a quote").click();
  await expect(action("Record quote")).toBeDisabled();
  await expect(action("Confirm quote decision")).toHaveCount(0);
  await capture(page,run.project.name+"-repair");
  await action("Back to request").click();
  await action("Review cancellation").click();
  await page.getByLabel("Cancellation reason code").fill("DUPLICATE_REQUEST");
  await confirmWork.check();
  await action("Cancel request").click();
  await expect(page.getByRole("alert").filter({hasText:"This information changed."})).toBeVisible();
  await expect(page.getByLabel("Cancellation reason code")).toHaveValue("DUPLICATE_REQUEST");
  await nav.getByRole("button", { name: "Short lets", exact: true }).click();
  await expect(page.getByText("2026-12-30 to 2027-01-02")).toBeVisible();
});

test("runs a dated owner report and waits for an authorised export link", async ({ page }) => {
  await enter(page);
  await confirm(page);
  await page.getByRole("button", { name: "Personal Personal" }).click();
  await page.getByRole("navigation", { name: "Workspace" }).getByRole("button", { name: "Reports", exact: true }).click();
  await page.getByLabel("From", { exact: true }).fill("2026-01-01");
  await page.getByLabel("To", { exact: true }).fill("2026-01-31");
  await page.getByRole("button", { name: "Run report" }).click();
  await expect(page.getByText("50% · 1 of 2 units")).toBeVisible();
  await page.getByRole("button", { name: "Generate PDF" }).click();
  await expect(page.getByText("Queued", { exact: false })).toBeVisible();
  await expect(page.getByRole("link", { name: "Open authorised PDF" })).toHaveCount(0);
  await page.getByRole("button", { name: "Refresh report" }).click();
  await expect(page.getByRole("link", { name: "Open authorised PDF" })).toHaveAttribute("href", "http://127.0.0.1:3107/fixture-report.pdf");
});

test("reuses the company creation request key after an uncertain result", async ({ page }, run) => {
  await enter(page);
  await confirm(page);
  await page.getByRole("button", { name: "Create a company" }).click();
  await page.getByLabel("Company name").fill("Test company " + run.project.name);
  const submit = page.getByRole("button", { name: "Create company", exact: true });
  await submit.click();
  await expect(page.getByRole("alert").filter({ hasText: "couldn’t confirm the request" })).toBeVisible();
  await submit.click();
  await expect(page.getByRole("status").filter({ hasText: "Company created." })).toBeVisible();
});

test("consent applies only to a current request and the chosen counterpart",async({page})=>{
  await enter(page);
  await confirm(page);
  const button=(name:string)=>page.getByRole("button",{name,exact:true});
  await button("Settings").click();
  await button("Manage linked accounts").click();
  await expect(page.getByText("AB2DE3GH45")).toBeVisible();
  await button("Requests").click();
  await expect(button("Approve request")).toHaveCount(1);
  await button("Approve request").click();
  await expect(page.getByText(/Both accounts may share exactly/)).toBeVisible();
  await button("Go back").click();
  await expect(button("Confirm decision")).toHaveCount(0);
  await button("Request a link").click();
  await expect(button("Send link request")).toBeDisabled();
  await page.getByLabel("Other account ID").fill("BV2ME3QA45");
  await page.getByLabel("Read acquisitions").check();
  await page.getByLabel("Other application").selectOption("artisan");
  await expect(page.getByLabel("Read acquisitions")).toHaveCount(0);
  await expect(button("Send link request")).toBeDisabled();
  await expect(page.getByLabel("Read engagements")).toBeVisible();
  const ids=await page.locator("input[id]").evaluateAll(nodes=>nodes.map(node=>node.id));
  expect(new Set(ids).size).toBe(ids.length);
});

test("links a previous identity only with consent and the requested company factor", async ({ page }) => {
  await enter(page);
  await confirm(page);
  await page.getByRole("button", { name: "Settings" }).click();
  await page.getByRole("button", { name: "Link previous identity" }).click();
  await page.getByLabel("One-time code").fill("123456");
  await page.getByRole("button", { name: "Confirm current account" }).click();
  await page.getByLabel("Previous company email").fill("old@example.test");
  await page.getByRole("button", { name: "Send verification code" }).click();
  await expect(page.getByRole("button", { name: "Confirm and link" })).toHaveCount(0);
  await page.getByLabel(/I authorise Ownesto/).check();
  await page.getByLabel("One-time code").fill("123456");
  await page.getByRole("button", { name: "Confirm and link" }).click();
  await expect(page.getByLabel("Security method")).toHaveValue("EMAIL");
  await page.getByLabel("One-time code").fill("987654");
  await page.getByRole("button", { name: "Finish linking" }).click();
  await expect(page.getByText(/couldn’t be confirmed/)).toBeVisible();
  await page.getByLabel("One-time code").fill("123456");
  await page.getByRole("button", { name: "Finish linking" }).click();
  await expect(page.getByText(/Identity linked/)).toBeVisible();
});

test("requires explicit recovery persistence and clears private browser access", async ({page})=>{
  const button=(name:string)=>page.getByRole("button",{name,exact:true});
  const recovery=async()=>{
    await page.goto("/");
    await button("I can’t access my email or phone").click();
  };
  const cookie=async()=> (await page.context().cookies()).find(c=>c.name==="ownesto-recovery");
  for(const remember of [false,true]){
    await recovery();
    await page.getByLabel("Previous email or phone number").fill("old@example.test");
    await page.getByLabel("Email or phone you can access").fill("new@example.test");
    await button("Send verification code").click();
    const optIn=page.getByLabel("Allow recovery to resume on this private device");
    await expect(optIn).not.toBeChecked();
    if(remember)await optIn.check();
    await page.getByLabel("One-time code").fill("123456");
    const result=page.waitForResponse(r=>r.url().endsWith("/recovery-verify"));
    await button("Verify code").click();
    expect((await (await result).json()).data).not.toHaveProperty("recovery_token");
    await expect(page.getByLabel("Identity document",{exact:true})).toBeVisible();
    const issued=await cookie();
    expect(issued?.httpOnly).toBe(true);
    expect(issued?.sameSite).toBe("Strict");
    expect(issued!.expires>0).toBe(remember);
    expect(issued!.value).not.toContain("fixture-only");
  }
  await recovery();
  await button("Resume recovery").click();
  await expect(page.getByLabel("Identity document",{exact:true})).toBeVisible();
  await recovery();
  await button("Forget on this browser").click();
  await expect(page.getByLabel("Previous email or phone number")).toBeVisible();
  expect(await cookie()).toBeUndefined();
});
test("searches tools, keeps pins local and drops representative shortcuts in staff scope",async({page},run)=>{
  await enter(page);
  await confirm(page);
  const button=(name:string)=>page.getByRole("button",{name,exact:true});
  const panel=page.getByRole("dialog",{name:"All tools"});
  const query=panel.getByRole("searchbox");
  await button("Personal Personal · owner").click();
  await button("All tools").click();
  await expect(query).toBeFocused();
  await button("Pin Listings").click();
  await expect(button("Pin Listings")).toHaveAttribute("aria-pressed","true");
  await capture(page,run.project.name+"-tools-fixture");
  await query.fill("availability");
  await query.press("Enter");
  await expect(page.getByRole("heading",{name:"Listings",exact:true})).toBeFocused();
  await page.keyboard.press("Control+k");
  await expect(button("Pin Listings")).toHaveAttribute("aria-pressed","true");
  await page.keyboard.press("Escape");
  await button("Switch workspace").click();
  await page.getByRole("button",{name:/^Iroko Estates Company/}).click();
  await button("All tools").click();
  await expect(button("Pin Listings")).toHaveCount(0);
  await button("Pin Team and access").click();
  await button("Close tools").click();
  await button("Switch workspace").click();
  await page.getByRole("button",{name:/Lagoon Homes/}).click();
  await button("All tools").click();
  await expect(button("Pin Team and access")).toHaveCount(0);
  await query.fill("staff");
  await expect(panel.getByText("No tools match. Try another word.")).toBeVisible();
});

test("rental review separates screening, evidence and the owner's decision",async({page})=>{
  await enter(page);
  await confirm(page);
  await page.getByRole("button",{name:"Personal Personal"}).click();
  await page.getByRole("button",{name:"Maybe later"}).click();
  const button=(name:string)=>page.getByRole("button",{name,exact:true});
  await button("Applications").click();
  await page.getByRole("combobox",{name:"Status",exact:true}).selectOption("DECLINED");
  await expect(page.getByText(/^No applications match/)).toBeVisible();
  await page.getByRole("combobox",{name:"Status",exact:true}).selectOption("UNDER_REVIEW");
  await page.getByRole("button",{name:/Tomi Adebayo/}).click();
  await expect(page.getByLabel("Your decision")).toHaveValue("");
  await expect(button("Draft rental offer")).toHaveCount(0);
  await page.locator("summary").filter({hasText:/occupants/i}).click();
  await page.getByLabel("Finding").selectOption("MET");
  await page.getByLabel("Basis").selectOption("OWNER_ASSESSED");
  await button("Record assessment").click();
  await expect(page.getByText(/Max occupants · Met · Owner assessed/i)).toBeVisible();
  await expect(page.getByLabel("Your decision")).toHaveValue("");
  await page.getByLabel("Your decision").selectOption("DECLINED");
  await page.getByLabel(/I reviewed this application/).check();
  await button("Record decision").click();
  await expect(page.getByText(/^Review the form/)).toBeVisible();
  await page.getByLabel("Your decision").selectOption("");
  await page.getByText("Request evidence",{exact:true}).click();
  await page.getByRole("combobox",{name:"Document",exact:true}).selectOption("REFERENCE_LETTER");
  await page.getByLabel("What do you need to verify?").fill("Confirm previous tenancy.");
  await button("Send evidence request").click();
  await expect(page.getByText(/Application updated · Info requested/i)).toBeVisible();
  await expect(page.getByLabel("Your decision")).toHaveCount(0);
  await expect(page.getByText(/Reference letter · Requested/i)).toBeVisible();
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=document.documentElement.clientWidth)).toBe(true);
});

test("agreement activation waits for independent tenant confirmation",async({page})=>{
  await enter(page);
  await confirm(page);
  await page.getByRole("button",{name:"Personal Personal"}).click();
  await page.getByRole("button",{name:"Maybe later"}).click();
  const button=(name:string)=>page.getByRole("button",{name,exact:true});
  await button("Agreements").click();
  const status=page.getByRole("combobox",{name:"Status",exact:true});
  await status.selectOption("EFFECTIVE");
  await expect(page.getByText(/^No agreements match/)).toBeVisible();
  await status.selectOption("SIGNING");
  await page.getByRole("button",{name:/Tomi Adebayo/}).click();
  await expect(page.getByText(/The tenant confirms/)).toBeVisible();
  await expect(button("Activate agreement")).toHaveCount(0);
  await expect(button("Record signature for Tomi Adebayo")).toBeDisabled();
  await button("Version history").click();
  await expect(page.locator("summary").filter({hasText:/Version 2/})).toBeVisible();
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth)).toBeTruthy();
});

test("tenancy handovers, inspection state and partly paid rent decisions",async({page})=>{
  await enter(page);
  await confirm(page);
  await page.getByRole("button",{name:"Personal Personal"}).click();
  await page.getByRole("button",{name:"Maybe later"}).click();
  const button=(name:string)=>page.getByRole("button",{name,exact:true});
  await button("Tenancies").click();
  await page.getByRole("button",{name:/Open tenancy Imani Bello/}).click();
  await button("Access inventory").click();
  await expect(page.getByText(/^Returned 1 of 2/)).toBeVisible();
  await button("Deposit").click();
  await expect(page.getByText("Funding confirmed")).toBeVisible();
  await expect(button("Propose settlement")).toHaveCount(0);
  await button("Notices").click();
  await expect(page.getByText(/Delivery is confirmed when the tenant views/)).toBeVisible();
  await expect(button("Record delivery")).toHaveCount(0);
  await expect(button("Acknowledge notice")).toHaveCount(0);
  await button("Arrival inspection").click();
  await expect(page.getByText(/Waiting for the tenant to review/)).toBeVisible();
  await expect(button("Submit inspection")).toHaveCount(0);
  await button("Property policy").click();
  await expect(page.getByText("5% of rent · Manual")).toBeVisible();
  await button("Property policy").click();
  await button("Payment history · 2026-12-01").click();
  await button("Review late fee").click();
  await expect(page.getByText(/Agreed fee/)).toContainText("12,000");
  await button("Record late fee").click();
  await expect(page.getByLabel(/Add .* to Imani Bello/)).toBeFocused();
  await button("Review late fee").click();
  await page.getByText("Review an obligation decision",{exact:true}).click();
  await expect(page.locator('select[name="action"] option')).toHaveCount(2);
  await expect(page.locator('select[name="action"] option[value="WAIVE"]')).toHaveCount(0);
  await page.locator('select[name="action"]').selectOption("DISPUTE");
  await page.locator('select[name="reason"]').selectOption("AMOUNT_QUERY");
  await button("Record decision").click();
  await expect(page.getByLabel(/Apply this decision/)).toBeFocused();
  await button("Renewals").click();
  await expect(button("Propose renewal")).toBeVisible();
  await button("Move-out").click();
  await expect(page.getByLabel("Agreed move-out date")).toHaveAttribute("min","2027-01-31");
});

test("claims isolate buyers and match the verified company registration",async({page})=>{
  await enter(page);
  await confirm(page);
  const button=(name:string)=>page.getByRole("button",{name,exact:true});
  async function claims(){
    await button("All tools").click();
    const query=page.getByRole("dialog",{name:"All tools"}).getByRole("searchbox");
    await query.fill("Property claims");
    await query.press("Enter");
  }
  await button("Personal Personal · owner").click();
  await button("Maybe later").click();
  await claims();
  await expect(page.getByRole("heading",{name:"Palm Court",exact:true})).toBeVisible();
  await expect(page.getByRole("heading",{name:"Iroko office",exact:true})).toHaveCount(0);
  await page.getByRole("button",{name:/^Review claim/}).click();
  await expect(page.getByText("Claim history")).toBeVisible();
  await expect(page.getByText("Contest decision")).toHaveCount(0);
  await button("Shared purchases").click();
  await expect(page.getByRole("heading",{name:"Garden apartment",exact:true})).toBeVisible();
  await expect(page.getByRole("heading",{name:"Iroko annex",exact:true})).toHaveCount(0);
  await button("Switch workspace").click();
  await page.getByRole("button",{name:/^Iroko Estates Company/}).click();
  await claims();
  await expect(page.getByRole("heading",{name:"Iroko office",exact:true})).toBeVisible();
  await expect(page.getByRole("heading",{name:"Palm Court",exact:true})).toHaveCount(0);
  await button("Shared purchases").click();
  await expect(page.getByRole("heading",{name:"Iroko annex",exact:true})).toBeVisible();
  await expect(page.getByRole("heading",{name:"Unrelated annex",exact:true})).toHaveCount(0);
  await expect(page.getByRole("heading",{name:"Garden apartment",exact:true})).toHaveCount(0);
  await button("Switch workspace").click();
  await page.getByRole("button",{name:/Lagoon Homes/}).click();
  await button("All tools").click();
  await expect(button("Pin Property claims")).toHaveCount(0);
});

test("utility rules require distinct recipients and a complete allocation",async({page})=>{
  await enter(page);
  const button=(name:string)=>page.getByRole("button",{name,exact:true});
  await confirm(page);
  await button("Personal Personal · owner").click();
  await button("Maybe later").click();
  await button("Draft").click();
  await page.getByRole("button",{name:"Open property Test apartment"}).click();
  await button("Utilities").click();
  await expect(button("Confirm archive")).toHaveCount(0);
  await expect(page.getByLabel("Unit name")).toHaveCount(0);
  await expect(page.getByText(/4411/)).toBeVisible();
  await button("Meter readings").click();
  await page.getByText("Record reading",{exact:true}).click();
  await page.getByLabel("Reading type").selectOption("MOVE_IN");
  await expect(button("Save reading")).toBeDisabled();
  await button("Bills").click();
  await page.getByText("Record bill",{exact:true}).click();
  await page.getByLabel("Period start").fill("2026-03-01");
  await page.getByLabel("Period end").fill("2026-02-01");
  await page.getByLabel("Bill amount").fill("4.52");
  await button("Save bill").click();
  await expect(page.getByText("Check the dates, currency and amount.")).toBeVisible();
  await button("Edit utility").click();
  await expect(page.getByLabel("Last four account characters only")).toHaveAttribute("maxlength","4");
  await button("Back to accounts").click();
  await button("Set allocation rule").click();
  await page.getByLabel("Allocation method").selectOption("PERCENTAGE");
  await page.getByLabel("Party 1",{exact:true}).fill("West");
  await page.getByLabel("Party 2",{exact:true}).fill("East");
  await page.getByLabel("Basis points 1").fill("6000");
  await page.getByLabel("Basis points 2").fill("4001");
  await page.getByLabel(/Use this rule/).check();
  await button("Save allocation rule").click();
  await expect(page.getByRole("alert").filter({hasText:"10,000"})).toBeVisible();
  await page.getByLabel("Basis points 2").fill("4000");
  await page.getByLabel("Party 2",{exact:true}).fill(" west ");
  await button("Save allocation rule").click();
  await expect(page.getByRole("alert").filter({hasText:"distinct parties"})).toBeVisible();
});

test("budget entries keep billed, paid and corrected amounts separate",async({page},run)=>{
  await enter(page);
  await confirm(page);
  const button=(name:string)=>page.getByRole("button",{name,exact:true});
  await button("Personal Personal · owner").click();
  await button("Maybe later").click();
  await button("Draft").click();
  await page.getByRole("button",{name:"Open property Test apartment"}).click();
  await button("Service charges").click();
  await button("Open budget").click();
  await expect(button("Confirm archive")).toHaveCount(0);
  await expect(page.getByLabel("Unit name")).toHaveCount(0);
  await expect(page.getByText("Adjusts February cleaning")).toBeVisible();
  await expect(page.locator("dt").filter({hasText:/^Paid$/}).locator("..")).toContainText("0.00");
  await expect(page.locator("dt").filter({hasText:/^Billed$/}).locator("..")).toContainText("3,750.00");
  await expect(page.locator("dt").filter({hasText:/^Adjusted$/}).locator("..")).toContainText("125.00");
  await capture(page,run.project.name+"-budget");
  await page.getByText("Record budget item",{exact:true}).click();
  await page.getByLabel("Item type").selectOption("PAID");
  await expect(button("Record item")).toBeDisabled();
  await page.getByLabel("Item type").selectOption("ADJUSTMENT");
  await expect(page.getByLabel("Original entry")).toHaveAttribute("required","");
  await button("Close budget").click();
  await expect(page.getByLabel(/I reviewed the entries/)).toBeFocused();
});

test("schedules are asset-scoped and stale inspection decisions keep the selected action",async({page},run)=>{
  await enter(page);
  await confirm(page);
  const button=(name:string)=>page.getByRole("button",{name,exact:true});
  await button("Personal Personal · owner").click();
  await button("Maybe later").click();
  await button("Draft").click();
  await page.getByRole("button",{name:"Open property Test apartment"}).click();
  await button("Assets and servicing").click();
  await expect(page.getByText("2026-03-31",{exact:true})).toBeVisible();
  await expect(button("Confirm archive")).toHaveCount(0);
  await button("Schedule service").click();
  await expect(page.getByLabel("Scheduled asset")).toHaveValue("0193bc5e-f780-7000-8000-000000000187");
  await expect(page.getByLabel("Repeat every (days)")).toHaveValue("30");
  await button("Cancel").click();
  await expect(page.getByText("Inspect backup power",{exact:true})).toBeVisible();
  await expect(button("Edit schedule")).toHaveCount(0);
  await button("Inspection reports").click();
  await button("Review report").click();
  await page.getByLabel("Report decision").selectOption("ACKNOWLEDGED");
  await page.getByRole("checkbox",{name:/I reviewed the changes to this record/}).check();
  await button("Save decision").click();
  await expect(page.getByRole("alert").filter({hasText:"This information changed."})).toBeVisible();
  await expect(page.getByLabel("Report decision")).toHaveValue("ACKNOWLEDGED");
  await capture(page,run.project.name+"-inspection");
});

test("short lets show original and extension amounts and enforce guest and turnover evidence",async({page},run)=>{
  await enter(page);
  await confirm(page);
  const button=(name:string)=>page.getByRole("button",{name,exact:true});
  await button("Personal Personal · owner").click();
  await button("Maybe later").click();
  await button("Short lets").click();
  await button("Open reservation").click();
  await expect(page.getByText("Original stay").locator("..")).toContainText("90,000.00");
  await expect(page.getByText("Applied extensions").locator("..")).toContainText("15,000.00");
  await button("Check in").click();
  await page.getByRole("checkbox",{name:/I reviewed this action/}).check();
  await button("Confirm stay decision").click();
  await expect(page.getByRole("alert").filter({hasText:"primary guest"})).toBeVisible();
  await button("Back to reservation").click();
  await button("Turnover").click();
  await expect(page.getByText("Inspect bedding")).toBeVisible();
  await capture(page,run.project.name+"-stay");
  await button("Add turnover job").click();
  const task=page.getByRole("combobox",{name:"Task",exact:true});
  await expect(task.locator('option[value="INSPECTION"]')).toHaveCount(0);
  await expect(task.locator('option[value="RESTOCK"]')).toHaveCount(1);
  await button("Back to reservation").click();
  await button("Update task").click();
  await page.getByLabel("Task status").selectOption("COMPLETED");
  await expect(button("Save job")).toBeDisabled();
  await button("Back to reservation").click();
  await button("Damage claims").click();
  await expect(button("Withdraw claim")).toBeVisible();
  await expect(button("Record settlement")).toHaveCount(0);
  await expect(button("Report damage")).toHaveCount(0);
});

test("budget approval waits for the saved revision before asking for consent",async({page})=>{
  const button=(name:string)=>page.getByRole("button",{name,exact:true});
  await enter(page);
  await confirm(page);
  await button("Personal Personal · owner").click();
  await button("Maybe later").click();
  await button("Draft").click();
  await page.getByRole("button",{name:"Open property Test apartment"}).click();
  await button("Service charges").click();
  let changed=false,reading=false;
  let release!:()=>void;
  const gate=new Promise<void>(resolve=>{release=resolve;});
  function draft(version:number,amount:number){
    return {data:{version,id:"0193bc5e-f780-7000-8000-000000000155",period_start:"2027-01-01",period_end:"2027-12-31",
      currency:"NGN",status:"DRAFT",total_expected_minor:amount,lines:[{category:"CLEANING",expected_minor:amount,
        actual_minor:0,paid_minor:0,adjusted_minor:0,billed_minor:0}]}};
  }
  await page.route("**/api/ownesto/budget",async route=>{
    if(changed){reading=true;await gate;}
    await route.fulfill({json:changed?draft(2,4500000):draft(1,4800000)});
  });
  await page.route("**/api/ownesto/budget-edit",async route=>{
    expect(route.request().postDataJSON().draft.categories[0].expected_minor).toBe(4500000);
    changed=true;
    await route.fulfill({json:draft(2,4500000)});
  });
  await button("Open budget").click();
  await button("Edit budget").click();
  await page.getByLabel("Expected amount 1").fill("45000");
  await button("Save draft budget").click();
  try{
    await expect.poll(()=>reading).toBeTruthy();
    await expect(button("Save draft budget")).toBeDisabled();
    await expect(page.getByLabel(/I reviewed the amounts/)).toHaveCount(0);
  }finally{release();}
  await expect(page.getByText("Expected NGN 45,000.00",{exact:true})).toBeVisible();
  await expect(page.getByLabel(/I reviewed the amounts/)).not.toBeChecked();
});

test("mandate changes keep expenses separate and preserve the decision on conflict",async({page},run)=>{
  const button=(name:string)=>page.getByRole("button",{name,exact:true});
  await enter(page);
  await confirm(page);
  await button("Personal Personal · owner").click();
  await button("Maybe later").click();
  await button("Help").click();
  await button("Check a professional mandate").click();
  await expect(button("Mandates")).toHaveAttribute("data-coached","");
  await button("Pause guide").click();
  await button("Switch workspace").click();
  await page.getByRole("button",{name:/^Iroko Estates Company/}).click();
  await button("Help").click();
  await expect(button("Resume professional guide")).toHaveCount(0);
  await button("Switch workspace").click();
  await button("Personal Personal · owner").click();
  await button("Help").click();
  await button("Resume professional guide").click();
  await button("Mandates").click();
  await expect(button("Open mandate Test valuation mandate")).toHaveAttribute("data-coached","");
  await button("Open mandate Test valuation mandate").click();
  await expect(page.locator('[data-professional-step="mandate-terms"][data-coached]')).toBeVisible();
  await button("Finish review").click();
  await expect(page.getByText("Agreed fee").locator("..")).toContainText("50,000.00");
  await expect(page.getByText(/Proposed total/)).toContainText("3,500.00");
  await capture(page,run.project.name+"-mandate");
  await button("Accept change").click();
  await page.getByRole("checkbox",{name:/I reviewed this decision for/}).check();
  await button("Confirm change decision").click();
  await expect(page.getByRole("alert").filter({hasText:"changed"})).toBeVisible();
  await expect(button("Confirm change decision")).toBeVisible();
  await button("Cancel").click();
  await button("End mandate").click();
  await button("Confirm termination").click();
  await expect(page.getByLabel("Reason for ending")).toBeFocused();
});

test("professional warnings and work approval each require a separate confirmation without payment",async({page},run)=>{
  const button=(name:string)=>page.getByRole("button",{name,exact:true});
  await enter(page);
  await confirm(page);
  await button("Personal Personal · owner").click();
  await button("Maybe later").click();
  await button("Professionals").click();
  await button("Mandates").click();
  await button("Open mandate Test valuation mandate").click();
  const calls:string[]=[];
  page.on("request",r=>calls.push(new URL(r.url()).pathname));
  await button("Safety warnings").click();
  await expect(page.getByText("Use the east entrance.")).toBeVisible();
  await button("Mark as read").click();
  await button("Confirm read").click();
  expect(calls.some(p=>p.endsWith("mandate-acknowledge"))).toBe(false);
  await page.getByLabel("I read this safety warning.").check();
  await button("Confirm read").click();
  await expect(page.getByText("Warning marked as read.")).toBeVisible();
  await button("Back to mandate").click();
  await button("Work approvals").click();
  await expect(page.getByText(/14,500.00/)).toBeVisible();
  await capture(page,run.project.name+"-work-approval");
  await button("Approve work").click();
  await page.getByLabel("Decision reason (optional)").fill("Access agreed");
  await button("Confirm work approval").click();
  expect(calls.some(p=>p.endsWith("mandate-decide"))).toBe(false);
  await page.getByLabel(/I reviewed these terms/).check();
  await button("Confirm work approval").click();
  await expect(page.getByText("Work approved. No payment authorised.")).toBeVisible();
  expect(calls.filter(p=>p.endsWith("mandate-decide"))).toHaveLength(1);
  expect(calls.some(p=>/charge|payment|checkout/.test(p))).toBe(false);
});

test("professional invoice decisions preserve included tax and never start collection",async({page},run)=>{
  const button=(name:string)=>page.getByRole("button",{name,exact:true});
  await enter(page);
  await confirm(page);
  await button("Personal Personal · owner").click();
  await button("Maybe later").click();
  await button("Professionals").click();
  await button("Mandates").click();
  await button("Open mandate Test valuation mandate").click();
  await button("Invoices").click();
  await button("Open invoice TEST-040").click();
  await expect(page.getByText("Original total").locator("..")).toContainText("50,000.00");
  await expect(page.getByText("Included tax",{exact:true}).locator("..")).toContainText("2,500.00");
  await capture(page,run.project.name+"-professional-invoice");
  await button("Review charge 1").click();
  const calls:string[]=[];
  page.on("request",r=>calls.push(new URL(r.url()).pathname));
  await button("Approve charge").click();
  await button("Confirm charge approval").click();
  expect(calls.some(p=>p.endsWith("professional-consent"))).toBe(false);
  await page.getByLabel(/I reviewed this charge/).check();
  await button("Confirm charge approval").click();
  await expect(page.getByRole("alert").filter({hasText:"changed"})).toBeVisible();
  await button("Cancel").click();
  await button("Reject record").click();
  await expect(page.getByText("Reference · TEST-RECEIPT-1")).toBeVisible();
  await button("Confirm record rejection").click();
  await expect(page.getByLabel("Reason",{exact:true})).toBeFocused();
  await page.getByLabel("Reason",{exact:true}).fill("Unknown receipt");
  await page.getByLabel(/I reviewed this charge/).check();
  await button("Confirm record rejection").click();
  await expect(page.getByText("External record · Rejected")).toBeVisible();
  expect(calls.filter(p=>p.endsWith("professional-external"))).toHaveLength(1);
  expect(calls.some(p=>/checkout|payment|professional-pay|professional-sync/.test(p))).toBe(false);
});

test("company charge checks an independent request against exact terms before a separate decision",async({page})=>{
  const button=(name:string)=>page.getByRole("button",{name,exact:true});
  await enter(page);
  await confirm(page);
  await page.getByRole("button",{name:/^Iroko Estates Company/}).click();
  await button("Professionals").click();
  await button("Mandates").click();
  await button("Open mandate Test valuation mandate").click();
  await button("Invoices").click();
  await button("Open invoice TEST-040").click();
  await button("Review charge 1").click();
  await expect(page.getByText("Independent company approval")).toBeVisible();
  await expect(button("Approve charge")).toHaveCount(0);
  const calls:string[]=[];
  page.on("request",r=>calls.push(new URL(r.url()).pathname));
  await page.getByLabel("Company approval reference").fill("0193bc5e-f780-7000-8000-000000000355");
  await button("Check request").click();
  await expect(page.getByRole("alert").filter({hasText:"changed"})).toBeVisible();
  await expect(button("Use approval for charge")).toHaveCount(0);
  await button("Request company approval").click();
  await page.getByLabel("Reason for this decision").fill("Valuation due");
  await page.getByLabel(/I reviewed this company request/).check();
  await button("Submit approval request").click();
  await expect(page.getByLabel("Company approval reference")).toHaveValue("0193bc5e-f780-7000-8000-000000000351");
  await button("Check request").click();
  await button("Support request").click();
  await page.getByLabel("Reason for this decision").fill("Checked independently");
  await page.getByLabel(/I reviewed this company request/).check();
  await button("Confirm support").click();
  await button("Use approval for charge").click();
  await expect(page.getByText(/One-use company approval/)).toBeVisible();
  await button("Confirm charge approval").click();
  await expect(page.getByLabel(/I reviewed this charge/)).not.toBeChecked();
  expect(calls.some(p=>/professional-consent|checkout|professional-pay/.test(p))).toBe(false);
});

test("company authority handles filtered pages, requester controls and restricted staff",async({page},run)=>{
 const button=(name:string)=>page.getByRole("button",{name,exact:true});
 await enter(page);await confirm(page);
 await page.getByRole("button",{name:/^Iroko Estates Company/}).click();
 await button("My authority").click();
 await expect(page.getByText("No visible requests on this page.")).toBeVisible();
 await button("Next page").click();
 await button("Review request").click();
 await expect(page.getByText("Annual valuation")).toBeVisible();
 await expect(button("Cancel request")).toHaveCount(0);
 await capture(page,run.project.name+"-authority");
 await button("Reject request").click();
 await page.getByLabel("Reason for this action").fill("Checked against mandate");
 await button("Confirm reject request").click();
 await expect(button("Confirm reject request")).toBeVisible();
 await page.getByLabel(/I reviewed this request/).check();
 await button("Confirm reject request").click();
 await expect(page.getByText("Company response · Rejected")).toBeVisible();
 await page.getByLabel("Request status").selectOption("DRAFT");
 await button("Review request").click();
 await expect(button("Approve request")).toHaveCount(0);
 await expect(button("Cancel request")).toBeVisible();
 await button("Submit draft").click();
 await page.getByLabel("Reason for this action").fill("Checked against mandate");
 await page.getByLabel(/I reviewed this request/).check();
 await button("Confirm submit draft").click();
 await expect(page.getByText("Company response · Pending")).toBeVisible();
 await button("Switch workspace").click();
 await page.getByRole("button",{name:/Lagoon Homes/}).click();
 await button("My authority").click();
 await expect(page.getByText("Your current grants do not include approval records.")).toBeVisible();
 await expect(page.getByText("Annual valuation")).toHaveCount(0);
 await expect(button("Review request")).toHaveCount(0);
});
