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

test("delivered reports reject altered content and unsafe file links",async({page},run)=>{
 const button=(name:string)=>page.getByRole("button",{name,exact:true});
 await enter(page);await confirm(page);
 await page.getByRole("button",{name:/^Iroko Estates Company/}).click();
 await button("Professionals").click();
 await button("Delivered reports").click();
 await button("Read report Changed survey").click();
 await expect(page.getByText(/integrity could not be confirmed/)).toBeVisible();
 await expect(button("Acknowledge report")).toHaveCount(0);
 await expect(button("Request access")).toBeDisabled();
 await button("All delivered reports").click();
 await button("Read report Condition survey").click();
 await expect(page.getByText("Flashing is loose.")).toBeVisible();
 await expect(page.getByText("Current · Content and signatures checked")).toBeVisible();
 await capture(page,run.project.name+"-delivered");
 await button("Request access").click();
 await page.getByLabel("Reason for opening Survey notes").fill("Review repairs");
 const failed=page.waitForResponse(r=>new URL(r.url()).pathname==="/api/ownesto/report-attachment");
 await button("Request file access").click();
 expect((await failed).status()).toBe(502);
 await expect(page.getByRole("link",{name:"Open authorised file"})).toHaveCount(0);
 await button("Cancel").click();
 await button("Ask for correction").click();
 await page.getByLabel("Question or correction").fill("Which section needs repairs?");
 await button("Send question").click();
 await expect(page.getByText("Question sent to the report author.")).toBeVisible();
 await button("Acknowledge report").click();
 await button("Confirm receipt").click();
 await expect(page.getByRole("checkbox",{name:/I received revision/})).not.toBeChecked();
});

test("mandate evidence resumes the missing part and waits for scan and consent",async({page},run)=>{
 const button=(name:string)=>page.getByRole("button",{name,exact:true});
 const parts:string[]=[];
 await page.route("https://storage.example.test/survey/*",async route=>{
  const request=route.request();
  const headers={"Access-Control-Allow-Origin":"*","Access-Control-Allow-Methods":"PUT, OPTIONS","Access-Control-Allow-Headers":"*"};
  if(request.method()==="OPTIONS")return route.fulfill({status:204,headers});
  expect(request.method()).toBe("PUT");
  expect(request.headers().authorization).toBeUndefined();
  parts.push(request.postDataBuffer()!.toString());
  if(parts.length===1)return route.abort();
  await route.fulfill({status:200,headers});
 });
 await enter(page);await confirm(page);
 await page.getByRole("button",{name:/^Iroko Estates Company/}).click();
 await button("Professionals").click();
 await button("Mandates").click();
 await button("Open mandate Test valuation mandate").click();
 await button("Documents").click();
 await button("Review document Locked evidence").click();
 await expect(page.getByText(/This file is locked/)).toBeVisible();
 await expect(button("Request document access")).toHaveCount(0);
 await button("All documents").click();
 await button("Review document Survey drawing").click();
 await page.getByLabel("Choose private document").setInputFiles({name:"survey.pdf",mimeType:"application/pdf",buffer:Buffer.from("%PDF-1.7part-two")});
 await button("Upload for scanning").click();
 await expect(page.getByText(/Couldn’t connect|couldn’t complete|couldn’t confirm/).first()).toBeVisible();
 await button("Resume upload").click();
 await expect(page.getByText("Scan status · Processing")).toBeVisible();
 await expect(button("Share document")).toHaveCount(0);
 expect(parts).toEqual(["part-two","part-two"]);
 await button("Check scan status").click();
 await page.getByLabel("Document source").fill("Surveyor office");
 await button("Share document").click();
 await expect(page.getByRole("checkbox",{name:/I can share this file/})).not.toBeChecked();
 await page.getByRole("checkbox",{name:/I can share this file/}).check();
 await capture(page,run.project.name+"-room");
 await button("Share document").click();
 await expect(page.getByText("Survey drawing · Provided · Revision 1")).toBeVisible();
});

test("hand over only selected documents to an active mandate after confirmation",async({page},run)=>{
 const button=(name:string)=>page.getByRole("button",{name,exact:true});
 await enter(page);await confirm(page);
 await button("Personal Personal · owner").click();
 await button("Maybe later").click();
 await button("Professionals").click();
 await button("Mandates").click();
 await button("Open mandate Original valuation").click();
 await button("Hand over files").click();
 await button("Choose appointment").click();
 await page.getByLabel(/Client instructions/).check();
 await expect(page.getByText("Restricted file")).toHaveCount(0);
 await button("Choose reports").click();
 await expect(page.getByText("No matching reports on this page.")).toBeVisible();
 await expect(page.getByText("Condition survey")).toHaveCount(0);
 await button("Review handover").click();
 await page.getByLabel("Reason for handover").fill("Continue the appraisal");
 await button("Confirm file handover").click();
 await expect(page.getByLabel(/I checked the receiving/)).not.toBeChecked();
 await page.getByLabel(/I checked the receiving/).check();
 await capture(page,run.project.name+"-handover");
 await button("Confirm file handover").click();
 await expect(page.getByText(/Handover recorded/)).toBeVisible();
 await expect(button("Confirm file handover")).toHaveCount(0);
});

test("service feedback respects complaint deadlines, version, proposal and appeal scope",async({page},run)=>{
 const button=(name:string)=>page.getByRole("button",{name,exact:true});
 const consent=page.getByRole("checkbox",{name:/I reviewed this action/});
 await enter(page);await confirm(page);
 await page.getByRole("button",{name:/^Iroko Estates Company/}).click();
 await button("Professionals").click();
 await button("My complaints").click();
 await expect(button("Escalate complaint")).toHaveCount(1);
 await expect(button("Withdraw complaint")).toHaveCount(2);
 await expect(button("Accept proposal")).toHaveCount(1);
 await capture(page,run.project.name+"-complaints");
 await button("Accept proposal").click();
 await expect(page.getByText("Repeat the valuation visit",{exact:true})).toBeVisible();
 await button("Confirm accept proposal").click();
 await expect(consent).not.toBeChecked();
 await consent.check();
 await button("Confirm accept proposal").click();
 await expect(page.getByText(/Complaint · Resolved/)).toBeVisible();
 await button("Appeal dismissal").click();
 await page.getByLabel("Grounds").selectOption("NEW_EVIDENCE");
 await page.getByLabel("Supporting statement").fill("The dated survey is available for comparison.");
 await consent.check();
 await button("Confirm appeal dismissal").click();
 await expect(page.getByText(/Objection · Open/)).toBeVisible();
 await button("Back to professionals").click();
 await button("Mandates").click();
 await button("Open mandate Original valuation").click();
 await button("Service feedback").click();
 await button("Object to hidden review").click();
 await page.getByLabel("Grounds").selectOption("WRONG_DECISION");
 await page.getByLabel("Supporting statement").fill("The report correctly identifies this company.");
 await consent.check();
 await button("Confirm object to hidden review").click();
 await expect(page.getByText(/Objection · Open/)).toBeVisible();
});

test("professional appointments separate time from entry and the timeline separates currencies",async({page},run)=>{
 const button=(name:string)=>page.getByRole("button",{name,exact:true});
 await enter(page);await confirm(page);
 await page.getByRole("button",{name:/^Iroko Estates Company/}).click();
 await button("Professionals").click();
 await button("Professional appointments").click();
 await button("Review time").click();
 const entry=page.getByLabel(/I have authority to grant/);
 await expect(entry).not.toBeChecked();
 await page.getByLabel(/I reviewed this time/).check();
 await entry.check();
 await expect(page.getByLabel(/I reviewed this time/)).not.toBeChecked();
 await page.getByLabel("Permitted areas").fill("Garden");
 await capture(page,run.project.name+"-appointment");
 await entry.uncheck();
 await expect(page.getByLabel("Permitted areas")).toHaveCount(0);
 await page.getByLabel(/I reviewed this time/).check();
 await button("Confirm time").click();
 await expect(page.getByText(/Property walk-through · Confirmed/)).toBeVisible();
 await button("Back to professionals").click();
 await button("Work timeline").click();
 await expect(page.getByText(/Earlier events are omitted/)).toBeVisible();
 await expect(page.getByText("Professional charges · NGN")).toBeVisible();
 await expect(page.getByText("Professional charges · USD")).toBeVisible();
 await expect(page.getByText("Independent appraisals · Test valuation")).toBeVisible();
 await capture(page,run.project.name+"-timeline");
});

test("company structure keeps filtered pages and refuses a stale branch edit",async({page},run)=>{
 const button=(name:string)=>page.getByRole("button",{name,exact:true});
 await enter(page);await confirm(page);
 await page.getByRole("button",{name:/^Iroko Estates Company/}).click();
 await button("My authority").click();
 await button("Company structure").click();
 await expect(page.getByText("No visible regions on this page.")).toBeVisible();
 await button("Next page").click();
 await button("Open South West").click();
 await button("Add branch").click();
 await page.getByLabel("Branch name").fill("Ikeja");
 await page.getByLabel("Time zone",{exact:true}).fill("Africa/Lagos");
 await page.getByLabel("Operating currency").fill("NGN");
 await expect(page.getByText(/Under South West/)).toBeVisible();
 await page.getByLabel(/I reviewed the company/).check();
 await button("Save branch").click();
 await expect(page.getByText("Ikeja · Saved revision 1")).toBeVisible();
 await capture(page,run.project.name+"-structure");
 await button("Edit branch").click();
 await page.getByLabel("Branch name").fill("Ikeja west");
 await expect(page.getByLabel(/I reviewed the company/)).not.toBeChecked();
 await page.getByLabel(/I reviewed the company/).check();
 const conflict=page.waitForResponse(r=>r.url().endsWith("/company-save-unit"));
 await button("Save branch").click();
 expect((await conflict).status()).toBe(409);
 await expect(page.getByLabel("Branch name")).toHaveValue("Ikeja west");
 await expect(page.getByText(/Saved revision/)).toHaveCount(0);
 await button("Switch workspace").click();
 await page.getByRole("button",{name:/Lagoon Homes/}).click();
 await button("My authority").click();
 await expect(page.getByText("Your current grants do not include approval records.")).toBeVisible();
 await expect(button("Company structure")).toHaveCount(0);
 await expect(page.getByText("Ikeja")).toHaveCount(0);
});

test("staff handover requires an active successor and separate acknowledgement",async({page},run)=>{
 const button=(name:string)=>page.getByRole("button",{name,exact:true});
 await enter(page);await confirm(page);
 await page.getByRole("button",{name:/^Iroko Estates Company/}).click();
 await button("My authority").click();
 await button("Staff handovers").click();
 await button("Open employee fixture@example.test").click();
 await expect(button("End membership")).toHaveCount(0);
 await button("Start handover").click();
 await expect(button("Choose fixture@example.test")).toHaveCount(0);
 await button("Choose lead@example.test").click();
 await page.getByLabel("Written reason").fill("Change of duties");
 await button("Confirm start handover").click();
 await expect(page.getByLabel(/I reviewed this action/)).not.toBeChecked();
 await page.getByLabel(/I reviewed this action/).check();
 await capture(page,run.project.name+"-staff-handover");
 await button("Confirm start handover").click();
 await expect(page.getByText(/Start handover · Pending/)).toBeVisible();
 await button("All employees").click();
 await button("Open employee transfer@example.test").click();
 await expect(button("Complete handover")).toHaveCount(0);
 await button("Acknowledge handover").click();
 await page.getByLabel("Written reason").fill("Received the notes");
 await page.getByLabel(/I reviewed this action/).check();
 await button("Confirm acknowledge handover").click();
 await expect(page.getByText(/Acknowledge handover · Acknowledged/)).toBeVisible();
 await button("All employees").click();
 await button("Open employee lead@example.test").click();
 await expect(page.getByText("No handover on file.")).toBeVisible();
 await expect(button("Suspend access")).toHaveCount(0);
 await button("All employees").click();
 await button("Open employee fixture@example.test").click();
 await button("Suspend access").click();
 await page.getByLabel("Written reason").fill("Access review");
 await page.getByLabel(/I reviewed this action/).check();
 await button("Confirm suspend access").click();
 await expect(page.getByText(/Suspend access · Suspended/)).toBeVisible();
});

test("account verification history rejects a different case and cross-type results", async ({page}, run) => {
  await enter(page);
  await confirm(page);
  const control = (name:string) => page.getByRole("button", {name,exact:true});
  await control("Settings").click();
  await control("Account verification history").click();
  const panel = page.getByRole("heading",{name:"Account verification history"}).locator("../..");
  await panel.getByRole("button",{name:"Review check"}).click();
  await expect(panel.getByText("Documents reviewed")).toBeVisible();
  await expect(panel.getByText("Identity · Verified")).toBeVisible();
  await capture(page,run.project.name+"-account-check");
  await control("All checks").click();
  await panel.getByRole("button",{name:"Next page"}).click();
  await expect(panel.getByText("Identity · Expired")).toBeVisible();
  await control("Review check").click();
  await expect(panel.getByRole("alert")).toBeVisible();
  await expect(panel.getByText("Documents reviewed")).toHaveCount(0);
  await control("All checks").click();
  await page.getByLabel("Type of check").selectOption("INSURANCE_COVER");
  await expect(panel.getByText("No personal checks on this page.")).toBeVisible();
  await page.getByLabel("Type of check").selectOption("BUSINESS");
  await expect(panel.getByRole("alert")).toBeVisible();
  await expect(panel.getByText("Identity · Verified")).toHaveCount(0);
  await page.getByLabel("Type of check").selectOption("IDENTITY");
  await expect(panel.getByText("Identity · Verified")).toBeVisible();
  await control("Close history").click();
  await expect(panel).toHaveCount(0);
});

test("push devices redact provider data and require confirmed removal",async ({page})=>{
  await enter(page);
  await confirm(page);
  const control=(name:string)=>page.getByRole("button",{name,exact:true});
  await control("Settings").click();
  const response=page.waitForResponse(r=>r.url().endsWith("/api/ownesto/push-devices"));
  await control("Manage push devices").click();
  const registered=(await (await response).json()).data[0];
  expect(registered).not.toHaveProperty("device_id");
  expect(registered).not.toHaveProperty("token_suffix");
  await expect(page.getByText("Android · 000995",{exact:true})).toBeVisible();
  await control("Stop push alerts").click();
  await control("Keep alerts").click();
  await control("Stop push alerts").click();
  await control("Confirm removal").click();
  await expect(page.getByText("No active push devices.")).toBeVisible();
  await control("Close devices").click();
});

test("account security protects the current session, confirms device changes and limits event data",async({page})=>{
  await enter(page);
  await confirm(page);
  const control=(name:string)=>page.getByRole("button",{name,exact:true});
  await control("Settings").click();
  const response=page.waitForResponse(r=>r.url().endsWith("/api/ownesto/security-sessions"));
  await control("Active sessions").click();
  const current=(await (await response).json()).data[0];
  expect(current).not.toHaveProperty("ip_address");
  expect(current).not.toHaveProperty("user_agent");
  await expect(page.getByText(/Current browser.*This session/)).toBeVisible();
  await expect(control("End session")).toHaveCount(1);
  await control("End session").click();
  await control("Cancel change").click();
  await control("End session").click();
  await control("Confirm change").click();
  await expect(page.getByText("Session ended.")).toBeVisible();
  await expect(control("End session")).toHaveCount(0);
  await control("Sign-in devices").click();
  await expect(control("Remove device")).toHaveCount(1);
  await control("Trust device").click();
  await control("Confirm change").click();
  await expect(page.getByText("Device marked trusted.")).toBeVisible();
  await expect(control("Trust device")).toHaveCount(0);
  await control("Remove device").click();
  await control("Confirm change").click();
  await expect(page.getByText("Device access revoked.")).toBeVisible();
  await expect(control("Remove device")).toHaveCount(0);
  const log=page.waitForResponse(r=>r.url().endsWith("/api/ownesto/security-events"));
  await control("Security activity").click();
  expect((await (await log).json()).data.items[0]).not.toHaveProperty("metadata");
  await expect(page.getByText("Device trusted",{exact:true})).toBeVisible();
  await control("Older activity").click();
  await expect(page.getByText("Session revoked",{exact:true})).toBeVisible();
  await control("Latest activity").click();
  await expect(page.getByText("Device trusted",{exact:true})).toBeVisible();
  await control("Sign-in methods").click();
  await expect(page.getByText("Unused recovery codes · 7")).toBeVisible();
});

test("notification quiet hours persist, validate and clear without disabling security",async({page,browser})=>{
  await enter(page);
  await confirm(page);
  await page.getByRole("button",{name:"Settings"}).click();
  const quiet=page.getByRole("checkbox",{name:"Quiet hours"});
  const save=page.getByRole("button",{name:"Save preferences"});
  const email=page.getByRole("group",{name:"Activity",exact:true}).getByRole("checkbox",{name:"Email"});
  await expect(page.getByText("Ada Okafor",{exact:true})).toBeVisible();
  await quiet.check();
  await email.uncheck();
  await page.getByLabel("End",{exact:true}).fill("22:00");
  await expect(save).toBeDisabled();
  await expect(page.getByText("Choose different start and end times.")).toBeVisible();
  await page.getByLabel("End",{exact:true}).fill("06:30");
  await save.click();
  await expect(page.getByText("Preferences saved.")).toBeVisible();
  const concurrent=await browser.newPage({baseURL:new URL(page.url()).origin});
  try {
    await enter(concurrent);
    await confirm(concurrent);
    await concurrent.getByRole("button",{name:"Settings"}).click();
    const other=concurrent.getByRole("checkbox",{name:"Quiet hours"});
    await expect(other).toBeVisible();
    await expect(other).not.toBeChecked();
  } finally { await concurrent.close(); }
  await page.reload();
  await page.getByRole("button",{name:"Settings"}).click();
  await expect(quiet).toBeChecked();
  await expect(email).not.toBeChecked();
  await expect(page.getByLabel("End",{exact:true})).toHaveValue("06:30");
  await quiet.uncheck();
  await save.click();
  await expect(page.getByText("Preferences saved.")).toBeVisible();
  await expect(quiet).not.toBeChecked();
});

test("customer inbox checks consent, pagination, call changes and one public reply",async({page},run)=>{
 const button=(name:string)=>page.getByRole("button",{name,exact:true});
 await enter(page);await confirm(page);
 await page.getByRole("button",{name:/^Personal Personal/}).click();
 await button("Customer inbox").click();
 await button("Open Acacia Court").click();
 await button("Read conversation").click();
 await expect(page.getByText(/Payment warning/)).toBeVisible();
 await expect(page.getByText(/do-not-display/)).toHaveCount(0);
 await button("Older messages").click();
 await expect(page.getByText("Earlier viewing request")).toBeVisible();
 await button("Latest messages").click();
 await button("Mark read through this page").click();
 await expect(button("Mark read through this page")).toHaveCount(0);
 await page.getByLabel("Email or phone to share").fill("owner@example.test");
 await expect(button("Share contact")).toBeDisabled();
 await page.getByLabel(/Allow this customer/).check();
 await button("Share contact").click();
 await expect(page.getByText(/Waiting for the customer/)).toBeVisible();
 await expect(page.getByText(/do-not-display/)).toHaveCount(0);
 await page.getByLabel(/Stop future sharing/).check();
 await button("Withdraw contact").click();
 await expect(button("Share contact")).toBeVisible();
 await page.getByLabel("Message",{exact:true}).fill("We can review the floor plan.");
 await button("Send message").click();
 await expect(page.getByText("We can review the floor plan.")).toBeVisible();
 await page.getByLabel(/Local time within/).fill(new Date(Date.now()+86400000*2).toISOString().slice(0,16));
 await page.getByLabel("Topic",{exact:true}).fill("Kitchen layout");
 await button("Request call").click();
 await button("Cancel call").click();
 await button("Confirm · Cancel").click();
 await expect(page.getByText(/· Cancelled/)).toBeVisible();
 await capture(page,run.project.name+"-inbox");
 await button("Check attachment 1").click();
 await expect(page.getByRole("alert").filter({hasText:"The service couldn’t confirm the request."})).toBeVisible();
 await expect(page.getByRole("link",{name:/Open temporary link/})).toHaveCount(0);
 await button("Back to conversations").click();
 await button("Customer reviews").click();
 await button("Reply publicly").click();
 await page.getByLabel("Public response").fill("Thank you for the feedback.");
 await expect(button("Post public reply")).toBeDisabled();
 await page.getByLabel("Publish my response").check();
 await button("Post public reply").click();
 await expect(page.getByText(/Our response/)).toBeVisible();
 await expect(button("Reply publicly")).toHaveCount(0);
 await button("Challenge review").click();
 await page.getByRole("combobox",{name:"Reason",exact:true}).selectOption("NOT_THIS_PLACE");
 await page.getByLabel("Explanation").fill("The review describes a different building.");
 await page.getByLabel("Send my challenge for moderation").check();
 await button("Submit challenge").click();
 await expect(page.getByText(/The review describes/)).toBeVisible();
 await expect(button("Challenge review")).toHaveCount(0);
});

test("customer inbox rejects a cross-property reply and an ungranted company",async({page})=>{
 const button=(name:string)=>page.getByRole("button",{name,exact:true});
 await enter(page);await confirm(page);
 await page.getByRole("button",{name:/^Personal Personal/}).click();
 await button("Customer inbox").click();
 await button("More properties").click();
 await button("Open Wrong property response").click();
 await expect(page.getByRole("alert").filter({hasText:"The service couldn’t confirm the request."})).toBeVisible();
 await expect(page.getByText("Kemi Adeyemi")).toHaveCount(0);
 await button("Switch workspace").click();
 await page.getByRole("button",{name:/Lagoon Homes/}).click();
 await button("Customer inbox").click();
 await expect(page.getByText(/isn’t available in your current account/)).toBeVisible();
 await expect(page.getByText("Acacia Court")).toHaveCount(0);
});

test("tenant works evidence and explicit refusal with a reason",async({page},run)=>{
 const button=(name:string)=>page.getByRole("button",{name,exact:true});
 await enter(page);await confirm(page);
 await page.getByRole("button",{name:/^Personal Personal/}).click();
 await button("Customer inbox").click();
 await button("Tenant works requests").click();
 await button("Check attachment 1").click();
 await expect(page.getByRole("link",{name:/Open temporary link/})).toHaveAttribute("href","https://files.example.test/temporary");
 await button("Refuse permission").click();
 await page.getByLabel(/Confirm · Refuse permission/).check();
 await expect(button("Record works decision")).toBeDisabled();
 await page.getByLabel("Reason for decision").fill("Please provide a safety plan first.");
 await expect(button("Record works decision")).toBeDisabled();
 await page.getByLabel(/Confirm · Refuse permission/).check();
 await capture(page,run.project.name+"-tenant-works");
 await button("Record works decision").click();
 await expect(page.getByText(/^Refused · /)).toBeVisible();
 await expect(button("Grant permission")).toHaveCount(0);
});

test("step-up binds the challenge to the selected channel and retains explicit consent",async({page})=>{
  const button=(name:string)=>page.getByRole("button",{name,exact:true});
  await enter(page);await confirm(page);
  await button("Settings").click();
  await button("Link previous identity").click();
  const method=page.getByRole("combobox",{name:"Security method"});
  await method.selectOption("SMS");
  await expect(button("Confirm current account")).toHaveCount(0);
  await button("Send security code").click();
  await expect(page.getByText(/This method is unavailable for this sign-in/)).toBeVisible();
  await method.selectOption("EMAIL");
  await button("Send security code").click();
  await expect(page.getByText(/Enter the code for a\*\*\*/)).toBeVisible();
  await page.getByLabel("One-time code").fill("111111");
  await button("Confirm current account").click();
  await expect(page.getByText(/Check the code or request a new one/)).toBeVisible();
  await button("Send another security code").click();
  await expect(page.getByLabel("One-time code")).toHaveValue("");
  await method.selectOption("RECOVERY_CODE");
  await expect(page.getByLabel("Recovery code",{exact:true})).toBeVisible();
  await method.selectOption("EMAIL");
  await expect(button("Confirm current account")).toHaveCount(0);
  await button("Send security code").click();
  await page.getByLabel("One-time code").fill("123456");
  await button("Confirm current account").click();
  await expect(page.getByLabel("Previous company email")).toBeVisible();
  await button("Cancel linking").click();
  await expect(button("Link previous identity")).toBeVisible();
});

test("property passport binds evidence, limits report visibility and confirms revocation",async({page},run)=>{
 const button=(name:string)=>page.getByRole("button",{name,exact:true});
 const consent=page.getByLabel(/I have checked the property/);
 const recipient="0193bc5e-f780-7000-8000-000000000910";
 await enter(page);await confirm(page);
 await page.getByRole("button",{name:/^Personal Personal/}).click();
 await button("Property passports").click();
 await button("Passport for Acacia Court").click();
 await expect(page.getByText("Ownership evidence verified")).toBeVisible();
 await capture(page,run.project.name+"-passport");
 await button("Report offers").click();
 await button("Review acceptance").click();
 await expect(page.getByLabel("Visibility").locator("option")).toHaveCount(2);
 await expect(page.getByLabel("Visibility")).toHaveValue("OWNER");
 await page.getByLabel("Reason for decision").fill("Confirmed the deed reference");
 await button("Confirm accept report").click();
 await expect(page.getByLabel("Reason for decision")).toBeVisible();
 await consent.check();
 await button("Confirm accept report").click();
 await expect(page.getByText("No report offers to display.")).toBeVisible();
 await button("Records").click();
 await expect(button("Read signed report")).toBeVisible();
 await button("Shared access").click();
 await button("Share passport").click();
 await page.getByLabel("Recipient account reference").fill(recipient);
 await page.getByLabel("Purpose of access").fill("Check before purchase");
 const ends=page.getByLabel(/Access ends/);
 await ends.fill("2099-01-01T10:00");
 await consent.check();
 await button("Confirm share passport").click();
 await expect(page.getByText(/Choose a future time/)).toBeVisible();
 await ends.fill(new Date(Date.now()+4*86400000).toISOString().slice(0,16));
 await button("Confirm share passport").click();
 await button("End access").click();
 await consent.check();
 await button("Confirm end access").click();
 await expect(page.getByText(/Revoked · /i)).toBeVisible();
 await button("Risk cases").click();
 await button("Answer case").click();
 await page.getByLabel("Your response").fill("The former holder transferred the deed.");
 await consent.check();
 await button("Confirm answer case").click();
 await expect(page.getByText(/Your response · The former/)).toBeVisible();
 await expect(button("Answer case")).toHaveCount(0);
 await button("Legal reviews").click();
 await button("Request or update review").click();
 await page.getByLabel(/Evidence references/).fill(recipient+","+recipient);
 await consent.check();
 await button("Confirm request legal review").click();
 await expect(page.getByText(/20 different document references/)).toBeVisible();
 await page.getByLabel(/Evidence references/).fill(recipient);
 await button("Confirm request legal review").click();
 await expect(page.getByText(/Rent · Requested/i)).toBeVisible();
});

test("property passport denies mismatched property header and restricted staff",async({page})=>{
 const button=(name:string)=>page.getByRole("button",{name,exact:true});
 await enter(page);await confirm(page);
 await page.getByRole("button",{name:/^Personal Personal/}).click();
 await button("Property passports").click();
 await button("More properties").click();
 await button("Passport for Wrong property response").click();
 await expect(page.getByRole("alert").filter({hasText:"The service couldn’t confirm the request."})).toBeVisible();
 await expect(page.getByText("mismatched property")).toHaveCount(0);
 await button("Switch workspace").click();
 await page.getByRole("button",{name:/Lagoon Homes/}).click();
 await button("Property passports").click();
 await expect(page.getByText(/isn’t available in your current account/)).toBeVisible();
 await expect(page.getByText("Acacia Court")).toHaveCount(0);
});

test("report consent separates commissioning, refusal, withdrawal and company read-only access",async({page})=>{
 const button=(name:string)=>page.getByRole("button",{name,exact:true});
 const choice=page.getByLabel("I have checked the report and its audience.");
 await enter(page);await confirm(page);
 await page.getByRole("button",{name:/^Personal Personal/}).click();
 await button("Professionals").click();
 await button("Report consent").click();
 await button("Allow proposal").first().click();
 await button("Confirm decision").click();
 await expect(choice).toBeVisible();
 await choice.check();
 await button("Confirm decision").click();
 await expect(page.getByText("Consent recorded · Awaiting holder decision")).toBeVisible();
 await button("Withdraw consent").click();
 await choice.check();
 await button("Confirm decision").click();
 await expect(page.getByText("Report 866 · Withdrawn")).toBeVisible();
 await button("Refuse proposal").last().click();
 await choice.check();
 await button("Confirm decision").click();
 await expect(page.getByText("Report 867 · Rejected")).toBeVisible();
 await button("Switch workspace").click();
 await page.getByRole("button",{name:/^Iroko Estates Company/}).click();
 await button("Professionals").click();
 await button("Report consent").click();
 await expect(page.getByText("Company file 865 · Proposed")).toBeVisible();
 await expect(button("Refuse proposal")).toHaveCount(0);
 await expect(button("Allow proposal")).toHaveCount(0);
});

test("construction commitments require independent approval, schedule review and revocation",async({page},run)=>{
 const button=(name:string)=>page.getByRole("button",{name,exact:true});
 const consent=page.getByLabel(/I have checked the project/);
 const id=(n:number)=>"0193bc5e-f780-7000-8000-000000000"+n;
 const charges:string[]=[];
 page.on("request",r=>{if(/payments|checkout|authorize-charge/.test(r.url()))charges.push(r.url());});
 await enter(page);await confirm(page);
 await page.getByRole("button",{name:/^Personal Personal/}).click();
 await button("Construction projects").click();
 await button("Projects at Acacia Court").click();
 await button("New project").click();
 await page.getByLabel("Scope of work").fill("Install courtyard drainage");
 await page.getByLabel("Contractor account").fill(id(914));
 await page.getByLabel("Independent inspector account").fill(id(914));
 await page.getByLabel("Spending ceiling (NGN)").fill("224600.50");
 await page.getByLabel(/Authority ends/).fill("2035-09-10T08:30");
 await consent.check();
 await button("Propose project").click();
 await expect(page.getByText(/Use different references/)).toBeVisible();
 await page.getByLabel("Independent inspector account").fill(id(915));
 await button("Propose project").click();
 await expect(page.getByText("NGN 224,600.50")).toBeVisible();
 await button("Other project").click();
 await page.getByLabel("Project authority reference").fill(id(910));
 await button("Open project").click();
 await button("Review ceiling").click();
 await page.getByLabel("Decision reason").fill("Scope and costs agreed");
 await button("Approve ceiling").click();
 await expect(consent).not.toBeChecked();
 await consent.check();
 await button("Approve ceiling").click();
 await button("Review bill of quantities").click();
 await expect(page.getByText(/Replace copper with PVC/)).toBeVisible();
 await expect(page.getByText(/Scheduled ceiling · NGN 182,000.00/)).toBeVisible();
 await capture(page,run.project.name+"-projects");
 await button("Review schedule approval").click();
 await page.getByLabel("Decision reason").fill("Reviewed pipe specification and schedule");
 await consent.check();await button("Approve schedule").click();
 await expect(page.getByText(/Schedule approved. Payments/)).toBeVisible();
 await button("Revoke authority").click();
 await page.getByLabel("Decision reason").fill("Scope no longer required");
 await consent.check();await button("Revoke authority").click();
 await expect(page.getByText(/Revoked · version 3/)).toBeVisible();
 await expect(button("Review ceiling")).toHaveCount(0);
 expect(charges).toEqual([]);
});

test("handover closes private photo review and binds defects and aftercare to the receipt",async({page},run)=>{
 const button=(name:string)=>page.getByRole("button",{name,exact:true});
 const consent=page.getByLabel(/I confirm this handover action/);
 const id=(n:number)=>"0193bc5e-f780-7000-8000-000000000"+n;
 await enter(page);await confirm(page);
 await page.getByRole("button",{name:/^Personal Personal/}).click();
 await button("Construction projects").click();
 await button("Projects at Acacia Court").click();
 await page.getByLabel("Project authority reference").fill(id(910));
 await button("Find handover by reference").click();
 await expect(page.getByText("Runoff test passed")).toBeVisible();
 await expect(page.getByText(/Agreed supply total · NGN 177,000.00/)).toBeVisible();
 await page.getByLabel("Work phase").selectOption("AFTER");
 await page.getByLabel("Photo number").fill("2");
 await button("Request private photo").click();
 const link=page.getByRole("link",{name:/Open before/});
 await expect(link).toHaveAttribute("href","https://files.example.test/drainage");
 await expect(link).toHaveAttribute("referrerpolicy","no-referrer");
 await button("Review acceptance").click();
 await page.getByLabel("Acceptance reason").fill("Confirmed site evidence and drainage tests.");
 await consent.check();await button("Accept handover").click();
 await expect(page.getByText(/Handover accepted · version 3/)).toBeVisible();
 await expect(button("Request private photo")).toHaveCount(0);
 await expect(link).toHaveCount(0);
 await button("View defects").click();
 await expect(page.getByText(/No reports on this page/)).toBeVisible();
 await button("New defect").click();
 await page.getByLabel("Describe the defect").fill("Loose grate over the outlet");
 await consent.check();await button("Report defect").click();
 await expect(page.getByText("Loose grate over the outlet")).toBeVisible();
 await button("Connect aftercare").click();
 await page.getByLabel("Cleaning reference").fill(id(940));
 await page.getByLabel("Preventive schedule reference").fill(id(941));
 await consent.check();await button("Link aftercare").click();
 await expect(page.getByText(/Next due 2026-04-04/)).toBeVisible();
 await button("Back to projects").click();
 await page.getByLabel("Project authority reference").fill(id(910));
 await button("Find handover by reference").click();
 await button("View aftercare").click();
 await expect(page.getByText(/Next due 2026-04-04/)).toBeVisible();
 await capture(page,run.project.name+"-handover");
});

for(const variant of ["approved","uncertain","external"]){
 test("project payment isolates "+variant+" collection and authorisation",async({page},run)=>{
  const button=(name:string)=>page.getByRole("button",{name,exact:true});
  const id=(n:number)=>"0193bc5e-f780-7000-8000-000000000"+n;
  const consent=page.getByLabel(/I confirm this payment action/);
  const calls:string[]=[];
  page.on("request",r=>{if(/project-(checkout|release|external|allocate|authorize)$/.test(r.url()))calls.push(r.url().split("-").at(-1)!);});
  await enter(page);await confirm(page);
  await page.getByRole("button",{name:/^Personal Personal/}).click();
  await button("Construction projects").click();await button("Projects at Acacia Court").click();
  await page.getByLabel("Project authority reference").fill(id(910));await button("Open project").click();
  await button("Review ceiling").click();
  await page.getByLabel("Decision reason").fill("Approved authority only");
  await page.getByLabel(/I have checked the project/).check();await button("Approve ceiling").click();
  await button("Project payments").click();await button("View approved payables").click();
  await button("Prepare charge").click();
  await page.getByLabel("Payer wallet").fill(id(960));
  await page.getByLabel("Payment policy").fill(id(961));
  await page.getByLabel("Policy version").fill(variant);
  if(variant==="external")await page.getByRole("combobox",{name:"Method",exact:true}).selectOption("EXTERNAL");
  await page.getByLabel("Total payable (NGN)").fill("12345.50");
  await page.getByLabel("Included tax (NGN)").fill("345.50");
  if(variant!=="external")await page.getByLabel("Deducted fee (NGN)").fill("125");
  const expiry=await page.evaluate(()=>new Date(Date.now()+3600000-new Date().getTimezoneOffset()*60000).toISOString().slice(0,16));
  await page.getByLabel(/Charge expires/).fill(expiry);
  await button("Preview charge").click();
  await expect(page.getByText("Total payable · NGN 12,345.50")).toBeVisible();
  if(variant!=="external")await expect(page.getByText(/Net beneficiary amount · NGN 11,875.00/)).toBeVisible();
  expect(calls).toEqual([]);
  await button("Authorise charge").click();
  await button("Confirm authorise charge").click();
  await expect(consent).not.toBeChecked();
  if(variant==="approved")await capture(page,run.project.name+"-payment-preview");
  await consent.check();await button("Confirm authorise charge").click();
  await expect(page.getByText(/Authorised · collection unconfirmed/)).toBeVisible();
  expect(calls).toEqual(["authorize"]);
  if(variant==="external"){
   await expect(button("Start or resume checkout")).toHaveCount(0);
   await button("Record external payment").click();
   await page.getByLabel("Provider account").fill(id(962));await page.getByLabel("External payment reference").fill("EXTERNAL-77");
   await consent.check();await button("Confirm record external payment").click();
   await expect(page.getByText("Funding unconfirmed")).toBeVisible();await expect(button("Allocate verified funds")).toHaveCount(0);
   expect(calls).toEqual(["authorize","external"]);return;
  }
  await button("Start or resume checkout").click();
  await expect(consent).not.toBeChecked();await consent.check();await button("Confirm start or resume checkout").click();
  if(variant==="uncertain"){
   await expect(page.getByText(/Outcome unconfirmed/)).toBeVisible();
   await expect(button("Start or resume checkout")).toHaveCount(0);
  }else{
   await expect(page.getByRole("link",{name:"Continue on pay.example.test"})).toHaveAttribute("referrerpolicy","no-referrer");
   await expect(button("Allocate verified funds")).toHaveCount(0);
  }
  await button("Refresh charge").click();
  await expect(page.getByText("Funding confirmed")).toBeVisible();
  expect(calls).toEqual(["authorize","checkout"]);
  await expect(button("Start or resume checkout")).toHaveCount(0);
  await button("Allocate verified funds").click();await consent.check();await button("Confirm allocate verified funds").click();
  await button("Release earnings").click();await consent.check();await button("Confirm release earnings").click();
  await expect(page.getByText(/Released · NGN 11,875.00/)).toBeVisible();
  await expect(button("Release earnings")).toHaveCount(0);
  await page.getByLabel("Refund reference").fill(id(956));await button("Check refund").click();
  await expect(page.getByText(/Refund · Pending · NGN 500.00/)).toBeVisible();
  expect(calls).toEqual(["authorize","checkout","allocate","release"]);
 });
}

for(const variant of ["material","company","rental","artisan","restricted"]){
 test("supplier ordering guards "+variant+" decisions",async({page},run)=>{
  const button=(name:string)=>page.getByRole("button",{name,exact:true});
  const consent=page.getByLabel(/I have checked the property and supplier/);
  const company=variant==="company";
  const calls:string[]=[];
  page.on("request",r=>{if(/supply-(create|review|reconcile|ledger|checkout)$/.test(r.url()))calls.push(r.url().split("-").at(-1)!);});
  await enter(page);await confirm(page);
  await page.getByRole("button",{name:company?/^Iroko Estates Company/:variant==="restricted"?/Lagoon Homes/:/^Personal Personal/}).click();
  await button("Orders and suppliers").click();
  if(variant==="restricted"){
    await expect(page.getByText(/isn’t available in your current account or workspace/)).toBeVisible();
    await expect(page.getByRole("button",{name:/^Supplies for/})).toHaveCount(0);expect(calls).toEqual([]);return;
  }
  await button(company?"Supplies for Marina Tower":"Supplies for Acacia Court").click();
  await expect(page.getByText("No orders on this page.")).toBeVisible();
  if(company){
   for(const name of ["rentals","service-bookings","returns","warranties"]){
    await page.getByLabel("Order type").selectOption(name);
    await expect(page.getByText("No orders on this page.")).toBeVisible();
   }
  }
  await button("Find suppliers").click();
  await expect(page.getByText("Portland cement")).toBeVisible();
  const kind=page.getByRole("combobox",{name:"Catalogue",exact:true});
  if(!company)await expect(kind.locator("option[value=wholesale]")).toHaveCount(0);
  if(company)await kind.selectOption("wholesale");
  if(variant==="rental")await kind.selectOption("equipment");
  if(variant==="artisan")await kind.selectOption("services");
  if(variant==="material")await capture(page,run.project.name+"-supplier-catalogue");
  await button("Prepare request").click();
  const instant=(days:number)=>page.evaluate(n=>new Date(Date.now()+n*86400000-new Date().getTimezoneOffset()*60000).toISOString().slice(0,16),days);
  if(variant==="artisan"){
   await page.getByLabel("Work requested").fill("Inspect courtyard drainage");
   await page.getByLabel("Maximum spend (NGN)").fill("5210.80");
  }else{
   if(variant==="rental"){
    await page.getByLabel(/Hire starts/).fill(await instant(4));
    await page.getByLabel("Duration in DAY").fill("2");
   }else await page.getByLabel("Quantity in BAG").fill(company?"12":"2");
   await page.getByLabel("Tax included (NGN)").fill("0");
   await page.getByLabel(/Total including tax/).fill(company?"99600":variant==="rental"?"28000":"17000");
  }
  if(company){
   await page.getByLabel("Active budget reference").fill("0193bc5e-f780-7000-8000-000000000910");
   await page.getByLabel("Budget line").fill("3");
  }
  await page.getByLabel(/Request deadline/).fill(await instant(2));await consent.check();await button("Submit proposal").click();
  await expect(page.getByRole("heading",{name:/ · Pending/})).toBeVisible();
  expect(calls.filter(v=>v!=="ledger")).toEqual(["create"]);
  if(company){await expect(button("Authorise order")).toHaveCount(0);return;}
  if(variant!=="material")return;
  async function decide(key:string){
   await button(key).click();await expect(consent).not.toBeChecked();await consent.check();
   await button("Confirm "+key.toLowerCase()).click();await expect(consent).toHaveCount(0);
  }
  await decide("Authorise order");
  await expect(page.getByText("No supplier receipt yet.")).toBeVisible();
  await decide("Send and reconcile");
  await expect(page.getByText("LG-224 · 2 BAG")).toBeVisible();
  await capture(page,run.project.name+"-supplier-delivery");
  await decide("Accept delivery or remedy");
  await expect(page.getByText("Waiting to send · Accept")).toBeVisible();
  await expect(button("Accept delivery or remedy")).toHaveCount(0);
  await decide("Send and reconcile");
  await button("Request return or warranty").click();await page.getByLabel("Remedy").selectOption("WARRANTY");
  await page.getByLabel("Issue with this delivery").fill("Sealed bag contained damp cement");
  await page.getByLabel(/Request deadline/).fill(await instant(3));await consent.check();await button("Submit proposal").click();
  await expect(page.getByText(/Warranty · Original order/)).toBeVisible();
  expect(calls.filter(v=>v!=="ledger")).toEqual(["create","review","reconcile","review","reconcile","create"]);
 });
}

for(const variant of ["visit","entry","handover","unsafe","company"]){
 test("supplier visits protect "+variant+" decisions",async({page},run)=>{
  const button=(name:string)=>page.getByRole("button",{name,exact:true});
  const company=variant==="company";
  const ref=(n:number)=>"0193bc5e-f780-7000-8000-000000000"+n;
  const calls:string[]=[];
  page.on("request",r=>{if(/supplier-(submit|decide)|supply-(checkout|handover|reconcile)/.test(r.url()))calls.push(r.url().split("-").at(-1)!);});
  await enter(page);await confirm(page);
  await page.getByRole("button",{name:company?/^Iroko Estates Company/:/^Personal Personal/}).click();
  await button("Orders and suppliers").click();
  await button(company?"Supplies for Marina Tower":"Supplies for Acacia Court").click();
  await page.getByText("Open an order by reference").click();
  await page.getByLabel("Order reference",{exact:true}).fill(ref(variant==="handover"?972:variant==="unsafe"?973:variant==="entry"?971:970));
  await button("Open order").click();
  if(variant==="handover"){
    const check=page.getByLabel(/I have checked the property and supplier/);
    await button("Share order status").click();
    await page.getByLabel("Replacement manager reference").fill(ref(976));
    await page.getByLabel("New assignment reference").fill(ref(977));
    await page.getByLabel("Permission revision").fill("3");
    await page.getByLabel(/Share until/).fill(new Date(Date.now()+4*86400000).toISOString().slice(0,16));
    await check.check();await button("Confirm share order status").click();
    await expect(page.getByText(/Replacement manager · Status shared/)).toBeVisible();
    await button("Revoke status access").click();await check.check();await button("Confirm revoke status access").click();
    await expect(button("Share order status")).toBeVisible();
    expect(calls).toEqual(["handover","handover"]);return;
  }
  await button("Manage visit").click();await button("Refresh visit").click();
  const confirmTask=async(name:string,detail="")=>{
   if(detail)await page.getByLabel("Visit details or reason").fill(detail);
   await page.getByRole("checkbox").check();await button("Confirm "+name.toLowerCase()).click();
  };
  if(variant==="entry"){
    await button("Issue entry code").click();
    await page.getByRole("combobox",{name:"On-site contact"}).selectOption("SECURITY_POST");
    await page.getByLabel("On-site directions (optional)").fill("North gate");
    await confirmTask("Issue entry code");
    await expect(page.getByText("One-time entry code")).toBeVisible();
    await button("Hide code").click();await expect(page.getByText("One-time entry code")).toHaveCount(0);
    await button("Refresh visit").click();await button("Revoke entry").click();await confirmTask("Revoke entry");
    await expect(page.getByText(/Decision recorded/)).toBeVisible();
    expect(calls).toEqual(["decide","decide"]);return;
  }
  await expect(page.getByText("Supply pipe inspected and replaced")).toBeVisible();
  if(company){
    await expect(page.getByText(/Work decisions require/)).toBeVisible();
    await expect(button("Accept work")).toHaveCount(0);expect(calls).toEqual([]);return;
  }
  await button("Before photo 1").click();
  const link=page.getByRole("link",{name:/Open private photo/});
  if(variant==="unsafe"){
   await expect(page.getByRole("alert").first()).toBeVisible();
   await expect(link).toHaveCount(0);expect(calls).toEqual([]);return;
  }
  await expect(link).toHaveAttribute("referrerpolicy","no-referrer");
  await capture(page,run.project.name+"-supplier-visit");
  await button("Accept work").click();await confirmTask("Accept work","The repair matches the report");
  await expect(page.getByText(/Completed · Decision recorded/)).toBeVisible();
  await button("Refresh visit").click();await button("Review artisan").click();
  await page.getByRole("combobox",{name:/Quality/}).selectOption("5");
  await confirmTask("Review artisan","Completed repair and left the area clean.");
  await expect(page.getByText(/Review · Pending/)).toBeVisible();
  await button("Submit complaint").click();await page.getByRole("combobox",{name:"Complaint reason"}).selectOption("WARRANTY");
  await confirmTask("Submit complaint","Warranty terms missing on the report");
  await expect(page.getByText(/Complaint · Cleared/)).toBeVisible();
  await button("Check feedback").click();await expect(page.getByText(/Review · Pending/)).toBeVisible();
  await button("Appeal decision").click();await confirmTask("Appeal decision","Please review the warranty evidence.");
  await expect(page.getByText(/Appeal · Pending/)).toBeVisible();
  expect(calls).toEqual(["decide","submit","submit","submit"]);
 });
}

for(const variant of ["personal","company","limited company","over budget","fractional kobo"]){
 test("material quotes protect "+variant+" decisions",async({page},run)=>{
  const button=(name:string)=>page.getByRole("button",{name,exact:true});
  const company=variant.endsWith("company");
  const ref=(n:number)=>"0193bc5e-f780-7000-8000-000000000"+n;
  const calls:string[]=[];
  page.on("request",r=>{if(/supply-(tender-select|review|payment|reconcile)/.test(r.url()))calls.push(r.url().split("-").at(-1)!);});
  if(variant==="company"){
   await page.goto("/");
   await page.getByLabel("Email or phone number").fill("approver@example.test");
   await button("Send sign-in code").click();
  }else await enter(page);
  await confirm(page);
  await page.getByRole("button",{name:company?/^Iroko Estates Company/:/^Personal Personal/}).click();
  await button("Orders and suppliers").click();
  await button(company?"Supplies for Marina Tower":"Supplies for Acacia Court").click();
  await button("Requests for quotes").click();
  if(company)await expect(page.getByText("No requests on this page.")).toBeVisible();
  await button("New quote request").click();
  const date=(days:number)=>new Date(Date.now()+days*86400000).toISOString().slice(0,16);
  await page.getByLabel("Delivery region").fill("NG-LA");
  await page.getByLabel("Budget ceiling (NGN)").fill(variant==="over budget"?"1000":"20500.75");
  await page.getByLabel(/Bids close/).fill(date(3));
  if(company){
   await page.getByLabel("Budget reference",{exact:true}).fill(ref(917));
   await page.getByLabel("Budget line",{exact:true}).fill("4");
  }
  await page.getByLabel("Supplier workspace references").fill(ref(916)+","+ref(916));
  await page.getByLabel("Material type reference").fill(ref(915));
  await page.getByLabel("Specification",{exact:true}).fill("Cement for the lobby");
  await page.getByLabel("Quantity",{exact:true}).fill(variant==="fractional kobo"?"2.500001":"2.5");
  await page.getByRole("combobox",{name:"Measure",exact:true}).selectOption("TONNE");
  await page.getByLabel(/Delivery due/).fill(date(6));
  await button("Add another material").click();
  await button("Remove material 2").click();
  await button("Save quote request").click();
  await expect(page.getByText(/distinct supplier workspace/)).toBeVisible();
  await page.getByLabel("Supplier workspace references").fill(ref(916));
  await button("Save quote request").click();
  await expect(page.getByText(ref(941),{exact:true})).toBeVisible();
  await button("All requests").click();
  if(company)await button("Review request").click();
  else{
   await page.getByLabel("Quote request reference").fill(ref(941));
   await button("Open request").click();
  }
  if(variant==="limited company"){
   await expect(page.getByText(/Proposed · NG-LA/)).toBeVisible();
   await expect(button("Approve publication")).toHaveCount(0);
   expect(calls).toEqual([]);return;
  }
  async function reviewExpense(n:number){
    await page.getByText("Request independent company approval",{exact:true}).click();
    await page.getByLabel("Reason for company approval").fill("Purchase materials for the lobby");
    await button("Check approval policy").click();
    await expect(page.getByText("Expense policy · Revision 3")).toBeVisible();
    await page.getByLabel(/I reviewed the amount and approval requirements/).check();
    await button("Send for independent review").click();
    await expect(page.getByText("Pending · "+ref(n),{exact:true})).toBeVisible();
  }
  if(company)await reviewExpense(918);
  await button("Approve publication").click();
  if(company)await page.getByLabel(/Commercial expense approval/).fill(ref(918));
  await page.getByLabel(/I authorise publication/).check();
  await button("Confirm publication").click();
  await button("Send approved request").click();
  await expect(page.getByText(/Delivery to the property gate/)).toBeVisible();
  if(variant==="over budget"||variant==="fractional kobo"){
   await expect(button("Review this bid")).toHaveCount(0);expect(calls).toEqual([]);return;
  }
  await expect(page.getByText("NGN 16,752.50",{exact:true})).toBeVisible();
  await expect(page.locator("body")).toHaveJSProperty("scrollWidth",await page.evaluate(()=>window.innerWidth));
  if(company)await capture(page,run.project.name+"-company-bid");
  await button("Review this bid").click();
  await page.getByLabel(/I checked this bid/).check();
  await button("Propose purchase").click();
  await expect(page.getByText(/Quote request .* · Bid/)).toBeVisible();
  await expect(button("Authorise order")).toBeVisible();
  if(company)await reviewExpense(919);
  expect(calls).toEqual(["select"]);
 });
}

for(const write of [true,false]){
 test("approval policies protect company revisions "+(write?"with permission":"without permission"),async({page},run)=>{
  const button=(name:string)=>page.getByRole("button",{name,exact:true});
  if(write){
    await page.goto("/");
    await page.getByLabel("Email or phone number").fill("approver@example.test");
    await button("Send sign-in code").click();
  }else await enter(page);
  await confirm(page);
  await page.getByRole("button",{name:/^Iroko Estates Company/}).click();
  await button("My authority").click();
  await button("Approval policies").click();
  await expect(page.getByText("No visible policies on this page.")).toBeVisible();
  if(!write){
   await expect(button("New policy")).toHaveCount(0);return;
  }
  await button("New policy").click();
  await page.getByLabel("Threshold in minor units").fill("1450000");
  await page.getByLabel("Currency code",{exact:true}).fill("NGN");
  await button("Add approval level").click();
  await page.getByLabel("Approver permission").last().fill("maintenance:approve");
  const check=page.getByLabel(/I reviewed the scope and requirements/);
  await check.check();
  await page.getByLabel("Approver permission").first().fill("finance:write");
  await expect(check).not.toBeChecked();
  await check.check();
  await button("Save and activate policy").click();
  await expect(page.getByText(/Include an independent finance:approve/)).toBeVisible();
  await page.getByLabel("Approver permission").first().fill("finance:approve");
  await check.check();
  await button("Save and activate policy").click();
  await expect(page.getByText(/Level 2 · maintenance:approve/)).toBeVisible();
  await button("Refresh policy").click();
  await button("Revise policy").click();
  await page.getByLabel("Approvers required",{exact:true}).first().fill("2");
  await check.check();
  await button("Activate new revision").click();
  await expect(page.getByText(/2 required · Recent MFA/)).toBeVisible();
  await expect(page.getByRole("heading",{name:/Revision 2/})).toBeVisible();
  await button("Deactivate policy").click();
  await page.getByLabel(/I reviewed this version/).check();
  await button("Confirm policy change").click();
  await expect(button("Activate policy")).toBeVisible();
  await expect(page.getByText("NGN 14,500.00",{exact:true})).toBeVisible();
  await capture(page,run.project.name+"-policies");
  await button("All policies").click();
  await expect(button("View policy")).toHaveCount(2);
  await button("Back to my authority").click();
  await expect(page.getByRole("heading",{name:"Approval queue"})).toBeVisible();
 });
}

test("owner profile protects private contacts and rejects stale revisions",async({page},run)=>{
 const button=(name:string)=>page.getByRole("button",{name,exact:true});
 await enter(page);await confirm(page);
 await page.getByRole("button",{name:/^Personal Personal/}).click();
 await button("Maybe later").click();
 await button("Settings").click();
 await button("Check account eligibility").click();
 await expect(page.getByText("Complete identity verification",{exact:true})).toBeVisible();
 await expect(page.getByText("Account checks met",{exact:true})).toBeVisible();
 await button("Close personal details").click();
 await button("Edit owner profile").click();
 const name=page.getByLabel("Preferred name",{exact:true});
 await name.fill("Ada");
 await page.getByLabel("Language codes").fill("en-NG, ig");
 await page.getByRole("checkbox",{name:"Captions",exact:true}).check();
 await button("Save owner profile").click();
 await expect(page.getByText("Personal property profile saved.")).toBeVisible();
 await expect(page.getByLabel(/Make my owner profile public/)).not.toBeChecked();
 await expect(page.getByLabel(/Receive marketing updates/)).not.toBeChecked();
 await capture(page,run.project.name+"-owner-profile");
 await name.fill("Discard this change");
 await button("Reload saved profile").click();
 await expect(name).toHaveValue("Ada");
 await name.fill("Concurrent edit");
 const rejected=page.waitForResponse(r=>r.url().endsWith("/owner-profile-save"));
 await button("Save owner profile").click();
 expect((await rejected).status()).toBe(409);
 await expect(name).toHaveValue("Concurrent edit");
 await button("Reload saved profile").click();
 await expect(name).toHaveValue("Other device");
 await button("Close personal details").click();
 await button("Private contacts").click();
 await button("Add private contact").click();
 await page.getByLabel("Contact name",{exact:true}).fill("Private neighbour");
 await button("Save private contact").click();
 await expect(page.getByText(/Provide the email or international/)).toBeVisible();
 await page.getByLabel("Contact email",{exact:true}).fill("neighbour@example.test");
 await button("Save private contact").click();
 await expect(page.getByText("Unconfirmed contact")).toBeVisible();
 await button("Reload contacts").click();
 await button("Remove contact").click();
 await button("Keep contact").click();
 await expect(page.getByText("Private neighbour",{exact:true})).toBeVisible();
 await button("Remove contact").click();
 await button("Confirm contact removal").click();
 await expect(page.getByText("No additional contacts saved.")).toBeVisible();
});
