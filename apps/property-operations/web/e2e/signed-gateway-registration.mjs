import assert from "node:assert/strict";
import { createHmac } from "node:crypto";
import { setTimeout as delay } from "node:timers/promises";
import { chromium } from "@playwright/test";

const { OWNESTO_TEST_ORIGIN: origin, OWNESTO_TEST_REPLICA: replica, OWNESTO_TEST_OTP: capture,
  OWNESTO_TEST_EMAIL: email, OWNESTO_TEST_PHONE: phone } = process.env;

for (const address of [origin, capture, replica]) {
  const url = new URL(address);
  assert.equal(url.protocol, "http:");
  assert.equal(url.hostname, "127.0.0.1");
}
assert.match(email, /^ownesto-[a-f0-9-]+@browser\.cross$/);

function authenticatorCode(secret) {
  const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";
  const bytes = [];
  let remaining = 0;
  let bits = 0;
  for (const digit of secret) {
    const value = alphabet.indexOf(digit);
    assert.ok(value >= 0, "Invalid authenticator key format");
    bits = (bits << 5) | value;
    remaining += 5;
    if (remaining >= 8) {
      remaining -= 8;
      bytes.push((bits >>> remaining) & 0xff);
    }
  }
  const time = Buffer.alloc(8);
  time.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30_000)));
  const digest = createHmac("sha1", Buffer.from(bytes)).update(time).digest();
  return String((digest.readUInt32BE(digest.at(-1) & 15) & 0x7fffffff) % 1_000_000).padStart(6, "0");
}

async function newCode(previous = "", purpose = "") {
  const deadline = Date.now() + 30_000;
  while (Date.now() < deadline) {
    const response = await fetch(capture + "/otp?" + new URLSearchParams({ previous, purpose }), {
      signal: AbortSignal.timeout(2000),
    });
    if (response.status === 200) {
      const code = await response.text();
      assert.ok(/^\d{6}$/.test(code), "Invalid OTP format");
      return code;
    }
    await delay(350);
  }
  throw new Error("The isolated notification capture received no new code");
}

const browser = await chromium.launch();
let lastAction = "launch";
try {
  const page = await browser.newPage();
  // The browser may drop a response body before a test can ask for it. The page
  // therefore hands over a copy of each answer it read. A lost body is taken from
  // that copy: the same answer to the same request, never a repeated request.
  const copies = new Map();
  const answered = new Map();
  await page.exposeBinding("ownestoTestCopy", (_, path, body) => {
    copies.set(path, [...(copies.get(path) ?? []), body]);
  });
  await page.addInitScript(() => {
    const send = window.fetch.bind(window);
    window.fetch = async (...input) => {
      const response = await send(...input);
      const path = new URL(response.url || "/", location.origin).pathname;
      if (path.startsWith("/api/ownesto/"))
        response.clone().text().catch(() => "").then(body => window.ownestoTestCopy(path, body));
      return response;
    };
  });
  page.on("response", response => {
    const path = new URL(response.url()).pathname;
    if (!path.startsWith("/api/ownesto/")) return;
    const position = answered.get(path) ?? 0;
    answered.set(path, position + 1);
    const read = response.json.bind(response);
    response.json = () => read().catch(async error => {
      for (const end = Date.now() + 5_000; Date.now() < end; await delay(50)) {
        const body = copies.get(path)?.[position];
        if (body) return JSON.parse(body);
      }
      throw error;
    });
  });
  let actionCount = 0;
  page.on("response", async (response) => {
    const path = new URL(response.url()).pathname;
    if (/^\/api\/ownesto\/[a-z-]+$/.test(path)) {
      lastAction = path.slice("/api/ownesto/".length) + " HTTP " + response.status();
    }
    if (/^\/api\/ownesto\/[a-z-]+$/.test(path) && ++actionCount % 100 === 0) {
      console.info("Browser checkpoint", actionCount, lastAction);
    }
    if (path.startsWith("/api/ownesto/") && !response.ok()) {
      const code = (await response.json().catch(() => null))?.error?.code;
      console.error("Ownesto action", path, response.status(), code);
    }
  });
  const heading = (name) => page.getByRole("heading", { name, exact: true });
  const button = (name) => page.getByRole("button", { name, exact: true });
  const wait = async (locator) => {
    // Capture only the caller's source location, never the locator or field values.
    const caller = new Error().stack?.split("\n")[2]?.match(/mjs:(\d+:\d+)/)?.[1];
    try {
      await locator.waitFor({ timeout: 15_000 });
    } catch (error) {
      console.error("Expected screen missing at", caller, "after", lastAction);
      throw error;
    }
  };
  const enterCode = async (value) => {
    await page.getByLabel("One-time code").fill(value);
    await button("Verify code").click();
  };
  await page.goto(origin);
  await button("Create an account").click();
  await page.getByLabel("Display name").fill("Ownesto Browser Test");
  await page.getByLabel("Email address").fill(email);
  await page.getByLabel("Phone number").fill(phone);
  await button("Continue with verification").click();
  await wait(page.getByLabel("One-time code"));
  const otp = await newCode();
  await enterCode(otp);

  const emailStep = button("Send verification code");
  const authenticator = button("Get setup key");
  await wait(emailStep.or(authenticator));
  if (await emailStep.isVisible()) {
    await emailStep.click();
    await enterCode(await newCode(otp));
  }
  await authenticator.click();
  const secret = await page.locator("code.panel").textContent();
  if (Date.now() % 30_000 > 27_000) await delay(3200);
  const enrollmentWindow = Math.floor(Date.now() / 30_000);
  await enterCode(authenticatorCode(secret.trim()));
  const backup = button("I’ve saved my codes");
  await wait(backup.or(heading("Your workspaces")));
  if (await backup.isVisible()) await backup.click();
  await wait(heading("Your workspaces"));
  assert.ok((await page.context().cookies()).some((cookie) =>
    cookie.name === "ownesto-session" && cookie.httpOnly && cookie.sameSite === "Strict"));

  // Exercise an expired access window against two separate production Next.js
  // workers. The browser shares one opaque session cookie across loopback ports.
  const readAccount = (base) => page.context().request.post(base + "/api/ownesto/account", {
    headers: { Origin: base, "X-Ownesto-Request": "1" }, data: {},
  });
  assert.equal((await readAccount(replica)).status(), 200);
  assert.equal((await fetch(capture + "/rotate", { method: "POST" })).status, 204);
  const responses = await Promise.all([origin, replica, replica, origin].map(readAccount));
  for (const response of responses) assert.equal(response.status(), 200, "Concurrent account refresh");
  assert.equal((await fetch(capture + "/rotate", { method: "POST" })).status, 409);
  await page.reload();
  await wait(heading("Your workspaces"));

  await button("Verify my identity").click();
  await wait(heading("Identity verification"));
  await page.getByLabel("Front of identity document").setInputFiles({
    name: "test-identity.pdf", mimeType: "application/pdf",
    buffer: Buffer.from("%PDF-1.7\n" + "Synthetic identity evidence ".repeat(120)),
  });
  const checkFile = button("Check file status");
  const submitEvidence = button("Submit evidence for review");
  await wait(checkFile);
  for (let attempt = 0; attempt < 20 && await submitEvidence.isDisabled(); attempt++) {
    await checkFile.click();
    await delay(800);
  }
  assert.ok(await submitEvidence.isEnabled(), "The evidence provider did not mark the test file ready");
  await submitEvidence.click();
  await wait(page.getByText("Evidence submitted for identity review.", { exact: true }));
  const outcome = page.locator("section").filter({ has: heading("Identity verification") }).getByText("Verified", { exact: true });
  const checkCase = button("Check status");
  for (let attempt = 0; attempt < 20 && !await outcome.isVisible(); attempt++) {
    await checkCase.click();
    await delay(800);
  }
  await wait(outcome);
  const reviewList = page.waitForResponse(r => r.url().endsWith("/api/ownesto/identity-records"));
  await button("Account verification history").click();
  const records = await reviewList;
  assert.equal(records.status(), 200, "The account verification history did not load");
  const checks = (await records.json()).data.items;
  assert.equal(checks.length, 1);
  assert.equal(checks[0].verification_type, "IDENTITY");
  const reviewDetail = page.waitForResponse(r => r.url().endsWith("/api/ownesto/identity-record"));
  await button("Review check").click();
  const detail = await reviewDetail;
  assert.equal(detail.status(), 200);
  const selectedCheck = (await detail.json()).data;
  assert.equal(selectedCheck.verification_id, checks[0].verification_id);
  assert.equal(selectedCheck.status, "VERIFIED");
  await wait(page.getByText("Identity · Verified", {exact: true}));
  await button("Close history").click();
  await button("Back").click();
  await wait(heading("Your workspaces"));
  const personal = page.getByRole("button", { name: /Ownesto Browser Test.*Personal/ });
  await wait(personal);
  const dashboard = page.waitForResponse((response) =>
    new URL(response.url()).pathname === "/api/ownesto/owner-dashboard");
  await personal.click();
  await wait(heading("Overview"));
  assert.equal((await dashboard).status(), 200, "The personal overview did not load from the gateway");
  await wait(heading("Properties by status"));
  await button("Customise dashboard").click();
  await button("Remove Calendar").click();
  await button("Save layout").click();
  await wait(button("Customise dashboard"));
  assert.equal(await heading("Next 14 days").count(), 0);
  await button("Start my first task").click();
  await wait(heading("Start a property draft"));
  await button("Add property").click();
  await wait(heading("Complete the draft"));
  await page.getByLabel("Property name").fill("Ownesto Browser Test Apartment");
  await page.getByLabel("Property type").fill("Apartment");
  await page.getByLabel("Street address").fill("12 Fixture Road");
  await page.getByLabel("City or town").fill("Ikeja");
  await page.getByLabel("State or region").fill("Lagos");
  await button("Save property draft").click();
  await wait(heading("Ownesto Browser Test Apartment"));
  const throughGateway = async (label, action) => {
    // Read the body as soon as it arrives. The browser may drop it afterwards.
    const [response] = await Promise.all([
      page.waitForResponse(r => new URL(r.url()).pathname === "/api/ownesto/" + action)
        .then(async r => ({ status: r.status(), body: r.ok() ? await r.json() : null })),
      button(label).click(),
    ]).catch(error => {
      // Only include the static action key. Browser traces can contain private fields.
      throw new Error(action + " did not complete (" + error.name + ")");
    });
    assert.equal(response.status, 200, action + " did not return a confirmed result");
    return response.body;
  };
  await button("Edit property").click();
  await page.getByLabel("Year built").fill("2019");
  await page.getByLabel("Description").fill("Two bedrooms near the garden entrance.");
  await throughGateway("Save property changes", "property-update");
  await wait(page.getByText("Two bedrooms near the garden entrance.", { exact: true }));
  await throughGateway("Buildings and units", "unit-list");
  await button("Add unit").click();
  await page.getByLabel("Unit type").selectOption("BUILDING");
  await page.getByLabel("Unit name").fill("Garden building");
  await throughGateway("Save unit", "unit-add");
  await button("Add inside").click();
  await page.getByLabel("Unit name").fill("Garden 1");
  await throughGateway("Save unit", "unit-add");
  await wait(page.getByText("Garden 1", { exact: true }));
  const unitRow = page.getByRole("listitem").filter({ hasText: "Garden 1" });
  await unitRow.getByRole("button", { name: "Edit unit" }).click();
  await page.getByLabel("Unit name").fill("Garden 1A");
  await throughGateway("Save unit", "unit-edit");
  await wait(page.getByText("Garden 1A", { exact: true }));
  await throughGateway("Assets and servicing","equipment");
  await button("Register asset").click();
  await page.getByLabel("Asset name").fill("Test inverter");
  await page.getByLabel("Asset type").fill("INVERTER");
  await page.getByLabel("Installation date").fill("2026-01-01");
  await page.getByLabel("Service interval in days").fill("90");
  const inverter=(await throughGateway("Save asset","equipment-add")).data;
  assert.equal(inverter.next_service_due,"2026-04-01");
  await button("Edit asset").click();
  await page.getByLabel("Serial number",{exact:true}).fill("TEST-INV-26");
  const confirmRecord=()=>page.getByRole("checkbox",{name:/I reviewed the changes to this record/}).check();
  await confirmRecord();
  const revisedAsset=(await throughGateway("Save asset","equipment-edit")).data;
  assert.equal(revisedAsset.id,inverter.id);
  assert.equal(revisedAsset.serial_number,"TEST-INV-26");
  await button("Schedule service").click();
  await page.getByLabel("Next due date").fill(new Date(Date.now()+60*86400000).toISOString().slice(0,10));
  const servicePlan=(await throughGateway("Save schedule","schedule-add")).data;
  assert.equal(servicePlan.asset_id,inverter.id);
  await button("Edit schedule").click();
  await page.getByLabel("Schedule status").selectOption("PAUSED");
  await confirmRecord();
  const pausedPlan=(await throughGateway("Save schedule","schedule-edit")).data;
  assert.equal(pausedPlan.id,servicePlan.id);
  assert.equal(pausedPlan.status,"PAUSED");
  await button("Asset register").click();
  const plans=(await throughGateway("Preventive schedules","schedules")).data;
  assert.ok(plans.some(v=>v.id===servicePlan.id&&v.status==="PAUSED"));
  await throughGateway("Inspection reports","observations");
  await wait(page.getByText("No records for this property yet.",{exact:true}));
  await throughGateway("Utilities","utilities");
  await button("Add utility").click();
  await page.getByLabel("Provider name",{exact:true}).fill("Test water provider");
  await page.getByRole("combobox",{name:"Utility type",exact:true}).selectOption("WATER");
  await page.getByLabel("Last four account characters only").fill("1010");
  await page.getByRole("combobox",{name:"Meter type",exact:true}).selectOption("SHARED");
  await page.getByLabel("Billing responsibility").selectOption("SHARED");
  const water=await throughGateway("Save utility","utility-add");
  assert.equal(water.data.account_ref_last4,"1010");
  await button("Edit utility").click();
  await page.getByLabel("Provider name",{exact:true}).fill("Test water supply");
  const changedWater=await throughGateway("Save utility","utility-edit");
  assert.equal(changedWater.data.id,water.data.id);
  await wait(page.getByText(/Test water supply/));
  await button("Set allocation rule").click();
  await page.getByLabel("Allocation method").selectOption("PERCENTAGE");
  await page.getByLabel("Party 1",{exact:true}).fill("West wing");
  await page.getByLabel("Party 2",{exact:true}).fill("East wing");
  await page.getByLabel("Basis points 1").fill("6000");
  await page.getByLabel("Basis points 2").fill("4000");
  await page.getByLabel(/Use this rule for new allocations/).check();
  const division=await throughGateway("Save allocation rule","utility-rule");
  assert.equal(division.data.version_no,1);
  await wait(page.getByText("Allocation v1",{exact:true}));
  await throughGateway("Meter readings","utility-readings");
  await page.getByText("Record reading",{exact:true}).click();
  await page.getByLabel("Meter value").fill("34.7");
  await page.getByLabel("Measurement",{exact:false}).selectOption("M3");
  const originalReading=await throughGateway("Save reading","utility-record");
  assert.equal(originalReading.data.value,34.7);
  await wait(page.getByText(/34.7 M3/));
  await throughGateway("Bills","utility-bills");
  await page.getByText("Record bill",{exact:true}).click();
  await page.getByLabel("Period start").fill("2026-03-01");
  await page.getByLabel("Period end").fill("2026-03-31");
  await page.getByLabel("Bill amount").fill("22500.01");
  const waterBill=await throughGateway("Save bill","utility-bill");
  assert.equal(waterBill.data.amount_minor,2250001);
  await page.getByLabel(/Apply current rule/).check();
  const allocated=await throughGateway("Allocate bill","utility-act");
  assert.equal(allocated.data.allocation[0].amount_minor,1350001);
  await page.getByLabel("Dispute reason").fill("Meter correction requested");
  await page.getByLabel(/Dispute this allocation/).check();
  const contested=await throughGateway("Dispute bill","utility-act");
  assert.deepEqual(contested.data.original_allocation,allocated.data.allocation);
  await page.getByLabel(/Apply current rule/).check();
  const resolvedBill=await throughGateway("Resolve bill","utility-act");
  assert.equal(resolvedBill.data.status,"RESOLVED");
  await wait(page.getByText(/Resolved/));
  {
  await throughGateway("Service charges","budgets");
  await button("New budget").click();
  await page.getByLabel("Budget start").fill("2027-01-01");
  await page.getByLabel("Budget end").fill("2027-12-31");
  await page.getByLabel("Category 1").fill("Cleaning");
  await page.getByLabel("Expected amount 1").fill("48000");
  const plan=await throughGateway("Save draft budget","budget-create");
  assert.equal(plan.data.total_expected_minor,4800000);
  await button("Edit budget").click();
  await page.getByLabel("Expected amount 1").fill("45000");
  const editedPlan=await throughGateway("Save draft budget","budget-edit");
  assert.equal(editedPlan.data.total_expected_minor,4500000);
  await wait(page.getByText("Expected NGN 45,000.00",{exact:true}));
  await page.getByLabel(/I reviewed the amounts/).check();
  await throughGateway("Approve budget","budget-approve");
  await wait(page.getByText("No items yet.",{exact:true}));
  const addEntry=async(description,amount,adjustment)=>{
    await page.getByText("Record budget item",{exact:true}).click();
    if(adjustment){
     await page.getByLabel("Item type").selectOption("ADJUSTMENT");
     await page.getByLabel("Original entry").selectOption(adjustment);
    }
    await page.getByLabel(/Item amount/).fill(amount);
    await page.getByLabel("Date incurred").fill("2027-02-01");
    await page.getByLabel("Item description").fill(description);
    await page.getByLabel(/Add a permanent entry/).check();
    return throughGateway("Record item","charge-record");
  };
  const entry=await addEntry("Monthly cleaning","3750");
  await wait(page.getByText(/2027-02-01 · Monthly cleaning/));
  const adjustment=await addEntry("Credit for missed visit","-125",entry.data.id);
  assert.equal(adjustment.data.adjusts_id,entry.data.id);
  await wait(page.getByText(/2027-02-01 · Credit for missed visit/));
  await page.getByLabel(/I reviewed the entries/).check();
  const closed=await throughGateway("Close budget","budget-close");
  assert.equal(closed.data.status,"CLOSED");
  assert.equal(closed.data.lines[0].adjusted_minor,-12500);
  await throughGateway("All budgets","budgets");
  const details=await throughGateway("Open budget","budget");
  assert.equal(details.data.id,closed.data.id);
  }
  await throughGateway("Property history", "property-history");
  await button("Ownership evidence").click();
  await wait(heading("Ownership evidence"));
  const certificateUpload=page.waitForResponse(r=>new URL(r.url()).pathname==="/api/ownesto/ownership-upload");
  await page.getByLabel("Certificate of occupancy").setInputFiles({
    name: "test-authority.pdf", mimeType: "application/pdf",
    buffer: Buffer.from("%PDF-1.7\n" + "Synthetic authority evidence ".repeat(120)),
  });
  const certificateReference=(await (await certificateUpload).json()).data.media.media_id;
  const attach = button("Attach ownership documents");
  await wait(checkFile);
  for (let attempt = 0; attempt < 20 && await attach.isDisabled(); attempt++) {
    await checkFile.click();
    await delay(800);
  }
  await attach.click();
  const submitClaim = button("Submit ownership claim");
  await wait(submitClaim);
  await submitClaim.click();
  await wait(page.getByText("Claim submitted for review.", { exact: true }));
  await wait(checkCase);
  const titleOutcome=page.getByText("Verified", {exact:true});
  // The verification worker can still be processing the claim after submission.
  // Refresh only via the owner control. Any failed sync still fails the test.
  for(let attempt=0;attempt<20&&!await titleOutcome.isVisible();attempt++){
    await throughGateway("Check status","ownership-sync");
    await delay(800);
  }
  await wait(titleOutcome);
  await button("Back to property").click();
  await page.getByText("Use this property for professional services", { exact: true }).click();
  await throughGateway("Register verified property", "property-register");
  await wait(page.getByText(/Workspace reference/));
  {
    const register=(await throughGateway("Sales","sales-list")).data;
    assert.deepEqual(register.items,[]);
    const portfolio=(await throughGateway("Open a sale","owner-properties")).data;
    const site=portfolio.items.find(p=>p.title==="Ownesto Browser Test Apartment");
    assert.ok(site,"Verified personal property must appear in active inventory");
    await page.getByLabel("Property for sale").selectOption(site.id);
    await page.getByLabel("Asking price in minor units").fill("9000000000");
    const opened=(await throughGateway("Create sale record","sales-open")).data;
    assert.equal(opened.property_id,site.id);
    assert.equal(opened.status,"INQUIRY");
    await button("Add a check").click();
    await page.getByLabel("Check category").selectOption("TITLE_SEARCH");
    await page.getByLabel("Check title").fill("Review title history");
    const check=(await throughGateway("Save check","sales-add-check")).data;
    assert.equal(check.blocking,true);
    await button("Update check").click();
    await page.getByLabel("Check outcome").selectOption("RESOLVED");
    await page.getByLabel("Resolution note").fill("Disposable browser test only");
    const changed=(await throughGateway("Save check","sales-update-check")).data;
    assert.equal(changed.id,check.id);
    assert.equal(changed.status,"RESOLVED");
    const noRoom=(await throughGateway("Check data room","sales-room")).data;
    assert.equal(noRoom.room,null);
    await button("Open data room").click();
    await page.getByLabel("I reviewed the sale and the access consequences").check();
    const room=(await throughGateway("Confirm room opening","sales-room-open")).data;
    assert.equal(room.sale_id,opened.id);
    assert.deepEqual(room.documents,[]);
    await button("Add room document").click();
    await page.getByLabel("Room document title").fill("Synthetic sales certificate");
    await page.getByLabel("Restricted sale document").setInputFiles({
      name:"sale-review.pdf",mimeType:"application/pdf",
      buffer:Buffer.from("%PDF-1.7\n"+"Synthetic owner sale review ".repeat(120))
    });
    await page.getByLabel("I reviewed the sale and the access consequences").check();
    const publish=button("Confirm room document");
    for(let i=0;i<30&&await publish.isDisabled();i++){
      const scan=button("Check document status");
      if(await scan.isVisible())await scan.click();
      await delay(500);
    }
    const attached=(await throughGateway("Confirm room document","sales-room-document")).data;
    assert.equal(attached.documents[0].category,"TITLE");
    await button("Grant room access").click();
    await page.getByLabel("Recipient name").fill("Test visitor");
    await page.getByLabel("Recipient service reference").fill(process.env.OWNESTO_TEST_VISITOR);
    await page.getByLabel("Access purpose code").fill("title.review");
    await page.getByLabel("Days of access").fill("2");
    await page.getByRole("checkbox",{name:"Title",exact:true}).check();
    await page.getByLabel("I reviewed the sale and the access consequences").check();
    const grantAnswer=page.waitForResponse(r=>new URL(r.url()).pathname==="/api/ownesto/sales-room-grant");
    await button("Confirm room access").click();
    const firstGrant=await grantAnswer;
    let granted;
    if(firstGrant.status()===403){
      assert.equal((await firstGrant.json()).error.code,"STEP_UP_REQUIRED");
      if(Math.floor(Date.now()/30000)===enrollmentWindow)await delay(30500-Date.now()%30000);
      if(Date.now()%30000>26000)await delay(4300);
      await enterCode(authenticatorCode(secret.trim()));
      await wait(page.getByText(/Security confirmed. Check the details/));
      granted=(await throughGateway("Confirm room access","sales-room-grant")).data;
    }else{
      assert.equal(firstGrant.status(),200);
      granted=(await firstGrant.json()).data;
    }
    assert.deepEqual(granted.grants[0].categories,["TITLE"]);
    assert.equal(granted.grants[0].grantee_ref_id,process.env.OWNESTO_TEST_VISITOR);
    await button("Revoke Test visitor").click();
    await page.getByLabel("I reviewed the sale and the access consequences").check();
    const revoked=(await throughGateway("Confirm revocation","sales-room-revoke")).data;
    assert.ok(revoked.grants[0].revoked_at);
    await button("Remove Synthetic sales certificate").click();
    await page.getByLabel("I reviewed the sale and the access consequences").check();
    const removed=(await throughGateway("Confirm file removal","sales-room-remove")).data;
    assert.deepEqual(removed.documents,[]);
    assert.equal((await throughGateway("Refresh data room","sales-room")).data.room.id,room.id);
    await button("Manage sale status").click();
    await page.getByLabel("Sale action").selectOption("CANCEL");
    await page.getByLabel("Reason code").fill("OWNER_WITHDREW");
    await page.getByLabel(/I reviewed the sale/).check();
    const ended=(await throughGateway("Confirm sale status","sales-end")).data;
    assert.equal(ended.id,opened.id);
    assert.equal(ended.status,"CANCELLED");
    await wait(page.getByText(/Reason · Owner withdrew/i));
    const updated=(await throughGateway("Sales register","sales-list")).data;
    assert.equal(updated.items[0].id,opened.id);
    const final=(await throughGateway("Review sale "+opened.id.slice(-8),"sales-read")).data;
    assert.equal(final.status,"CANCELLED");
  }
  {
    const places=(await throughGateway("Property passports","passport-places")).data.items;
    const source=places.find(p=>p.name==="Ownesto Browser Test Apartment");
    assert.ok(source.property_id&&source.property&&source.content);
    const passport=(await throughGateway("Passport for Ownesto Browser Test Apartment","passport-read")).data.view;
    assert.equal(passport.property_id,source.source_property_id);
    assert.equal(passport.audience,"OWNER");
    assert.equal(passport.sections.ownership_verified,true);
    const authority=(await throughGateway("Registered property records","registered-records")).data;
    assert.ok(authority.items.some(item=>item.state==="VERIFIED"));
    for(const kind of ["Property events","Land parcels","Property assets","Units","Utility accounts","Meter readings","Utility bills","Observations","Preventive work"]){
      const records=(await throughGateway(kind,"registered-records")).data;
      assert.ok(Array.isArray(records.items));
      if(kind==="Property events")assert.ok(records.items.length>0);
    }
    await throughGateway("Back to passport","passport-read");
    for(const tab of ["Report offers","Shared access","Risk cases","Legal reviews"]){
      assert.deepEqual((await throughGateway(tab,"passport-read")).data.items,[]);
    }
    await button("Request or update review").click();
    await page.getByLabel("Note for reviewer").fill("Review the certificate for this rental.");
    await button("Attach document").click();
    const extraUpload=page.waitForResponse(r=>new URL(r.url()).pathname==="/api/ownesto/passport-upload");
    await page.getByLabel("Passport document").setInputFiles({
      name:"additional-review.pdf",mimeType:"application/pdf",
      buffer:Buffer.from("%PDF-1.7\n"+"Synthetic extra evidence ".repeat(120))
    });
    const extraReference=(await (await extraUpload).json()).data.media.media_id;
    const ready=button("Remove document 1");
    for(let i=0;i<30&&!await ready.isVisible();i++){
      const scan=button("Check document status");
      if(await scan.isVisible())await scan.click();
      await delay(500);
    }
    await wait(ready);
    await page.getByLabel(/Evidence references/).fill(certificateReference);
    await page.getByLabel(/I have checked the property/).check();
    const review=(await throughGateway("Confirm request legal review","passport-review")).data;
    assert.equal(review.property_id,source.source_property_id);
    assert.equal(review.state,"REQUESTED");
    assert.ok(review.evidence.includes(certificateReference)&&review.evidence.includes(extraReference));
    await wait(page.getByText("Review the certificate for this rental.",{exact:true}));
    await throughGateway("Shared access","passport-read");
    await button("Share passport").click();
    const grantee=process.env.OWNESTO_TEST_VISITOR;
    assert.ok(grantee);
    await page.getByLabel("Recipient account reference").fill(grantee);
    await page.getByLabel("Purpose of access").fill("Test buyer review");
    await page.getByLabel(/Access ends/).fill(new Date(Date.now()+4*86400000).toISOString().slice(0,16));
    await page.getByLabel(/I have checked the property/).check();
    const requested=page.waitForResponse(r=>new URL(r.url()).pathname==="/api/ownesto/passport-share");
    await button("Confirm share passport").click();
    const initial=await requested;
    let shared;
    if(initial.status()===403){
      assert.equal((await initial.json()).error.code,"STEP_UP_REQUIRED");
      if(Math.floor(Date.now()/30000)===enrollmentWindow)await delay(30500-Date.now()%30000);
      if(Date.now()%30000>26000)await delay(4300);
      await enterCode(authenticatorCode(secret.trim()));
      await wait(page.getByText(/Security confirmed. Check the details/));
      shared=(await throughGateway("Confirm share passport","passport-share")).data;
    }else{
      assert.equal(initial.status(),200);
      shared=(await initial.json()).data;
    }
    assert.equal(shared.grantee_id,grantee);
    assert.equal(shared.property_id,source.source_property_id);
    await button("End access").click();
    await page.getByLabel(/I have checked the property/).check();
    const ended=(await throughGateway("Confirm end access","passport-end")).data;
    assert.equal(ended.id,shared.id);
    assert.equal(ended.end_reason,"REVOKED");
    await wait(page.getByText(/Revoked · /i));
  }
  {
    const sites=(await throughGateway("Construction projects","project-places")).data.items;
    const site=sites.find(p=>p.name==="Ownesto Browser Test Apartment");
    assert.ok(site?.create&&site.decide);
    await button("Projects at Ownesto Browser Test Apartment").click();
    await button("New project").click();
    await page.getByLabel("Scope of work").fill("Rebuild the courtyard steps");
    await page.getByLabel("Contractor account").fill(process.env.OWNESTO_TEST_CONTRACTOR);
    await page.getByLabel("Independent inspector account").fill(process.env.OWNESTO_TEST_INSPECTOR);
    await page.getByLabel("Spending ceiling (NGN)").fill("41230.17");
    await page.getByLabel(/Authority ends/).fill(new Date(Date.now()+4*86400000).toISOString().slice(0,16));
    const check=page.getByLabel(/I have checked the project/);
    await check.check();
    const proposal=(await throughGateway("Propose project","project-propose")).data;
    assert.equal(proposal.property_id,site.source_property_id);
    assert.equal(proposal.budget_minor,4123017);
    assert.equal(proposal.state,"PENDING");
    assert.equal((await throughGateway("Refresh project","project-read")).data.digest,proposal.digest);
    await button("Review ceiling").click();
    await page.getByLabel("Decision reason").fill("Reviewed the site scope");
    await check.check();
    const approved=(await throughGateway("Approve ceiling","project-approve")).data;
    assert.equal(approved.id,proposal.id);
    assert.equal(approved.state,"APPROVED");
    await button("Project payments").click();
    const noPayables=page.waitForResponse(r=>new URL(r.url()).pathname==="/api/ownesto/project-payables");
    await button("View approved payables").click();
    const unpaid=await noPayables;
    assert.equal(unpaid.status(),409);
    assert.equal((await unpaid.json()).error.code,"PROJECT_CHARGE_CHANGED");
    assert.equal(await button("Prepare charge").count(),0);
    await button("Back to project").click();
    const noReceipt=page.waitForResponse(r=>new URL(r.url()).pathname==="/api/ownesto/project-handover");
    await button("Review handover").click();
    const missing=await noReceipt;
    assert.equal(missing.status(),409);
    assert.equal((await missing.json()).error.code,"SUPPLY_CHANGED");
    assert.equal(await button("Review acceptance").count(),0);
    await button("Back to projects").click();
    await page.getByLabel("Project authority reference").fill(proposal.id);
    assert.equal((await throughGateway("Open project","project-read")).data.digest,approved.digest);
    await button("Revoke authority").click();
    await page.getByLabel("Decision reason").fill("Project cancelled before procurement");
    await check.check();
    const revoked=(await throughGateway("Revoke authority","project-revoke")).data;
    assert.equal(revoked.id,proposal.id);
    assert.equal(revoked.state,"REVOKED");
  }
  {
    const sites=(await throughGateway("Orders and suppliers","supply-sites")).data.items;
    const site=sites.find(p=>p.name==="Ownesto Browser Test Apartment");
    assert.ok(site?.create&&site.approve);
    const orders=(await throughGateway("Supplies for Ownesto Browser Test Apartment","supply-ledger")).data;
    assert.deepEqual(orders.items,[]);
    const materials=(await throughGateway("Find suppliers","supply-catalogue")).data;
    assert.deepEqual(materials.items,[]);
    await button("Request by service reference").click();
    // This disposable reference is absent from the artisan service. Approval
    // must not be reported as a successful booking or trigger collection.
    await page.getByLabel("Service listing reference").fill(process.env.OWNESTO_TEST_CONTRACTOR);
    await page.getByLabel("Listing revision").fill("1");
    await page.getByLabel("Property type").fill("APARTMENT");
    await page.getByLabel("Service region").fill("LAGOS");
    await page.getByLabel("Work requested").fill("Inspect courtyard drainage");
    await page.getByLabel("Maximum spend (NGN)").fill("5210.80");
    await page.getByLabel(/Request deadline/).fill(new Date(Date.now()+4*86400000).toISOString().slice(0,16));
    const check=page.getByLabel(/I have checked the property and supplier/);
    await check.check();
    const proposal=(await throughGateway("Submit proposal","supply-create")).data;
    assert.equal(proposal.property_id,site.source_property_id);
    assert.equal(proposal.terms.amount_minor,521080);
    assert.equal(proposal.state,"PENDING");
    assert.equal((await throughGateway("Refresh order","supply-order")).data.digest,proposal.digest);
    await button("Authorise order").click();
    await check.check();
    const approved=(await throughGateway("Confirm authorise order","supply-review")).data;
    assert.equal(approved.id,proposal.id);
    assert.equal(approved.state,"AUTHORIZED");
    assert.equal(approved.provider,undefined);
    await button("Send and reconcile").click();
    await check.check();
    const result=page.waitForResponse(r=>new URL(r.url()).pathname==="/api/ownesto/supply-reconcile");
    await button("Confirm send and reconcile").click();
    const response=await result;
    assert.ok([404,409].includes(response.status()),"Missing supplier must be refused, received "+response.status());
    const reread=(await throughGateway("Refresh order","supply-order")).data;
    assert.equal(reread.state,"AUTHORIZED");
    assert.equal(reread.payment,undefined);
    assert.equal(reread.provider,undefined);
    await button("Back to supplies").click();
    await button("Requests for quotes").click();
    await button("New quote request").click();
    const date=days=>new Date(Date.now()+days*86400000).toISOString().slice(0,16);
    await page.getByLabel("Delivery region").fill("NG-LA");
    await page.getByLabel("Budget ceiling (NGN)").fill("24500.01");
    await page.getByLabel(/Bids close/).fill(date(3));
    await page.getByLabel("Supplier workspace references").fill(process.env.OWNESTO_TEST_CONTRACTOR);
    await page.getByLabel("Material type reference").fill(process.env.OWNESTO_TEST_INSPECTOR);
    await page.getByLabel("Specification",{exact:true}).fill("Cement for test courtyard");
    await page.getByLabel("Quantity",{exact:true}).fill("2");
    await page.getByRole("combobox",{name:"Measure",exact:true}).selectOption("BAG");
    await page.getByLabel(/Delivery due/).fill(date(6));
    const rfq=(await throughGateway("Save quote request","supply-tender-new")).data;
    assert.equal(rfq.grant.property_id,site.source_property_id);
    assert.equal(rfq.grant.budget_minor,2450001);
    assert.equal(rfq.state,"PROPOSED");
    assert.equal((await throughGateway("Refresh quote request","supply-tender-read")).data.grant.digest,rfq.grant.digest);
    await button("Approve publication").click();
    await page.getByLabel(/I authorise publication/).check();
    const publication=(await throughGateway("Confirm publication","supply-tender-approve")).data;
    assert.equal(publication.state,"APPROVED");
    assert.equal(publication.grant.id,rfq.grant.id);
    // A contractor account is not an eligible supplier workspace.
    const rejected=page.waitForResponse(r=>new URL(r.url()).pathname==="/api/ownesto/supply-tender-sync");
    await button("Send approved request").click();
    assert.equal((await rejected).status(),409);
    const latest=(await throughGateway("Refresh quote request","supply-tender-read")).data;
    assert.equal(latest.state,"APPROVED");
    assert.equal(latest.supplier,undefined);
  }
  const places=(await throughGateway("Customer inbox","customer-properties")).data;
  assert.ok(places.items.some(r=>r.name==="Ownesto Browser Test Apartment"&&r.property_id&&r.source_property_id));
  const conversations=(await throughGateway("Open Ownesto Browser Test Apartment","customer-conversations")).data;
  assert.deepEqual(conversations.items,[]);
  assert.deepEqual((await throughGateway("Customer reviews","customer-reviews")).data.items,[]);
  await wait(page.getByText("No customer reviews for this property."));
  await throughGateway("Listings", "owner-listings");
  await button("Create listing").click();
  await page.getByLabel("Listing title").fill("Ikeja garden apartment");
  await page.getByLabel("Description").fill("Two bedrooms near the garden entrance.");
  await throughGateway("Save listing draft", "owner-create-listing");
  await wait(heading("Ikeja garden apartment"));
  await page.getByLabel("Furnishing").selectOption("UNFURNISHED");
  await page.getByLabel("Minimum term in months").fill("12");
  await page.getByLabel("Listing title").fill("Ikeja garden flat");
  await throughGateway("Save details", "owner-edit-listing");
  await wait(heading("Ikeja garden flat"));
  assert.equal(await page.getByLabel("Minimum term in months").inputValue(), "12");
  await page.getByLabel("Base price in NGN").fill("150000.50");
  await throughGateway("Save base price", "listing-set-price");
  await wait(page.getByText(/NGN 150,000.5 per month/));
  await throughGateway("Availability","listing-availability");
  await page.getByLabel("Availability note").fill("Ready for viewings");
  const window = await throughGateway("Save availability","listing-window");
  assert.equal(window.data.note,"Ready for viewings");
  await wait(page.getByText("Availability recorded"));
  const confirmation = await throughGateway("Confirm saved availability","listing-confirm");
  assert.equal(confirmation.data.status,"DRAFT");
  await button("Customer cost").click();
  const costs = await throughGateway("Calculate customer cost","listing-cost");
  assert.equal(costs.data.cost.currency,"NGN");
  assert.equal(costs.data.cost.term_total_minor,15000050*12);
  await wait(page.getByText(/Due upfront/));
  await throughGateway("Preview listing", "listing-preview");
  await wait(page.getByText(/ready photos are required/));
  assert.equal(await button("Review publication").count(), 0);
  await button("Manage media").click();
  for (let index = 0; index < 5; index++) {
    const bytes = await page.evaluate((i) => {
      const canvas = document.createElement("canvas");
      canvas.width = 480; canvas.height = 360;
      const paint = canvas.getContext("2d");
      paint.fillStyle = ["#103f32", "#faf7ee", "#b58b49","#e7cb91","#192c25"][i];
      paint.fillRect(0, 0, canvas.width, canvas.height);
      paint.fillStyle = "#192c25";
      paint.fillRect(50, 80, 260, 145);
      return canvas.toDataURL("image/jpeg").split(",")[1];
    }, index);
    await page.getByLabel("Add a property photo").setInputFiles({
      name: "test-property-" + index + ".jpg", mimeType: "image/jpeg", buffer: Buffer.from(bytes, "base64"),
    });
    const check = button("Check photo status");
    await wait(check);
    for (let attempt = 0; attempt < 20 && !await page.getByLabel("Photo caption").isVisible(); attempt++) {
      await check.click();
      await delay(800);
    }
    const caption = "Test garden " + index;
    await page.getByLabel("Photo caption").fill(caption);
    await throughGateway("Attach photo to property", "photo-attach");
    await page.getByRole("checkbox", { name: new RegExp(caption) }).check();
  }
  await throughGateway("Save listing media", "listing-photos");
  await wait(button("Manage media"));
  const ready = await throughGateway("Preview listing", "listing-preview");
  assert.ok(ready.data.publishable, "Readiness failed for " + ready.data.problems.map(item => item.code).join(", "));
  await button("Review publication").click();
  await throughGateway("Publish listing", "listing-transition");
  await wait(page.getByText(/^Published · /));
  const intake = await fetch(capture + "/marketplace-inquiry", {method:"POST",body:confirmation.data.id});
  assert.equal(intake.status, 201, "Signed Marketplace intake failed");
  const slots = await throughGateway("Viewing slots","viewing-slots");
  assert.deepEqual(slots.data,[]);
  const slotStart = new Date(Date.now()+48*3600000);
  slotStart.setUTCMinutes(0,0,0);
  await page.getByLabel("Slot start").fill(slotStart.toISOString().slice(0,16));
  await page.getByLabel("Slot end").fill(new Date(+slotStart+3600000).toISOString().slice(0,16));
  await page.getByLabel("Capacity",{exact:true}).fill("2");
  const opened = await throughGateway("Open viewing slot","slot-create");
  assert.equal(opened.data.capacity,2);
  assert.equal(opened.data.listing_id,confirmation.data.id);
  await button("Cancel slot").click();
  await page.getByLabel("Cancellation reason").selectOption("OWNER_UNAVAILABLE");
  const cancelled = await throughGateway("Confirm slot cancellation","slot-cancel");
  assert.equal(cancelled.data.id,opened.data.id);
  assert.equal(cancelled.data.status,"CANCELLED");
  await wait(page.getByText("Slot and associated bookings cancelled."));
  const visitRequest=await fetch(capture+"/marketplace-visit",{method:"POST",body:confirmation.data.id});
  assert.equal(visitRequest.status,201,"Marketplace must be able to request a visit");
  const rentalIntake=await fetch(capture+"/marketplace-application",{method:"POST",body:confirmation.data.id});
  assert.equal(rentalIntake.status,201,"Marketplace application submission");
  await button("Pause").click();
  await throughGateway("Pause listing", "listing-transition");
  await wait(page.getByText(/^Paused · /));
  const history = await throughGateway("History","listing-versions");
  assert.ok(history.data.items.length>0);
  await wait(page.getByText(/^Price 1 · /));
  await button("Copy listing").click();
  const copy = await throughGateway("Create draft copy","listing-copy");
  assert.equal(copy.data.status,"DRAFT");
  assert.equal(copy.data.copy_of_listing_id, confirmation.data.id);
  await wait(page.getByText(/^Draft · /));
  const leads = await throughGateway("Enquiries", "inquiries");
  assert.equal(leads.data.items[0].listing_id, confirmation.data.id);
  await page.getByRole("button", {name:/Test Tenant/}).click();
  await throughGateway("Acknowledge enquiry", "inquiry-acknowledge");
  await wait(button("Mark as qualified"));
  await page.getByLabel("Priority").selectOption("HIGH");
  await page.getByLabel("Private note").fill("Called to discuss the lease term.");
  const noted = await throughGateway("Save follow-up", "inquiry-note");
  assert.equal(noted.data.priority, "HIGH");
  await wait(page.getByText("Called to discuss the lease term.", {exact:true}));
  await page.getByLabel("Term in months").fill("12");
  await page.getByLabel("Budget within range").selectOption("YES");
  const qualified = await throughGateway("Mark as qualified", "inquiry-qualify");
  assert.equal(qualified.data.status, "QUALIFIED");
  assert.equal(qualified.data.term_months, 12);
  await page.getByText("Close enquiry",{exact:true}).click();
  await page.getByLabel("Outcome").selectOption("CLOSED_LOST");
  await page.getByLabel("Reason").selectOption("NOT_INTERESTED");
  const closed = await throughGateway("Confirm closure", "inquiry-close");
  assert.equal(closed.data.status, "CLOSED_LOST");
  await wait(page.getByText(/^Closed · /));
  const visits=await throughGateway("Viewings","viewings");
  assert.equal(visits.data.items[0].listing_id,confirmation.data.id);
  await page.getByRole("button",{name:/Test Visitor/}).click();
  await wait(button("Approve viewing"));
  await page.getByLabel("Owner notes").fill("Meet at the main entrance.");
  const notedVisit=await throughGateway("Save viewing notes","viewing-notes");
  assert.equal(notedVisit.data.owner_notes,"Meet at the main entrance.");
  await page.getByText("Assign a host",{exact:true}).click();
  const host=await throughGateway("Save host","viewing-representative");
  assert.equal(host.data.host_type,"OWNER");
  const approvedVisit=await throughGateway("Approve viewing","viewing-approve");
  assert.equal(approvedVisit.data.status,"CONFIRMED");
  assert.ok(!("access_code" in approvedVisit.data));
  const visitor=await fetch(capture+"/marketplace-arrival",{method:"POST",body:approvedVisit.data.id});
  assert.equal(visitor.status,200);
  await page.getByLabel("Visitor access code").fill(await visitor.text());
  const arrival=await throughGateway("Check in visitor","viewing-check-in");
  assert.equal(arrival.data.status,"CHECKED_IN");
  await page.getByLabel("Rating out of five").fill("5");
  await page.getByLabel("Visit feedback").fill("Tour completed.");
  const visitOutcome=await throughGateway("Complete viewing","viewing-outcome");
  assert.equal(visitOutcome.data.status,"COMPLETED");
  assert.ok(visitOutcome.data.attendance.length>=2);
  const attachLeaseFile=async(label,number)=>{
    const picker=page.getByLabel(label,{exact:true});
    const area=picker.locator("../..");
    await picker.setInputFiles({name:"test-lease-"+number+".pdf",mimeType:"application/pdf",
      buffer:Buffer.from("%PDF-1.7\n"+("Synthetic lease evidence "+number).repeat(100))});
    for(let i=0;i<30;i++){
      if(await area.getByText(/^Document · Ready/).isVisible())return;
      const check=area.getByRole("button",{name:"Check document status"});
      if(await check.isVisible())await check.click();
      await delay(700);
    }
    throw new Error("Agreement document scan did not confirm readiness");
  };
  {
  const record=await fetch(capture+"/marketplace-conversation",{method:"POST",body:visitOutcome.data.id});
  assert.equal(record.status,201,"Marketplace conversation and review");
  await throughGateway("Customer inbox","customer-properties");
  const inbox=(await throughGateway("Open Ownesto Browser Test Apartment","customer-conversations")).data;
  assert.equal(inbox.items[0].record_id,visitOutcome.data.id);
  const startedThread=(await throughGateway("Read conversation","customer-thread")).data;
  assert.equal(startedThread.messages[0].body,"Could you confirm the floor plan?");
  assert.equal((await throughGateway("Mark read through this page","customer-change")).data.conversation.unread,0);
  await page.getByLabel("Email or phone to share").fill("test@example.test");
  await page.getByLabel(/Allow this customer/).check();
  const shared=(await throughGateway("Share contact","customer-change")).data.conversation;
  assert.equal(shared.i_shared_contact,true);
  assert.equal(shared.their_contact,null);
  await page.getByLabel(/Stop future sharing/).check();
  assert.equal((await throughGateway("Withdraw contact","customer-change")).data.conversation.i_shared_contact,false);
  await page.getByLabel("Message",{exact:true}).fill("Here is the floor plan.");
  await button("Attach PDF or image").click();
  await attachLeaseFile("Attachment 1",0);
  const reply=(await throughGateway("Send message","customer-change")).data;
  assert.equal(reply.messages[0].files,1);
  assert.equal(reply.messages[0].mine,true);
  await throughGateway("Check attachment 1","customer-download");
  await wait(page.getByRole("link",{name:/Open temporary link/}));
  await page.getByLabel(/Local time within/).fill(new Date(Date.now()+2*86400000).toISOString().slice(0,16));
  await page.getByLabel("Topic",{exact:true}).fill("Floor plan discussion");
  assert.equal((await throughGateway("Request call","customer-change")).data.calls[0].state,"ASKED");
  await button("Cancel call").click();
  assert.equal((await throughGateway("Confirm · Cancel","customer-change")).data.calls[0].state,"CANCELLED");
  await button("Back to conversations").click();
  const reviewList=(await throughGateway("Customer reviews","customer-reviews")).data;
  assert.equal(reviewList.items[0].record_id,visitOutcome.data.id);
  await button("Reply publicly").click();
  await page.getByLabel("Public response").fill("Thank you for visiting.");
  await page.getByLabel("Publish my response").check();
  assert.equal((await throughGateway("Post public reply","customer-answer")).data.response,"Thank you for visiting.");
  await wait(page.getByText(/Thank you for visiting/));
  }
  const rentals=await throughGateway("Applications","applications");
  assert.equal(rentals.data.items[0].listing_id,confirmation.data.id);
  await page.getByRole("button",{name:/Test Applicant/}).click();
  const review=await throughGateway("Start review","application-review");
  assert.equal(review.data.status,"UNDER_REVIEW");
  await page.getByLabel("Your decision").selectOption("APPROVED");
  await page.getByLabel(/I reviewed this application/).check();
  const decision=await throughGateway("Record decision","application-decision");
  assert.equal(decision.data.status,"APPROVED");
  await page.getByLabel("Lease start").fill(new Date(Date.now()+7*86400000).toISOString().slice(0,10));
  const offer=await throughGateway("Draft rental offer","application-offer");
  assert.equal(offer.data.status,"DRAFT");
  assert.equal(offer.data.cost.currency,"NGN");
  await page.getByText("Edit offer",{exact:true}).click();
  await page.getByLabel("Offer validity in days").fill("10");
  const revised=await throughGateway("Save and reprice","offer-edit");
  assert.equal(revised.data.id,offer.data.id);
  assert.ok(revised.data.version>offer.data.version);
  await page.getByLabel(/I confirm these terms/).check();
  const sent=await throughGateway("Send rental offer","offer-send");
  assert.equal(sent.data.status,"SENT");
  const acceptedRental=await fetch(capture+"/marketplace-accept",{method:"POST",body:sent.data.id});
  assert.equal(acceptedRental.status,200,"Only the delegated applicant accepts the offer");
  const checkedOffer=await throughGateway("Check offer status","offer");
  assert.equal(checkedOffer.data.status,"ACCEPTED");
  const leases=await throughGateway("Agreements","agreements");
  assert.equal(leases.data.items[0].offer_id,sent.data.id);
  const leaseId=leases.data.items[0].id;
  await page.getByRole("button",{name:/Test Applicant/}).click();
  await wait(button("Save agreement version"));
  await page.getByLabel("Agreement template",{exact:false}).selectOption({label:"Test lease for browser journey only · v1"});
  await page.getByLabel("Rent collection").selectOption("OFF_PLATFORM");
  await page.getByLabel("Deposit handling").selectOption("NONE");
  await page.getByLabel("Deposit amount").fill("0");
  await page.getByLabel("Start date").fill(new Date(Date.now()-86400000).toISOString().slice(0,10));
  await attachLeaseFile("Completed agreement",1);
  const version=await throughGateway("Save agreement version","agreement-edit");
  assert.ok(version.data.current_version.document_media_id);
  const revisions=await throughGateway("Version history","agreement-versions");
  assert.ok(revisions.data.length>=2);
  await page.getByLabel(/I reviewed the saved version/).check();
  await throughGateway("Share for review","agreement-submit-review");
  const reopened=await throughGateway("Return to draft","agreement-reopen");
  assert.equal(reopened.data.status,"DRAFT");
  await page.getByLabel(/I reviewed the saved version/).check();
  await throughGateway("Share for review","agreement-submit-review");
  await page.getByLabel("Signing method").selectOption("OFFLINE");
  await page.getByLabel(/I confirm the parties/).check();
  const signingLease=await throughGateway("Request signatures","agreement-send-for-signature");
  assert.equal(signingLease.data.status,"SIGNING");
  for(const [i,p] of signingLease.data.participants.entries()){
    if(!p.sign_required)continue;
    await attachLeaseFile("Signed page for "+p.display_name,i+2);
    await page.getByLabel("Signed on · "+p.display_name).fill(new Date(Date.now()-60000).toISOString().slice(0,16));
    await page.getByLabel("I have checked the signed page for "+p.display_name+".").check();
    await throughGateway("Record signature for "+p.display_name,"agreement-signatures");
  }
  assert.equal(await button("Activate agreement").count(),0);
  const tenantProof=await fetch(capture+"/marketplace-confirm-signature",{method:"POST",body:leaseId});
  assert.equal(tenantProof.status,200,"Independent applicant confirmation");
  const fullySigned=await throughGateway("Refresh agreement","agreement");
  assert.equal(fullySigned.data.status,"FULLY_SIGNED");
  await page.getByLabel(/I reviewed all signatures/).check();
  const effective=await throughGateway("Activate agreement","agreement-activate");
  assert.equal(effective.data.status,"EFFECTIVE");
  assert.ok(effective.data.tenancy_id);
  await button("All agreements").click();
  await button("New direct agreement").click();
  await page.locator("select").filter({has:page.locator('option[value="'+effective.data.property_id+'"]')}).selectOption(effective.data.property_id);
  await page.getByLabel("Tenant name").fill("Test direct tenant");
  await page.getByLabel("Start date").fill("2035-01-01");
  await page.getByLabel("Term in months").fill("12");
  await page.getByLabel("Rent per cycle").fill("120000");
  await page.getByLabel("Due day").fill("1");
  await page.getByLabel("Rent collection").selectOption("OFF_PLATFORM");
  await page.getByLabel("Deposit handling").selectOption("NONE");
  const direct=await throughGateway("Create agreement draft","agreement-create");
  assert.equal(direct.data.status,"DRAFT");
  await page.getByText("Manage signers",{exact:true}).click();
  await button("Add a party").click();
  await page.getByLabel("Full name").last().fill("Test witness");
  await page.getByLabel(/Replace the participant list/).check();
  const parties=await throughGateway("Save parties","agreement-invite-signers");
  assert.equal(parties.data.participants.length,3);
  await page.getByText("Cancel agreement",{exact:true}).click();
  await page.locator('select[name="reason"]').selectOption("ISSUED_IN_ERROR");
  await page.getByLabel(/Cancel this agreement and stop/).check();
  const cancelledLease=await throughGateway("Confirm cancellation","agreement-cancel");
  assert.equal(cancelledLease.data.status,"CANCELLED");
  await throughGateway("Tenancies", "owner-tenancies");
  {
  const byPrefix=async(pattern,action)=>{
    const [res]=await Promise.all([
      page.waitForResponse(r=>new URL(r.url()).pathname==="/api/ownesto/"+action),
      page.getByRole("button",{name:pattern}).first().click(),
    ]);
    assert.equal(res.status(),200,action);
    return (await res.json()).data;
  };
  const lease=await byPrefix(/^Open tenancy/,"owner-tenancy");
  assert.equal(lease.id,effective.data.tenancy_id);
  await page.getByLabel("The tenant has taken possession.").check();
  const activeLease=(await throughGateway("Record move-in","lease-move-in")).data;
  assert.equal(activeLease.status,"ACTIVE");
  {
    const ask=await fetch(capture+"/marketplace-works",{method:"POST",body:activeLease.id});
    assert.equal(ask.status,201,"Tenant works request");
    await throughGateway("Customer inbox","customer-properties");
    {
      const current=(await throughGateway("Customer records for Ownesto Browser Test Apartment","holder-passes")).data;
      assert.equal(current.write,true);
      assert.deepEqual(current.items,[]);
      const choose=(name,value)=>page.getByRole("combobox",{name,exact:true}).selectOption(value);
      const field=name=>page.getByLabel(name,{exact:true});
      const commit=async(label,action)=>{
        await page.getByLabel(/I confirm this action for Ownesto Browser Test Apartment/).check();
        return (await throughGateway("Confirm "+label,action)).data;
      };
      const record=async()=>{
        await choose("Customer record","tenancy");
        await field("Record reference").fill(activeLease.id);
      };
      await button("Issue access pass").click();
      await record();
      await choose("Purpose","MOVE_IN");
      await choose("Entry method","KEY");
      await field("Access starts").fill(new Date(Date.now()+4*3600000).toISOString().slice(0,16));
      await field("Access ends").fill(new Date(Date.now()+8*3600000).toISOString().slice(0,16));
      const created=await commit("issue access pass","holder-issue");
      assert.equal(created.record_id,activeLease.id);
      assert.ok(!created.has_code);
      const checked=(await throughGateway("Refresh records","holder-pass")).data.items[0];
      assert.equal(checked.id,created.id);
      await button("Update pass").click();
      await choose("Action","HANDED_OVER");
      await field("Reason or note").fill("Test only. Key receipt.");
      const handed=await commit("update pass","holder-step");
      assert.equal(handed.version,created.version+1);
      await button("Update pass").click();
      await choose("Action","RETURNED");
      await field("Reason or note").fill("Test only. Key returned.");
      assert.equal((await commit("update pass","holder-step")).state,"ENDED");
      assert.deepEqual((await throughGateway("Financing","holder-financing")).data.items,[]);
      assert.deepEqual((await throughGateway("Remedies","holder-remedies")).data.items,[]);
      assert.deepEqual((await throughGateway("Shared files","holder-files")).data.items,[]);
      await button("Share document").click();
      await record();
      await choose("Category","INSPECTION");
      await field("Document title").fill("Synthetic move-in inspection");
      await field("Access expires (local time)").fill(new Date(Date.now()+10*86400000).toISOString().slice(0,16));
      await field("Customer document").setInputFiles({name:"move-in-inspection.pdf",mimeType:"application/pdf",
       buffer:Buffer.from("%PDF-1.7\n"+"Synthetic key inspection ".repeat(120))});
      for(let i=0;i<30&&!await page.getByText(/Scan Clean/).isVisible();i++){
       const scan=button("Check document status");
       if(await scan.isVisible())await scan.click();
       await delay(500);
      }
      await wait(page.getByText(/Scan Clean/));
      const shared=await commit("share document","holder-share");
      assert.equal(shared.deal.record_id,activeLease.id);
      await button("Withdraw access").click();
      const revoked=await commit("withdraw access","holder-withdraw");
      assert.equal(revoked.id,shared.id);
      assert.ok(revoked.withdrawn_at);
      await throughGateway("Change property","customer-properties");
    }
    const requests=(await throughGateway("Tenant works requests","tenant-works")).data;
    assert.equal(requests.items[0].tenancy_id,activeLease.id);
    await button("Grant permission").click();
    await page.getByLabel("Expiry date",{exact:true}).fill(new Date(Date.now()+14*86400000).toISOString().slice(0,10));
    await page.getByLabel("Conditions (optional)").fill("Use removable fittings only.");
    await page.getByLabel(/Confirm · Grant permission/).check();
    const granted=(await throughGateway("Record works decision","tenant-works-answer")).data;
    assert.equal(granted.state,"GRANTED");
    await button("Revoke permission").click();
    await page.getByLabel("Reason for decision").fill("Revised building safety assessment.");
    await page.getByLabel(/Confirm · Revoke permission/).check();
    const revoked=(await throughGateway("Record works decision","tenant-works-answer")).data;
    assert.equal(revoked.state,"REVOKED");
    await wait(page.getByText(/^Revoked · /));
    await throughGateway("Tenancies","owner-tenancies");
    assert.equal((await byPrefix(/^Open tenancy/,"owner-tenancy")).id,lease.id);
  }
  await throughGateway("Access inventory","lease-keys");
  await page.getByLabel("Item label").fill("Garden entrance");
  await page.getByLabel("Quantity issued").fill("2");
  const issued=(await throughGateway("Record handover","lease-issue-key")).data;
  assert.equal(issued.quantity,2);
  await page.getByText("Record return",{exact:true}).click();
  await page.getByLabel("Number returned").fill("2");
  await page.getByLabel(/Close this handover/).check();
  const returned=(await throughGateway("Save return","lease-return-key")).data;
  assert.equal(returned.id,issued.id);
  await wait(page.getByText(/^Returned 2 of 2/));
  const inspection=async(label,number)=>{
    await throughGateway(label,"lease-checklist");
    await page.getByLabel("Room or area").fill("Kitchen");
    await page.getByLabel("Inspected item").fill("Hob");
    await page.locator('select[name="condition"]').selectOption("GOOD");
    await attachLeaseFile("Condition evidence",number);
    const sheet=await throughGateway("Save inspection item","lease-condition-items");
    assert.equal(sheet.data.items[0].media_ids.length,1);
    await page.getByLabel("I confirm the recorded condition.").check();
    const checked=await throughGateway("Submit inspection","lease-condition-submit");
    assert.equal(checked.data.status,"SUBMITTED");
    await wait(page.getByText("Waiting for the tenant to review this record."));
  };
  await inspection("Arrival inspection",4);
  const templateRead=page.waitForResponse(r=>new URL(r.url()).pathname==="/api/ownesto/lease-templates");
  const notices=await throughGateway("Notices","lease-notices");
  assert.equal((await templateRead).status(),200);
  assert.equal(notices.data.length,0);
  await page.getByLabel("Notice summary").fill("Test notice for inspection access only");
  await page.getByLabel("Delivery channel").selectOption("HAND_DELIVERY");
  const draftNotice=await throughGateway("Save notice draft","lease-draft");
  assert.equal(draftNotice.data.status,"DRAFT");
  await page.getByLabel(/I reviewed this notice/).check();
  const issuedNotice=await throughGateway("Issue notice","lease-issue");
  assert.equal(issuedNotice.data.status,"ISSUED");
  assert.ok(issuedNotice.data.effective_date);
  await page.getByLabel("Delivery reference").fill("TEST-RECEIPT-01");
  await page.getByLabel("This notice reached the tenant.").check();
  const deliveredNotice=await throughGateway("Record delivery","lease-delivery");
  assert.equal(deliveredNotice.data.status,"DELIVERED");
  await wait(page.getByText(/^Delivered · .*TEST-RECEIPT-01/));
  assert.equal(lease.rent_collection,"OFF_PLATFORM");
  await wait(page.getByText("No rent obligations on this page."));
  await throughGateway("Renewals","lease-renewals");
  await page.getByLabel(/New cycle rent/).fill(String(lease.rent_minor/100));
  await page.getByLabel("Renewal months").fill("12");
  await page.getByLabel("Share these terms with the tenant.").check();
  const proposal=await throughGateway("Propose renewal","lease-renewal");
  assert.equal(proposal.data.status,"PROPOSED");
  await page.getByLabel("Renewal decision").selectOption("WITHDRAW");
  await page.getByLabel(/I have reviewed the latest terms/).check();
  const withdrawn=await throughGateway("Confirm renewal decision","lease-response");
  assert.equal(withdrawn.data.status,"WITHDRAWN");
  await wait(button("Propose renewal"));
  await button("Move-out").click();
  await page.getByLabel("Agreed move-out date").fill(lease.end_date);
  await page.getByLabel(/The parties have agreed/).check();
  const started=await throughGateway("Start move-out","lease-move-out");
  assert.equal(started.data.status,"OPEN");
  await wait(button("Schedule inspection"));
  await page.getByLabel("Appointment in your local time").fill(lease.end_date+"T09:00");
  await throughGateway("Schedule inspection","lease-move-out");
  await inspection("Departure inspection",5);
  await throughGateway("Move-out","lease-departure");
  await page.getByLabel(/I completed and submitted/).check();
  await throughGateway("Finish inspection","lease-move-out");
  await wait(page.locator("p").filter({hasText:/^Inspected ·/}));
  await page.getByLabel(/All access items/).check();
  await throughGateway("Confirm access returns","lease-move-out");
  await page.getByLabel("Property availability").selectOption("no");
  await page.getByLabel(/End the tenancy with/).check();
  const closedMoveOut=await throughGateway("Complete move-out","lease-move-out");
  assert.equal(closedMoveOut.data.status,"COMPLETED");
  assert.equal(closedMoveOut.data.return_to_market,false);
  await wait(page.getByText(/Kept off market/));
  await throughGateway("Agreements","agreements");
  await button("New direct agreement").click();
  await page.locator("select").filter({has:page.locator('option[value="'+effective.data.property_id+'"]')}).selectOption(effective.data.property_id);
  await page.getByLabel("Tenant name").fill("Test ledger tenant");
  await page.getByLabel("Agreement template",{exact:false}).selectOption({label:"Test lease for browser journey only · v1"});
  // RunRentObligations opens rent seven days in advance, using the
  // property timezone. Exercise SCHEDULED outside that worker window.
  const scheduledStart=new Date(Date.now()+14*86400000).toISOString().slice(0,10);
  await page.getByLabel("Start date").fill(scheduledStart);
  await page.getByLabel("Term in months").fill("12");
  await page.getByLabel("Rent per cycle").fill("120000");
  await page.getByLabel("Due day").fill("1");
  await page.getByLabel("Rent collection").selectOption("PLATFORM");
  await page.getByLabel("Deposit handling").selectOption("PLATFORM");
  await page.getByLabel("Deposit amount").fill("45000");
  await attachLeaseFile("Completed agreement",6);
  await throughGateway("Create agreement draft","agreement-create");
  await page.getByLabel(/I reviewed the saved version/).check();
  await throughGateway("Share for review","agreement-submit-review");
  await page.getByLabel("Signing method").selectOption("OFFLINE");
  await page.getByLabel(/I confirm the parties/).check();
  const signingLedger=await throughGateway("Request signatures","agreement-send-for-signature");
  for(const [i,p] of signingLedger.data.participants.entries()){
    if(!p.sign_required)continue;
    await attachLeaseFile("Signed page for "+p.display_name,i+7);
    await page.getByLabel("Signed on · "+p.display_name).fill(new Date(Date.now()-60000).toISOString().slice(0,16));
    await page.getByLabel("I have checked the signed page for "+p.display_name+".").check();
    await throughGateway("Record signature for "+p.display_name,"agreement-signatures");
  }
  await page.getByLabel(/I reviewed all signatures/).check();
  const agreementLedger=await throughGateway("Activate agreement","agreement-activate");
  await throughGateway("Tenancies","owner-tenancies");
  const accountLease=await byPrefix(/^Open tenancy Test ledger tenant/,"owner-tenancy");
  assert.equal(accountLease.id,agreementLedger.data.tenancy_id);
  const law=await throughGateway("Property policy","lease-policy");
  assert.equal(law.data.country,"NG");
  assert.equal(typeof law.data.approved,"boolean");
  assert.ok(law.data.rules.deposit_response_days>0);
  const holding=await throughGateway("Deposit","lease-deposit");
  assert.equal(holding.data.status,"REQUIRED");
  assert.equal(holding.data.amount_minor,4500000);
  assert.equal(await button("Propose settlement").count(),0);
  const due=await byPrefix(/^Payment history/,"lease-history");
  assert.equal(due.tenancy_id,accountLease.id);
  assert.equal(due.due_date,scheduledStart);
  assert.equal(due.status,"SCHEDULED");
  await page.getByText("Review an obligation decision",{exact:true}).click();
  await page.locator('select[name="action"]').selectOption("WAIVE");
  await page.locator('details[open] select[name="reason"]').selectOption("AGREED_CONCESSION");
  await page.getByLabel(/Apply this decision/).check();
  const waived=await throughGateway("Record decision","lease-decision");
  assert.equal(waived.data.status,"WAIVED");
  await page.locator('select[name="action"]').waitFor({state:"detached"});
  await page.getByText("Cancel before move-in",{exact:true}).click();
  await page.locator('details[open] select[name="reason"]').selectOption("TERMS_CHANGED");
  await page.getByLabel(/End this tenancy before possession/).check();
  const noMove=await throughGateway("Cancel tenancy","lease-cancel");
  assert.equal(noMove.data.status,"ENDED");
  }
  await button("All tools").click();
  {
    const tools=page.getByRole("dialog",{name:"All tools"}).getByRole("searchbox");
    await tools.fill("Property claims");
    const [claims]=await Promise.all([
      page.waitForResponse(r=>new URL(r.url()).pathname==="/api/ownesto/claim-list"),tools.press("Enter")
    ]);
    assert.equal(claims.status(),200);
    assert.deepEqual((await claims.json()).data,[]);
    const available=await throughGateway("Shared purchases","claim-candidates");
    assert.deepEqual(available.data.items,[]);
    const soldClaims=await throughGateway("Sold properties","claim-sold");
    assert.deepEqual(soldClaims.data,[]);
  }
  await throughGateway("Short lets", "owner-stays");
  await throughGateway("Maintenance", "owner-maintenance");
  await button("Report a maintenance need").click();
  await page.getByLabel("Issue title").fill("Kitchen water leak");
  await page.getByLabel("Describe the issue").fill("Water is collecting beneath the sink.");
  await throughGateway("Create maintenance request", "owner-create-maintenance");
  await wait(heading("Kitchen water leak"));
  await button("Assess request").click();
  await page.getByLabel("Responsible party").selectOption("OWNER");
  await page.getByLabel("Budget (NGN)").fill("15000");
  const assessed=(await throughGateway("Save assessment","repair-triage")).data;
  assert.equal(assessed.status,"TRIAGED");
  const reviewRepair=()=>page.getByRole("checkbox",{name:/I reviewed this action/}).check();
  await button("Choose providers").click();
  await reviewRepair();
  await throughGateway("Open quoting","repair-request-quotes");
  await button("Add a quote").click();
  await page.getByLabel("Provider name").fill("Test plumbing service");
  await page.getByLabel("Work included").fill("Replace the kitchen seal");
  await page.getByLabel("Warranty days").fill("30");
  const repairAmount=()=>page.getByLabel("Amount (NGN)",{exact:true});
  await repairAmount().fill("10500");
  await attachLeaseFile("Supporting document",20);
  await throughGateway("Record quote","repair-quotes");
  await button("Review quote").click();
  await reviewRepair();
  const assigned=(await throughGateway("Confirm quote decision","repair-approve")).data;
  assert.equal(assigned.job.payment_collection,"OFF_PLATFORM");
  assert.equal(assigned.job.paid_minor,0);
  await button("Change scope").click();
  await page.getByLabel("Reason for additional work").fill("Replace cracked fitting");
  await repairAmount().fill("1000");
  await reviewRepair();
  await throughGateway("Add extra work","repair-change-orders");
  const orders=(await throughGateway("Change orders","repair-changes")).data;
  assert.equal(orders[0].amount_minor,100000);
  await button("Record progress").click();
  await page.getByLabel("Work update").selectOption("INVOICE");
  await repairAmount().fill("11500");
  await throughGateway("Save job update","repair-job-events");
  await button("Record progress").click();
  await page.getByLabel("Work update").selectOption("COMPLETION_SUBMITTED");
  const photoBytes=await page.evaluate(()=>{
    const canvas=document.createElement("canvas");
    canvas.width=480;canvas.height=320;canvas.getContext("2d").fillRect(20,30,165,161);
    return canvas.toDataURL("image/jpeg").split(",")[1];
  });
  const imageField=page.getByLabel("Completion photo");
  await imageField.setInputFiles({name:"test-completion.jpg",mimeType:"image/jpeg",buffer:Buffer.from(photoBytes,"base64")});
  for(let n=0;n<30 && !await button("Save job update").isEnabled();n++){
    const check=button("Check document status");
    if(await check.isVisible())await check.click();
    await delay(700);
  }
  await throughGateway("Save job update","repair-job-events");
  await button("Review work").click();
  await page.getByLabel("Work decision").selectOption("ACCEPT");
  await reviewRepair();
  const acceptedWork=(await throughGateway("Confirm work review","repair-completion")).data;
  assert.equal(acceptedWork.job.paid_minor,0);
  assert.equal(acceptedWork.warranty.status,"ACTIVE");
  await button("Document payment").click();
  await repairAmount().fill("11500");
  await attachLeaseFile("Supporting document",21);
  await reviewRepair();
  const attested=(await throughGateway("Record external payment","repair-offline-payment")).data;
  assert.equal(attested.job.payment_status,"OWNER_ATTESTED");
  await button("Claim warranty").click();
  await page.getByLabel("Describe the defect").fill("Test seal leaked again");
  await attachLeaseFile("Supporting document",22);
  await reviewRepair();
  const followup=(await throughGateway("Request warranty work","repair-warranty-claim")).data;
  assert.equal(followup.warranty_of_request_id,assessed.id);
  await button("Review cancellation").click();
  await page.getByLabel("Cancellation reason code").fill("DUPLICATE_REPORT");
  await reviewRepair();
  const cancelledWork=(await throughGateway("Cancel request","repair-cancel")).data;
  assert.equal(cancelledWork.status,"CANCELLED");
  {
    await throughGateway("Listings","owner-listings");
    await button("Create listing").click();
    await page.getByLabel("Transaction type").selectOption("SHORT_LET");
    await page.getByLabel("Listing title").fill("Garden guest flat");
    await page.getByLabel("Description").fill("Two bedrooms near the garden entrance for a short stay.");
    const host=(await throughGateway("Save listing draft","owner-create-listing")).data;
    await wait(heading("Garden guest flat"));
    await page.getByLabel("Maximum guests").fill("2");
    await page.getByLabel("Minimum nights").fill("1");
    await page.getByLabel("Check-in time").fill("00:00");
    await page.getByLabel("Check-out time").fill("11:00");
    await throughGateway("Save details","owner-edit-listing");
    await page.getByLabel("Base price in NGN").fill("50000");
    await page.getByLabel("Rate period").selectOption("NIGHT");
    await page.getByLabel("Payment cycle").selectOption("PER_STAY");
    await throughGateway("Save base price","listing-set-price");
    await wait(page.getByText(/per night/));
    await throughGateway("Stay rules","host-settings");
    await page.getByLabel("Guest limit").fill("2");
    await page.getByLabel("Arrival time").fill("00:00");
    await page.getByLabel("Departure time").fill("11:00");
    await page.getByLabel("Stay collection").selectOption("OFF_PLATFORM");
    await page.getByLabel("Cancellation policy").selectOption("FLEXIBLE");
    await page.getByLabel("Require verified primary guest").uncheck();
    await page.getByRole("checkbox",{name:/I reviewed the stay limits/}).check();
    const settings=(await throughGateway("Save stay rules","host-settings-save")).data;
    assert.equal(settings.settings.max_guests,2);
    await throughGateway("Nightly rates","host-rates");
    const day=n=>new Date(Date.now()+n*86400000).toISOString().slice(0,10);
    await button("Add date rate").click();
    await page.getByLabel("Rate starts").fill(day(15));
    await page.getByLabel("Last rate night").fill(day(17));
    await page.getByLabel("Nightly price (NGN)").fill("55000");
    await page.getByRole("checkbox",{name:/Replace all date rates/}).check();
    const rates=(await throughGateway("Replace date rates","host-rates-save")).data;
    assert.equal(rates[0].nightly_rate_minor,5500000);
    await throughGateway("Stay calendar","host-calendar");
    await page.getByLabel("First night",{exact:true}).fill(day(12));
    await page.getByLabel("Last night included").fill(day(13));
    await page.getByRole("checkbox",{name:/Apply to every selected night/}).check();
    const blocked=(await throughGateway("Update inventory","host-calendar-save")).data;
    assert.ok(blocked.some(v=>v.status==="BLOCKED"));
    await throughGateway("Availability","listing-availability");
    await page.getByLabel("Availability note").fill("Ready for stays");
    await throughGateway("Save availability","listing-window");
    await wait(page.getByText("Availability recorded"));
    await throughGateway("Confirm saved availability","listing-confirm");
    await button("Manage media").click();
    for(let i=0;i<5;i++)await page.getByRole("checkbox",{name:new RegExp("Test garden "+i)}).check();
    await throughGateway("Save listing media","listing-photos");
    await wait(button("Manage media"));
    const readiness=await throughGateway("Preview listing","listing-preview");
    assert.ok(readiness.data.publishable,"Stay readiness failed for "+readiness.data.problems.map(v=>v.code).join(", "));
    await button("Review publication").click();
    await throughGateway("Publish listing","listing-transition");
    assert.equal((await fetch(capture+"/marketplace-stay",{method:"POST",body:host.id})).status,201);
    await throughGateway("Short lets","owner-stays");
    await throughGateway("Open reservation","owner-stay");
    const actStay=async label=>{
      await button(label).click();
      await page.getByRole("checkbox",{name:/I reviewed this action for the selected reservation/}).check();
      return (await throughGateway("Confirm stay decision","stay-status")).data;
    };
    assert.equal((await actStay("Approve")).status,"CONFIRMED");
    assert.equal((await actStay("Check in")).status,"CHECKED_IN");
    await throughGateway("Extensions","stay-extensions");
    await button("Offer a later checkout").click();
    await page.getByLabel("Proposed checkout").fill(day(5));
    const reviewStay=()=>page.getByRole("checkbox",{name:/I reviewed this action for the selected reservation/}).check();
    await reviewStay();
    assert.equal((await throughGateway("Propose extension","stay-extend")).data.awaiting,"GUEST");
    await wait(page.getByText(/Waiting for Guest/));
    assert.equal((await actStay("Check out")).status,"CHECKED_OUT");
    const cleaning=(await throughGateway("Turnover","stay-jobs")).data;
    const cleaningJob=cleaning.find(v=>v.job_type==="CLEANING");
    assert.ok(cleaningJob);
    await page.getByRole("article").filter({hasText:/Cleaning · Scheduled/}).getByRole("button",{name:"Update task",exact:true}).click();
    await page.getByLabel("Task status").selectOption("IN_PROGRESS");
    await reviewStay();
    const changedJob=(await throughGateway("Save job","stay-progress")).data;
    assert.equal(changedJob.id,cleaningJob.id);
    assert.equal(changedJob.status,"IN_PROGRESS");
    await button("Add turnover job").click();
    await page.getByRole("combobox",{name:"Task",exact:true}).selectOption("RESTOCK");
    await page.getByLabel("Scheduled time (device time)").fill(day(1)+"T12:00");
    await reviewStay();
    assert.equal((await throughGateway("Schedule job","stay-schedule")).data.job_type,"RESTOCK");
    await throughGateway("Damage claims","stay-claims");
    await button("Report damage").click();
    await page.getByLabel("Damage item 1").fill("Test broken door handle");
    await page.getByLabel("Claim amount (NGN)").fill("500");
    const evidenceBytes=await page.evaluate(()=>{
      const canvas=document.createElement("canvas");
      canvas.width=400;canvas.height=300;canvas.getContext("2d").fillRect(41,32,89,73);
      return canvas.toDataURL("image/jpeg").split(",")[1];
    });
    await page.getByLabel("Damage photo").setInputFiles({name:"test-handle.jpg",mimeType:"image/jpeg",buffer:Buffer.from(evidenceBytes,"base64")});
    await reviewStay();
    for(let i=0;i<30&&!await button("Send damage claim").isEnabled();i++){
      if(await button("Check document status").isVisible())await button("Check document status").click();
      await delay(700);
    }
    const claim=(await throughGateway("Send damage claim","stay-damage")).data;
    assert.equal(claim.claimed_minor,50000);
    await button("Withdraw claim").click();
    await reviewStay();
    assert.equal((await throughGateway("Confirm claim update","stay-settle")).data.status,"WITHDRAWN");
  }
  await throughGateway("Reports", "owner-reports");
  const now = new Date();
  const reportEnd = now.toISOString().slice(0, 10);
  const reportStart = new Date(now.getTime() - 7 * 86400000).toISOString().slice(0, 10);
  await page.getByLabel("From", { exact: true }).fill(reportStart);
  await page.getByLabel("To", { exact: true }).fill(reportEnd);
  await throughGateway("Run report", "owner-report-portfolio");
  await wait(page.getByText("Personal workspace · " + reportStart + " to " + reportEnd, { exact: true }));
  await throughGateway("Generate PDF", "owner-export-report");
  await throughGateway("Check report status", "owner-report");
  await throughGateway("Professionals", "professional-directory");
  await throughGateway("View service Careful TITLE_SEARCH","professional-offering");
  await button("Request a quote").click();
  await page.getByLabel("Your name").fill("Test Owner");
  await page.getByLabel("Purpose of the work").fill("Search the property title");
  await page.getByLabel("Scope of work").fill("Review the current registry entry and provide a signed report.");
  const requested=(await throughGateway("Send quote request","professional-request")).data;
  await throughGateway("Review request Search the property title","proposal-detail");
  await button("Send clarification").click();
  await page.getByLabel("Message",{exact:true}).fill("Please confirm the registry searched.");
  assert.equal((await throughGateway("Confirm send clarification","proposal-clarify")).data.request_id,requested.id);
  assert.equal((await fetch(capture+"/professional-offer",{method:"POST",body:requested.id})).status,201);
  await throughGateway("Refresh request","proposal-detail");
  await wait(page.getByText("I searched my records and asked my colleagues about this matter."));
  await button("Accept quote").click();
  await page.getByLabel("Signing capacity").fill("Property owner");
  await page.getByLabel("Full name",{exact:true}).fill("Test Owner");
  await page.getByRole("checkbox",{name:/I reviewed this decision for/}).check();
  const mandate=(await throughGateway("Confirm accept quote","proposal-accept")).data;
  assert.equal(mandate.request_id,requested.id);
  assert.equal(mandate.fee_minor,5000000);
  assert.equal(mandate.state,"PENDING");
  await wait(page.getByText(/awaits the professional’s acceptance/));
  await button("Back to requests").click();
  await wait(heading("Quote requests"));
  const mandates=(await throughGateway("Mandates","mandates")).data;
  assert.ok(mandates.items.some(v=>v.id===mandate.id&&v.state==="PENDING"));
  assert.equal((await throughGateway("Open mandate Search the property title","mandate")).data.id,mandate.id);
  assert.equal((await fetch(capture+"/professional-change",{method:"POST",body:mandate.id})).status,201);
  const updatedMandate=(await throughGateway("Refresh mandate","mandate")).data;
  assert.equal(updatedMandate.state,"ACTIVE");
  await wait(page.getByText("Include a separate registry index in the signed report."));
  await button("Accept change").click();
  await page.getByRole("checkbox",{name:/I reviewed this decision for/}).check();
  assert.equal((await throughGateway("Confirm change decision","mandate-answer")).data.state,"ACCEPTED");
  await wait(page.getByText("Change accepted."));
  await wait(page.getByText("Scope · Accepted",{exact:true}));
  const issued=(await throughGateway("Invoices","professional-invoices")).data.items;
  assert.equal(issued.length,1);
  assert.equal(issued[0].mandate_id,mandate.id);
  const statement=(await throughGateway("Open invoice "+issued[0].number,"professional-invoice")).data;
  assert.equal(statement.total_minor,5000000);
  assert.equal(statement.charges.length,1);
  const invoiceCharge=(await throughGateway("Review charge 1","professional-charge")).data;
  assert.equal(invoiceCharge.state,"PROPOSED");
  assert.equal(invoiceCharge.id,statement.charges[0].id);
  await button("Dispute charge").click();
  await page.getByLabel("Reason",{exact:true}).fill("Clarify registry fees in this line.");
  await page.getByLabel(/I reviewed this charge/).check();
  assert.ok((await throughGateway("Confirm charge dispute","professional-dispute")).data.disputed_at);
  await button("Withdraw dispute").click();
  await page.getByLabel("Reason",{exact:true}).fill("Cost breakdown confirmed.");
  await page.getByLabel(/I reviewed this charge/).check();
  assert.equal((await throughGateway("Confirm dispute withdrawal","professional-dispute")).data.disputed_at,null);
  await button("Decline charge").click();
  await page.getByLabel("Reason",{exact:true}).fill("Reissue with full billing address.");
  await page.getByLabel(/I reviewed this charge/).check();
  assert.equal((await throughGateway("Confirm charge rejection","professional-consent")).data.state,"DECLINED");
  await button("Back to invoice").click();
  await button("All invoices").click();
  await button("Back to mandate").click();
  const questions=(await throughGateway("Questions","mandate-register")).data;
  assert.ok(questions.items.some(q=>q.mandate_id===mandate.id&&q.side==="PROVIDER"&&q.state==="OPEN"));
  await button("Answer question").click();
  await page.getByLabel("Your answer").fill("Begin with the Lagos Lands Registry.");
  assert.equal((await throughGateway("Send answer","mandate-reply")).data.state,"ANSWERED");
  await wait(page.getByText("Answer sent.",{exact:true}));
  await button("Ask a question").click();
  await page.getByLabel("Your question").fill("When will the search report be available?");
  const asked=(await throughGateway("Send question","mandate-ask")).data;
  assert.equal(asked.side,"CLIENT");
  assert.equal(asked.mandate_id,mandate.id);
  await wait(page.getByText("Question sent.",{exact:true}));
  await button("Back to mandate").click();
  for(const name of ["Safety warnings","Work approvals"]){
    assert.deepEqual((await throughGateway(name,"mandate-register")).data.items,[]);
    await button("Back to mandate").click();
  }
  const docs=(await throughGateway("Documents","room-documents")).data.items;
  assert.ok(docs.some(d=>d.label==="Survey drawing"&&d.mandate_id===mandate.id));
  await button("Review document Survey drawing").click();
  await page.getByLabel("Choose private document").setInputFiles({name:"test-survey.pdf",mimeType:"application/pdf",
      buffer:Buffer.from("%PDF-1.7\n"+"Survey drawing sample.".repeat(80))});
  const started=await throughGateway("Upload for scanning","room-upload");
  const refreshed=page.getByText("Scan status · Ready");
  for(let i=0;i<30;i++){
    if(await refreshed.isVisible())break;
    const check=button("Check scan status");
    if(await check.isVisible())await check.click();
    await page.waitForTimeout(500);
  }
  await wait(refreshed);
  await page.getByLabel("Document source").fill("Test survey copy");
  await page.getByRole("checkbox",{name:/I can share this file/}).check();
  const shared=(await throughGateway("Share document","room-attach")).data;
  assert.equal(shared.media_id,started.data.media_id);
  assert.equal(shared.state,"PROVIDED");
  await wait(page.getByText("Survey drawing · Provided · Revision 1"));
  await button("Review document Survey drawing").click();
  await page.getByLabel("Reason for opening").fill("Confirm the survey drawing");
  const fileGrant=(await throughGateway("Request document access","room-file")).data;
  assert.equal(fileGrant.sha256,shared.sha256);
  await wait(page.getByRole("link",{name:"Open private document"}));
  await button("All documents").click();
  await button("Back to mandate").click();
  await button("End mandate").click();
  await page.getByLabel("Reason for ending").fill("Test title search is no longer needed.");
  await page.getByRole("checkbox",{name:/I reviewed this decision for/}).check();
  assert.equal((await throughGateway("Confirm termination","mandate-end")).data.state,"TERMINATED");
  await wait(page.getByText("Mandate terminated."));
  await button("All mandates").click();
  await button("Back to professionals").click();
  const consentPage=(await throughGateway("Report consent","report-consents")).data;
  assert.equal(consentPage.write,true);
  assert.deepEqual(consentPage.items,[]);
  await button("Back to professionals").click();
  const delivered=(await throughGateway("Delivered reports","delivered-reports")).data.items;
  assert.equal(delivered.length,1);
  assert.equal(delivered[0].mandate_id,mandate.id);
  const proof=(await throughGateway("Read report Report on the property","delivered-report")).data;
  assert.equal(proof.intact,true);
  await wait(page.getByText("Two tiles are missing."));
  await button("Ask for correction").click();
  await page.getByLabel("Question or correction").fill("Which registry reference supports this finding?");
  assert.equal((await throughGateway("Send question","report-question")).data.id,proof.id);
  await wait(page.getByText("Which registry reference supports this finding?"));
  await button("Acknowledge report").click();
  await page.getByRole("checkbox",{name:/I received revision/}).check();
  assert.equal((await throughGateway("Confirm receipt","report-receipt")).data.id,proof.id);
  await wait(page.getByText(/^Receipt confirmed/));
  await button("All delivered reports").click();
  await button("Back to professionals").click();
  await wait(heading("Quote requests"));
  await button("Find professionals").click();
  await throughGateway("View service Independent successor review","professional-offering");
  await button("Request a quote").click();
  await page.getByLabel("Your name").fill("Test Owner");
  await page.getByLabel("Purpose of the work").fill("Second title review");
  await page.getByLabel("Scope of work").fill("Independently review the prior survey drawing and registry findings.");
  const successorRequest=(await throughGateway("Send quote request","professional-request")).data;
  assert.equal((await fetch(capture+"/successor-offer",{method:"POST",body:successorRequest.id})).status,201);
  await throughGateway("Review request Second title review","proposal-detail");
  await wait(page.getByText("I searched my records and asked my colleagues about this matter."));
  await button("Accept quote").click();
  await page.getByLabel("Signing capacity").fill("Property owner");
  await page.getByLabel("Full name",{exact:true}).fill("Test Owner");
  await page.getByRole("checkbox",{name:/I reviewed this decision for/}).check();
  const nextMandate=(await throughGateway("Confirm accept quote","proposal-accept")).data;
  assert.equal(nextMandate.request_id,successorRequest.id);
  assert.equal((await fetch(capture+"/successor-begin",{method:"POST",body:nextMandate.id})).status,201);
  await button("Back to requests").click();
  await throughGateway("Mandates","mandates");
  await throughGateway("Open mandate Search the property title","mandate");
  await button("Hand over files").click();
  await button("Choose appointment").click();
  await page.getByLabel(/Survey drawing/).check();
  await button("Choose reports").click();
  await page.getByLabel(/Report on the property/).check();
  await button("Review handover").click();
  await page.getByLabel("Reason for handover").fill("Second opinion on the registry findings");
  await page.getByLabel(/I checked the receiving/).check();
  const handover=(await throughGateway("Confirm file handover","mandate-handover")).data;
  assert.equal(handover.from_mandate,mandate.id);
  assert.equal(handover.to_mandate,nextMandate.id);
  assert.deepEqual(handover.report_ids,[proof.id]);
  assert.deepEqual(handover.evidence_ids,[shared.id]);
  await wait(page.getByText(/Handover recorded/));
  await button("Back to mandate").click();
  await button("Service feedback").click();
  await button("Review finished work").click();
  for(const name of ["Communication","Timeliness","Clarity","Professionalism","Quality"])await page.getByRole("combobox",{name,exact:true}).selectOption("4");
  await page.getByLabel("Comment (optional)").fill("The report was delivered for independent review.");
  await page.getByRole("checkbox",{name:/I reviewed this action/}).check();
  const clientReview=(await throughGateway("Confirm review finished work","client-review")).data;
  assert.equal(clientReview.state,"PUBLISHED");
  assert.equal(clientReview.show_comment,false);
  await button("Withdraw review").click();
  await page.getByRole("checkbox",{name:/I reviewed this action/}).check();
  assert.equal((await throughGateway("Confirm withdraw review","client-withdraw")).data.state,"WITHDRAWN");
  await button("Open complaint").click();
  await page.getByLabel("Complaint category").selectOption("REPORT_QUALITY");
  await page.getByLabel("What happened?").fill("The survey reference needs to appear with the report findings.");
  await page.getByLabel("Requested resolution").fill("Clarify the survey drawing reference.");
  await page.getByLabel(/Survey drawing/).check();
  await page.getByRole("checkbox",{name:/I reviewed this action/}).check();
  const complaint=(await throughGateway("Confirm open complaint","client-complain")).data;
  assert.equal(complaint.state,"OPEN");
  assert.deepEqual(complaint.evidence_ids,[shared.id]);
  await button("Back to mandate").click();
  await button("All mandates").click();
  await button("Back to professionals").click();
  const complaints=(await throughGateway("My complaints","client-complaints")).data;
  assert.ok(complaints.items.some(x=>x.id===complaint.id));
  await button("Withdraw complaint").click();
  await page.getByLabel("Decision note (optional)").fill("Resolved during review.");
  await page.getByRole("checkbox",{name:/I reviewed this action/}).check();
  assert.equal((await throughGateway("Confirm withdraw complaint","client-settle")).data.state,"WITHDRAWN");
  await wait(page.getByText(/Complaint · Withdrawn/));
  await button("Back to professionals").click();
  const appointments=(await throughGateway("Professional appointments","practice-calendar")).data;
  assert.equal(appointments.items[0].mandate_id,nextMandate.id);
  await button("Review time").click();
  await page.getByLabel(/I have authority to grant/).check();
  await page.getByLabel("Permitted areas").fill("Garden boundary only");
  await page.getByLabel(/I reviewed this time and entry grant/).check();
  assert.equal((await throughGateway("Confirm time and grant entry","practice-answer")).data.state,"CONFIRMED");
  await wait(page.getByText("Confirmed",{exact:true}));
  await button("Cancel appointment").click();
  await page.getByLabel("Cancellation reason").fill("Access no longer required");
  await page.getByLabel(/I reviewed this cancellation/).check();
  assert.equal((await throughGateway("Confirm cancellation","practice-answer")).data.state,"CANCELLED");
  await wait(page.getByText("Cancelled",{exact:true}));
  await button("Back to professionals").click();
  const timeline=(await throughGateway("Work timeline","practice-timeline")).data;
  assert.ok(timeline.steps.some(s=>s.id===appointments.items[0].id&&s.state==="CANCELLED"));
  assert.ok(timeline.steps.some(s=>s.kind==="WORK_HANDOVER"&&s.mandate_id===nextMandate.id));
  // The pending transfer restricts the property. Finish professional work on the active property first.
  {
    await throughGateway("Listings","owner-listings");
    await button("Create listing").click();
    await page.getByLabel("Transaction type").selectOption("SALE");
    await page.getByLabel("Listing title").fill("Garden flat for sale");
    await page.getByLabel("Description").fill("Two bedrooms near the garden entrance for sale.");
    const listing=(await throughGateway("Save listing draft","owner-create-listing")).data;
    await wait(heading("Garden flat for sale"));
    await page.getByLabel("Title document type").fill("CERTIFICATE_OF_OCCUPANCY");
    await throughGateway("Save details","owner-edit-listing");
    await page.getByLabel("Base price in NGN").fill("90000000");
    await page.getByLabel("Rate period").selectOption("TOTAL");
    await page.getByLabel("Payment cycle").selectOption("ONE_TIME");
    await throughGateway("Save base price","listing-set-price");
    await throughGateway("Availability","listing-availability");
    await page.getByLabel("Availability note").fill("Ready for sale");
    await throughGateway("Save availability","listing-window");
    await wait(page.getByText("Availability recorded"));
    await throughGateway("Confirm saved availability","listing-confirm");
    await button("Manage media").click();
    for(let i=0;i<5;i++)await page.getByRole("checkbox",{name:new RegExp("Test garden "+i)}).check();
    await throughGateway("Save listing media","listing-photos");
    await wait(button("Manage media"));
    const readiness=await throughGateway("Preview listing","listing-preview");
    assert.ok(readiness.data.publishable,"Sale readiness failed for "+readiness.data.problems.map(v=>v.code).join(", "));
    await button("Review publication").click();
    await throughGateway("Publish listing","listing-transition");
    assert.equal((await fetch(capture+"/marketplace-buy",{method:"POST",body:listing.id})).status,201);
    const all=(await throughGateway("Sales","sales-list")).data;
    const sale=all.items.find(r=>r.listing_id===listing.id&&r.status==="OFFERING");
    assert.ok(sale,"Buyer offer should open a sale for this listing");
    await throughGateway("Review sale "+sale.id.slice(-8),"sales-read");
    const acknowledge=()=>page.getByLabel("I have checked the sale terms and confirm this decision").check();
    const update=async(label,route)=>{
      await acknowledge();
      const nextRead=page.waitForResponse(r=>new URL(r.url()).pathname==="/api/ownesto/sales-read");
      const answer=await throughGateway("Confirm "+label,route);
      const read=await nextRead;
      assert.equal(read.status(),200);
      assert.equal(answer.data.id,sale.id);
      return answer.data;
    };
    await button("Accept offer").click();
    await page.getByLabel("Settlement method").selectOption("OFF_PLATFORM");
    const accepted=await update("accept offer","sales-offer");
    assert.equal(accepted.status,"OFFER_ACCEPTED");
    assert.equal(accepted.agreed_price_minor,9000000000);
    for(const entry of accepted.milestones.filter(m=>m.required_for_completion)){
      const row=page.locator(".customer-row").filter({has:heading(entry.title)});
      await row.getByRole("button",{name:"Record evidence",exact:true}).click();
      await page.getByLabel("Milestone document 1").setInputFiles({
        name:entry.code+".pdf",mimeType:"application/pdf",
        buffer:Buffer.from("%PDF-1.7\n"+("Synthetic sale test only "+entry.code+" ").repeat(120))
      });
      for(let i=0;i<30&&await button("Confirm record evidence").isDisabled();i++){
        if(await button("Check document status").isVisible())await button("Check document status").click();
        await delay(500);
      }
      const result=await update("record evidence","sales-milestone");
      const saved=result.milestones.find(m=>m.id===entry.id);
      assert.equal(saved.evidence_media_ids.length,1);
      if(entry.kind==="PAYMENT"){
        assert.equal(saved.status,"AWAITING_CONFIRMATION");
        assert.equal((await fetch(capture+"/marketplace-balance",{method:"POST",body:sale.id})).status,200);
        const current=(await throughGateway("Refresh sale","sales-read")).data;
        assert.equal(current.milestones.find(m=>m.id===entry.id).status,"SATISFIED");
      }else assert.equal(saved.status,"SATISFIED");
    }
    for(const stage of ["DUE_DILIGENCE","CONTRACTING","CONDITIONS_PENDING","CLOSING","COMPLETED"]){
      await button("Advance sale").click();
      assert.equal((await update("advance sale","sales-advance")).status,stage);
    }
    await button("Open ownership transfer").click();
    await page.getByLabel("Buyer email address").fill("sale-buyer@example.test");
    await page.getByLabel("Confirm buyer address").fill("sale-buyer@example.test");
    await acknowledge();
    const sent=page.waitForResponse(r=>new URL(r.url()).pathname==="/api/ownesto/sales-transfer");
    await button("Confirm open ownership transfer").click();
    let answer=await sent;
    let transfer;
    if(answer.status()===403){
      assert.equal((await answer.json()).error.code,"STEP_UP_REQUIRED");
      if(Date.now()%30000>26000)await delay(4300);
      await enterCode(authenticatorCode(secret.trim()));
      await wait(page.getByText(/Security confirmed. Check the details/));
      transfer=(await throughGateway("Confirm open ownership transfer","sales-transfer")).data;
    }else{
      assert.equal(answer.status(),200);
      transfer=(await answer.json()).data;
    }
    assert.equal(transfer.sale_id,sale.id);
    assert.equal(transfer.recipient_accepted,false);
    await wait(page.getByText(/Buyer acceptance and platform review/));
    const invitations=await throughGateway("Ownership transfers","transfer-incoming");
    assert.deepEqual(invitations.data,[]);
    const checkTransfer=()=>page.getByLabel("I have checked the property, recipient and consequences").check();
    await button("Pending transfers").click();
    const current=(await throughGateway("Review Ownesto Browser Test Apartment","transfer-current")).data.item;
    assert.equal(current.id,transfer.id);
    assert.equal(current.status,"OPEN");
    assert.equal(current.sale_id,sale.id);
    await button("Cancel transfer").click();
    await checkTransfer();
    const cancelled=(await throughGateway("Confirm cancel transfer","transfer-cancel")).data;
    assert.equal(cancelled.status,"CANCELLED");
    await button("Review Ownesto Browser Test Apartment").click();
    await button("Open transfer").click();
    await page.getByLabel("Transfer type").selectOption("TRANSFER");
    await page.getByLabel("Recipient account email").fill("test-recipient@example.test");
    await page.getByLabel("Confirm recipient email").fill("test-recipient@example.test");
    await checkTransfer();
    const opened=(await throughGateway("Confirm open transfer","transfer-open")).data;
    assert.equal(opened.status,"OPEN");
    assert.notEqual(opened.id,cancelled.id);
    await button("Review Ownesto Browser Test Apartment").click();
    await button("Cancel transfer").click();
    await checkTransfer();
    const restored=(await throughGateway("Confirm cancel transfer","transfer-cancel")).data;
    assert.equal(restored.id,opened.id);
    assert.equal(restored.status,"CANCELLED");
    await wait(button("Review Ownesto Browser Test Apartment"));
  }
  {
    const invited=await throughGateway("Co-ownership and consent","rights-invites");
    assert.deepEqual(invited.data,[]);
    const votes=await throughGateway("My decisions","rights-mine");
    assert.deepEqual(votes.data,[]);
    await throughGateway("Property parties","owner-properties");
    const accountParties=await throughGateway("Review Ownesto Browser Test Apartment","rights-parties");
    assert.equal(accountParties.data.primary.status,"VERIFIED");
    const check=()=>page.getByLabel("I have checked the property, terms and authority").check();
    await button("Add a party").click();
    await page.getByLabel("Role on property").selectOption("AUTHORIZED_REPRESENTATIVE");
    await page.getByLabel("Full name",{exact:true}).fill("Test delegate");
    await page.getByLabel("Invitee email").fill("delegate@example.test");
    await page.getByLabel("Authority expires (local time)").fill(new Date(Date.now()+7*86400000).toISOString().slice(0,16));
    await page.getByLabel("property.view",{exact:true}).check();
    await check();
    const added=(await throughGateway("Confirm add a party","rights-add")).data;
    assert.equal(added.status,"INVITED");
    assert.deepEqual(added.capabilities,["property.view"]);
    await button("Remove Test delegate").click();
    await check();
    const removed=(await throughGateway("Confirm remove party","rights-remove")).data;
    assert.equal(removed.id,added.id);
    assert.equal(removed.status,"REVOKED");
    await throughGateway("Consent history","rights-history");
    await button("Request consent").click();
    await page.getByLabel("Proposed action").selectOption("OWNERSHIP_TRANSFER");
    await check();
    const refusal=page.waitForResponse(r=>new URL(r.url()).pathname==="/api/ownesto/rights-request");
    await button("Confirm request consent").click();
    const answer=await refusal;
    assert.equal(answer.status(),422);
    assert.equal((await answer.json()).error.code,"NO_CONSENT_REQUIRED");
    await wait(page.getByText(/There are no other principals/));
  }
  {
    await throughGateway("Property managers","managers-assignments");
    await throughGateway("Choose property","owner-properties");
    await throughGateway("Manage Ownesto Browser Test Apartment","managers-proposals");
    await throughGateway("Manager approvals","managers-approvals");
    await throughGateway("Proposals","managers-proposals");
    const grant=()=>page.getByLabel("I confirm this management action and its scope").check();
    const propose=async()=>{
      await button("New proposal").click();
      await page.getByLabel("Recipient reference").fill("0193bc5e-f780-7000-8000-000000009351");
      await page.getByLabel("Manager name").fill("Test inspector");
      await page.getByLabel("property.view",{exact:true}).check();
      await grant();
      const offered=(await throughGateway("Confirm new proposal","managers-propose")).data;
      assert.deepEqual(offered.capabilities,["property.view"]);
      assert.equal(offered.status,"SUBMITTED");
      return offered.id;
    };
    const first=await propose();
    await button("Withdraw proposal").click();
    await grant();
    const cancelled=(await throughGateway("Confirm withdraw proposal","managers-withdraw")).data;
    assert.equal(cancelled.id,first);
    assert.equal(cancelled.status,"WITHDRAWN");
    const active=await propose();
    await button("Create assignment").click();
    const date=days=>new Date(Date.now()+days*86400000).toISOString().slice(0,16);
    await page.getByLabel("Start (local time)").fill(date(2));
    await page.getByLabel("End (local time)").fill(date(60));
    await page.getByLabel("Monthly limit").fill("0");
    await grant();
    const result=(await throughGateway("Confirm create assignment","managers-assign")).data;
    assert.equal(result.proposal_id,active);
    assert.equal(result.status,"PROPOSED");
    await wait(button("Change authority"));
    await throughGateway("Assignment activity","managers-activity");
    await throughGateway("Assignment details","managers-assignment");
    await button("Change authority").click();
    await page.getByRole("combobox",{name:"Reporting"}).selectOption("WEEKLY");
    await grant();
    const changed=(await throughGateway("Confirm change authority","managers-edit")).data;
    assert.equal(changed.report_schedule,"WEEKLY");
    await button("Revoke assignment").click();
    await page.getByRole("combobox",{name:"Reason",exact:true}).selectOption("OWNER_REQUEST");
    await grant();
    const closed=(await throughGateway("Confirm revoke assignment","managers-revoke")).data;
    assert.equal(closed.id,result.id);
    assert.equal(closed.status,"TERMINATED");
    await wait(heading("Test inspector · Terminated"));
  }
  {
    await button("Manager guides").click();
    await button("Request a manager appointment").click();
    await wait(page.locator('[data-manager-step="pm-find"][data-coached]'));
    const found=(await throughGateway("Find a manager","pm-search")).data;
    const listed=found.items.find(m=>m.display_name==="Ikeja Lettings");
    assert.ok(listed);
    const profile=(await throughGateway("View Ikeja Lettings","pm-profile")).data;
    assert.equal(profile.profile_id,listed.profile_id);
    await throughGateway("Find a manager","pm-search");
    await page.getByLabel(/Use the public directory for search and profiles/).check();
    const external=(await throughGateway("Search managers","pm-search")).data;
    assert.ok(external.items.some(m=>m.profile_id===profile.profile_id));
    assert.equal((await throughGateway("View Ikeja Lettings","pm-profile")).data.profile_id,profile.profile_id);
    const capacity=(await throughGateway("Check capacity","pm-capacity")).data;
    assert.ok(capacity.some(c=>c.region_code==="NG-LA"&&c.units_available===20));
    const catalogue=(await throughGateway("Packages and prices","pm-packages")).data;
    const price=catalogue[0].price_books[0];
    await throughGateway("Choose property for Ikeja Lettings package · NG-LA","owner-properties");
    await button("Quote for Ownesto Browser Test Apartment").click();
    await page.getByLabel("Billing start").fill(new Date().toISOString().slice(0,10));
    const locked=(await throughGateway("Lock quote","pm-lock")).data;
    assert.equal(locked.price_book_version_id,price.price_book_version_id);
    assert.equal(locked.total_minor,5000000*locked.unit_count);
    assert.equal((await throughGateway("Refresh quote","pm-quote")).data.id,locked.id);
    await page.getByLabel(/I agree to the quoted terms/).check();
    const requested=(await throughGateway("Request appointment","pm-request")).data;
    assert.equal(requested.quote_id,locked.id);
    await wait(page.getByText("Request a manager appointment · Guide complete",{exact:true}));
    assert.equal((await throughGateway("Refresh appointment","pm-appointment")).data.id,requested.id);
    await page.getByText("Cancel appointment",{exact:true}).click();
    await page.getByLabel("Reason for cancellation").fill("Test only. Release the capacity.");
    await page.getByLabel(/Release this capacity/).check();
    const cancelled=(await throughGateway("Confirm cancellation","pm-cancel")).data;
    assert.equal(cancelled.id,requested.id);
    assert.equal(cancelled.state,"CANCELLED");
    // A new quote and explicit consent are required after cancellation.
    await throughGateway("Find a manager","pm-search");
    await throughGateway("View Ikeja Lettings","pm-profile");
    await throughGateway("Packages and prices","pm-packages");
    await throughGateway("Choose property for Ikeja Lettings package · NG-LA","owner-properties");
    await button("Quote for Ownesto Browser Test Apartment").click();
    const today=new Date().toISOString().slice(0,10);
    await page.getByLabel("Billing start").fill(today);
    await page.getByLabel("Term in months").fill("10");
    const fresh=(await throughGateway("Lock quote","pm-lock")).data;
    assert.notEqual(fresh.id,locked.id);
    await page.getByLabel(/I agree to the quoted terms/).check();
    const next=(await throughGateway("Request appointment","pm-request")).data;
    assert.equal((await fetch(capture+"/manager-sign",{method:"POST",body:next.id})).status,201);
    const signedRequest=(await throughGateway("Refresh appointment","pm-appointment")).data;
    const agreement=(await throughGateway("Review agreement","pm-agreement")).data;
    assert.equal(agreement.id,signedRequest.agreement_id);
    assert.equal(agreement.terms.price.quote_id,fresh.id);
    const decision=async(label,action,reason,months)=>{
     const entry=page.getByText(label,{exact:true});
     await entry.click();
     const section=entry.locator("..");
     if(months){
      await section.getByLabel(/Total term/).fill(String(months));
      await section.getByLabel("Effective date").fill(today);
     }
     if(reason)await section.getByLabel("Reason",{exact:true}).fill(reason);
     await section.getByLabel(/I confirm this action for the exact version/).check();
     return (await throughGateway("Confirm "+label.toLowerCase(),action)).data;
    };
    await wait(page.getByText("listing.publish",{exact:true}));
    assert.equal(await page.getByText("access.revoke",{exact:true}).count(),0);
    const accepted=await decision("Accept agreement","pm-sign");
    assert.equal(accepted.agreement.digest,agreement.digest);
    assert.equal(accepted.assignment_ids.length,1);
    const untilActive=async(expectedDigest)=>{
      // Binding and effective amendments run in separate service workers.
      // Poll the read path only, for the same window as the PM journey.
      let observed="unread";
      for(const end=Date.now()+60_000;Date.now()<end;){
        const g=(await throughGateway("Refresh agreement","pm-agreement")).data;
        assert.equal(g.id,agreement.id);
        observed=g.state;
        if(g.state==="ACTIVE"&&g.digest===expectedDigest)return;
        await delay(1500);
      }
      const stage=expectedDigest===agreement.digest?"initial":"amended";
      assert.fail(stage+" manager agreement version did not activate, last state "+observed);
    };
    await untilActive(agreement.digest);
    const discarded=await decision("Propose amendment","pm-amend","Review shorter term",8);
    assert.equal((await throughGateway("Refresh change","pm-change")).data.id,discarded.id);
    assert.equal((await decision("Decline amendment","pm-reject-change","Retain the current term")).state,"REJECTED");
    await throughGateway("Return to agreement","pm-agreement");
    const offer=await decision("Propose amendment","pm-amend","Extend the term",18);
    assert.equal((await fetch(capture+"/manager-amend",{method:"POST",body:offer.id})).status,201);
    assert.equal((await throughGateway("Refresh change","pm-change")).data.digest,offer.digest);
    const approved=await decision("Accept amendment","pm-approve-change");
    assert.equal(approved.id,offer.id);
    await throughGateway("Return to agreement","pm-agreement");
    await untilActive(offer.digest);
    assert.equal((await fetch(capture+"/manager-report",{method:"POST",body:agreement.id})).status,201);
    const charges=(await throughGateway("Review management fees","pm-fees")).data;
    const service=charges.find(f=>f.charge_type==="ADDITIONAL_SERVICE");
    assert.equal(service.state,"AWAITING_APPROVAL");
    const invoice=(await throughGateway("Review invoice · "+service.id.slice(-8),"pm-invoice")).data;
    assert.equal(invoice.obligation.amount_minor,300000);
    const confirmChoice=async(label,action)=>{
      const section=page.getByText(label,{exact:true}).locator("..");
      await section.getByLabel(/I confirm this action in my personal workspace/).check();
      return (await throughGateway("Confirm "+label.toLowerCase(),action)).data;
    };
    await page.getByText("Review additional service",{exact:true}).click();
    await page.getByRole("combobox",{name:"Decision",exact:true}).selectOption("APPROVE");
    assert.equal((await confirmChoice("Review additional service","pm-decision")).state,"DUE");
    const refreshed=(await throughGateway("Refresh fees","pm-invoice")).data;
    assert.equal(refreshed.payments?.length??0,0);
    await page.getByText("Dispute fee",{exact:true}).click();
    await page.getByLabel("Reason",{exact:true}).fill("Check this synthetic invoice.");
    assert.equal((await confirmChoice("Dispute fee","pm-dispute")).state,"DISPUTED");
    await throughGateway("Back","pm-agreement");
    const ended=await decision("End agreement","pm-end","Test only. Revoke authority.");
    assert.deepEqual(ended.revoked_assignment_ids,accepted.assignment_ids);
    await throughGateway("Back to manager requests","pm-search");
    await throughGateway("Back to assignments","managers-assignments");
    await button("Manager guides").click();
    await button("Review a manager report").click();
    await throughGateway("Choose property","owner-properties");
    await throughGateway("Manage Ownesto Browser Test Apartment","managers-proposals");
    const delivered=(await throughGateway("Manager reports","pm-reports")).data;
    assert.equal(delivered.length,1);
    const note=(await throughGateway(/^Read report · /,"pm-report")).data;
    await wait(page.locator('[data-manager-step="pm-summary"][data-coached]'));
    await button("Finish review").click();
    assert.equal(note.state,"SUBMITTED");
    await page.getByText("Respond to report",{exact:true}).click();
    await page.getByRole("combobox",{name:"Response",exact:true}).selectOption("ACKNOWLEDGEMENT");
    await page.getByLabel("Message",{exact:true}).fill("Received the synthetic inspection report");
    assert.equal((await confirmChoice("Respond to report","pm-comment")).state,"ACKNOWLEDGED");
    await throughGateway("Back","managers-proposals");
    await throughGateway("Assignments","managers-assignments");
    const relation=(await throughGateway("Review Ikeja Lettings package","managers-assignment")).data;
    assert.equal(relation.id,accepted.assignment_ids[0]);
    await button("Rate or report manager").click();
    await page.getByText("Publish rating",{exact:true}).click();
    await page.getByRole("combobox",{name:"Score out of five",exact:true}).selectOption("4");
    assert.equal((await confirmChoice("Publish rating","pm-rate")).score,4);
    await throughGateway("Back","managers-assignment");
    await button("Rate or report manager").click();
    await page.getByText("File complaint",{exact:true}).click();
    await page.getByRole("combobox",{name:"Issue",exact:true}).selectOption("SERVICE_QUALITY");
    await page.getByLabel("What happened?").fill("Test only. Check the synthetic handover file.");
    assert.equal((await confirmChoice("File complaint","pm-complain")).state,"OPEN");
  }
  {
    const current=(await throughGateway("Disputes","case-list")).data;
    assert.deepEqual(current,[]);
    const check=()=>page.getByLabel("I confirm this case action").check();
    await throughGateway("New dispute","owner-properties");
    await page.getByRole("combobox",{name:"Property",exact:true}).selectOption({index:1});
    await page.getByRole("combobox",{name:"Issue category"}).selectOption("SERVICE_QUALITY");
    await page.getByLabel("What happened?").fill("Test only. Check the synthetic handover record.");
    await check();
    const opened=(await throughGateway("Confirm open dispute","case-open")).data;
    assert.equal(opened.status,"OPEN");
    await wait(button("Add information"));
    await button("Add information").click();
    await page.getByLabel("Additional information").fill("Attaching the test handover.");
    await button("Attach evidence").click();
    await page.getByLabel("Case document 1").setInputFiles({
      name:"case-test.pdf",mimeType:"application/pdf",
      buffer:Buffer.from("%PDF-1.7\n"+("Synthetic case test only ").repeat(120))
    });
    for(let i=0;i<30&&await button("Confirm add information").isDisabled();i++){
      if(await button("Check document status").isVisible())await button("Check document status").click();
      await delay(500);
    }
    await check();
    const added=(await throughGateway("Confirm add information","case-update")).data;
    assert.equal(added.id,opened.id);
    assert.ok(added.evidence.some(e=>e.media_id)&&added.evidence.some(e=>e.note==="Attaching the test handover."));
    await wait(button("Withdraw dispute"));
    const refreshed=(await throughGateway("Refresh case","case-read")).data;
    assert.equal(refreshed.version,added.version);
    await button("Withdraw dispute").click();await check();
    const closed=(await throughGateway("Confirm withdraw dispute","case-update")).data;
    assert.equal(closed.status,"WITHDRAWN");
    await wait(page.getByRole("heading",{name:/Withdrawn/}));
    assert.equal(await button("Add information").count(),0);
  }
  await button("Switch workspace").click();
  await wait(heading("Your workspaces"));
  await button("Create a company").click();
  await page.getByLabel("Company name").fill("Ownesto Browser Test Company");
  await button("Create company").click();
  await wait(page.getByText("Company created. Check its verification status below your workspaces.", { exact: true }));
  const company = page.getByRole("button", { name: /Ownesto Browser Test Company.*Verification required/ });
  await wait(company);
  assert.ok(await company.isDisabled(), "Company verification must precede workspace entry");

  await button("Verify company · Ownesto Browser Test Company").click();
  await wait(heading("Company verification"));
  await page.getByLabel("Registered company name").fill("Ownesto Browser Test Company Limited");
  await page.getByLabel("Registration number").fill("RC1000391");
  await page.getByLabel("Registration country code").fill("NG");
  await button("Save company details").click();
  await wait(button("Open verification case"));
  await button("Confirm recent sign-in").click();
  await page.getByLabel("Security method").selectOption("SMS");
  const unavailableCode=page.waitForResponse(r=>new URL(r.url()).pathname==="/api/ownesto/step-up-challenge");
  await button("Send security code").click();
  assert.equal((await unavailableCode).status(),422,"Unverified SMS must be refused");
  await wait(page.getByText(/This method is unavailable for this sign-in/));
  await page.getByLabel("Security method").selectOption("TOTP");
  // Never reuse the authenticator time step consumed by enrollment.
  if (Math.floor(Date.now() / 30_000) === enrollmentWindow) await delay(30_500 - Date.now() % 30_000);
  if (Date.now() % 30_000 > 26_000) await delay(4300);
  await page.getByLabel("One-time code").fill(authenticatorCode(secret.trim()));
  let lastFactorWindow = Math.floor(Date.now()/30_000);
  async function freshFactor() {
    if (Math.floor(Date.now()/30_000) === lastFactorWindow) await delay(30_500 - Date.now() % 30_000);
    if (Date.now() % 30_000 > 26_000) await delay(4300);
    lastFactorWindow = Math.floor(Date.now()/30_000);
    await enterCode(authenticatorCode(secret.trim()));
  }
  await button("Confirm security code").click();
  await wait(page.getByText(/Security check confirmed/));
  await button("Set up initial team").click();
  await button("Choose a role to invite staff").click();
  const staffRole = page.getByRole("button", { name: /^Invite as / }).first();
  await wait(staffRole);
  await staffRole.click();
  const invitee = "team-" + email;
  await page.getByLabel("Employee email").fill(invitee);
  const grant = page.getByRole("group", { name: /Company permissions/ }).getByRole("checkbox", { name: / · read$/ }).first();
  await grant.check();
  await page.getByLabel("Reason for this access decision").fill("Read-only fixture for staff onboarding");
  await button("Send staff invitation").click();
  await wait(page.getByText(/Invitation created/));
  await wait(page.getByText(invitee, { exact: true }));
  await button("Revoke invitation").click();
  await page.getByLabel("Reason for this access decision").fill("End isolated invitation test");
  await button("Confirm revocation").click();
  await wait(page.getByText("Invitation revoked.", { exact: true }));
  await wait(page.getByText(/REVOKED/));
  await button("Back to verification").click();
  await button("Open verification case").click();
  await page.getByLabel("Certificate of incorporation").setInputFiles({
    name: "test-company.pdf", mimeType: "application/pdf",
    buffer: Buffer.from("%PDF-1.7\n" + "Synthetic certificate of incorporation ".repeat(120)),
  });
  const certificate = button("Attach certificate");
  await wait(certificate);
  for (let attempt = 0; attempt < 20 && await certificate.isDisabled(); attempt++) {
    await button("Check certificate status").click();
    await delay(800);
  }
  await certificate.click();
  await wait(page.getByText(/Certificate attached/));
  await button("Submit company for review").click();
  const verified = page.getByText(/Company verified/);
  for (let attempt = 0; attempt < 15 && !await verified.isVisible(); attempt++) {
    await delay(900);
    await button("Refresh company decision").click();
  }
  await wait(verified);
  await button("Back to workspaces").click();
  await wait(page.getByRole("button", { name: /Ownesto Browser Test Company.*representative/i }));

  await page.getByRole("button", { name: /Ownesto Browser Test Company.*representative/i }).click();
  await throughGateway("My authority","my-authority");
  await wait(heading("Approval queue"));
  await wait(page.getByText("No visible requests on this page."));
  {
    const policies=(await throughGateway("Approval policies","policy-list")).data;
    assert.equal(policies.offset,0);
    await button("New policy").click();
    await page.getByLabel("Threshold in minor units").fill("1450000");
    await page.getByLabel("Currency code",{exact:true}).fill("NGN");
    await page.getByLabel(/I reviewed the scope and requirements/).check();
    const created=(await throughGateway("Save and activate policy","policy-save")).data;
    assert.equal(created.policy.version,1);
    assert.equal(created.policy.action,"COMMERCIAL_EXPENSE_APPROVAL");
    assert.equal(created.policy.threshold_minor,1450000);
    assert.equal(created.policy.levels[0].require_mfa,true);
    const checked=(await throughGateway("Refresh policy","policy-detail")).data;
    assert.equal(checked.policy.id,created.policy.id);
    await button("Revise policy").click();
    await page.getByLabel("Approvers required",{exact:true}).fill("2");
    await page.getByLabel(/I reviewed the scope and requirements/).check();
    const revised=(await throughGateway("Activate new revision","policy-save")).data;
    assert.equal(revised.policy.version,2);
    assert.equal(revised.policy_key,created.policy_key);
    assert.equal(revised.policy.levels[0].count,2);
    await button("Deactivate policy").click();
    await page.getByLabel(/I reviewed this version/).check();
    const inactive=(await throughGateway("Confirm policy change","policy-status")).data;
    assert.equal(inactive.policy.id,revised.policy.id);
    assert.equal(inactive.policy.active,false);
    await button("All policies").click();
    await button("Back to my authority").click();
  }
  await throughGateway("Company structure","company-units");
  const levels=["region","branch","department","team"];
  for(const [index,level] of levels.entries()){
    await button("Add "+level).click();
    const label=level[0].toUpperCase()+level.slice(1)+" name";
    const title="Lagos "+level;
    await page.getByLabel(label).fill(title);
    if(level==="branch"){
      await page.getByLabel("Time zone",{exact:true}).fill("Africa/Lagos");
      await page.getByLabel("Operating currency").fill("NGN");
    }
    await page.getByLabel(/I reviewed the company/).check();
    const created=(await throughGateway("Save "+level,"company-save-unit")).data;
    assert.equal(created.name,title);
    assert.equal(created.version,1);
    await button("Edit "+level).click();
    await page.getByLabel(label).fill(title+" west");
    await page.getByLabel(/I reviewed the company/).check();
    const updated=(await throughGateway("Save "+level,"company-save-unit")).data;
    assert.equal(updated.id,created.id);
    assert.equal(updated.version,2);
    await wait(heading(title+" west"));
    const plural=level==="branch"?"branches":level+"s";
    await throughGateway("Back to "+plural,"company-units");
    assert.equal((await throughGateway("Open "+title+" west","company-unit")).data.id,created.id);
    if(index<3)await wait(button("Add "+levels[index+1]));
  }
  await button("Back to my authority").click();
  const members=(await throughGateway("Staff handovers","staff-directory")).data;
  const mine=members.items.find(v=>v.status==="ACTIVE");
  assert.ok(mine);
  const ownRecord=(await throughGateway("Open employee "+mine.email,"staff-record")).data;
  assert.equal(ownRecord.record.staff_id,mine.staff_id);
  assert.equal(ownRecord.self,true);
  assert.deepEqual(ownRecord.choices,[]);
  await wait(page.getByText("No handover on file."));
  await button("Overview").click();
  await button("Team and access").click();
  await wait(heading("Team and access"));
  await button("Choose a role to invite staff").click();
  const activeRole = page.getByRole("button", { name: /^Invite as / }).first();
  await wait(activeRole);
  await activeRole.click();

  await page.getByLabel("Employee email").fill("post-" + email);
  const activeGrant = page.getByRole("group", { name: /Company permissions/ }).getByRole("checkbox", { name: / · read$/ }).first();
  await activeGrant.check();
  await page.getByLabel("Reason for this access decision").fill("Read-only fixture for staff onboarding");
  const denied = page.waitForResponse(r => new URL(r.url()).pathname === "/api/ownesto/team-invite");
  await button("Send staff invitation").click();
  assert.equal((await denied).status(), 403, "Staff changes after activation require an independent approval");
  await button("Cancel").click();
  await button("Settings").click();
  {
    const preferences=(await throughGateway("Privacy choices","privacy-preferences")).data;
    assert.equal(preferences.notice.version,"test-v1");
    await button("Review Product analytics").click();
    await wait(page.getByText(/Synthetic notice for isolated process tests/));
    await page.getByLabel("I confirm this privacy choice for the selected purpose").check();
    const granted=(await throughGateway("Confirm consent","privacy-consent")).data;
    assert.equal(granted.decision,"GRANTED");
    await button("Withdraw Product analytics").click();
    await page.getByLabel("I confirm this privacy choice for the selected purpose").check();
    const withdrawn=(await throughGateway("Confirm withdrawal","privacy-consent")).data;
    assert.equal(withdrawn.decision,"WITHDRAWN");
    await throughGateway("Data requests","privacy-list");
    await button("New data request").click();
    await page.getByRole("combobox",{name:"Request type",exact:true}).selectOption("CORRECTION");
    await page.getByLabel("What should the review team know?").fill("Test only. Check spelling on the synthetic owner account.");
    await page.getByLabel("I confirm this correction request").check();
    const created=(await throughGateway("Submit data request","privacy-open")).data;
    assert.ok(["VERIFIED_REQUESTER","SUBMITTED"].includes(created.status));
    const viewed=(await throughGateway("Refresh data request","privacy-read")).data;
    assert.equal(viewed.id,created.id);
    assert.equal(viewed.request_type,"CORRECTION");
    const records=(await throughGateway("Data requests","privacy-list")).data;
    assert.ok(records.some(r=>r.id===created.id));
    await button("Close privacy details").click();
  }
  {
    const status=(await throughGateway("Check account eligibility","owner-eligibility")).data;
    assert.deepEqual(status.gates.map(g=>g.action).sort(),["LISTING_PUBLISH","OWNERSHIP_TRANSFER","PAYOUT","SALE"]);
    await button("Close personal details").click();
    const initial=(await throughGateway("Edit owner profile","owner-profile")).data;
    assert.equal(status.account_id,initial.account_id);
    await page.getByLabel("Preferred name",{exact:true}).fill("Ownesto test owner");
    await page.getByLabel("Language codes").fill("en-NG, yo");
    await page.getByRole("checkbox",{name:"Captions",exact:true}).check();
    const updated=(await throughGateway("Save owner profile","owner-profile-save")).data;
    assert.equal(updated.version,initial.version+1);
    assert.deepEqual(updated.languages,["en-NG","yo"]);
    assert.ok(updated.accessibility_needs.includes("CAPTIONS"));
    assert.equal(updated.public_profile,false);
    assert.equal((await throughGateway("Reload saved profile","owner-profile")).data.preferred_name,"Ownesto test owner");
    await button("Close personal details").click();
    assert.deepEqual((await throughGateway("Private contacts","owner-contacts")).data,[]);
    await button("Add private contact").click();
    await page.getByLabel("Contact name",{exact:true}).fill("Emergency test contact");
    await page.getByLabel("Contact email",{exact:true}).fill("test-neighbour@example.test");
    const added=(await throughGateway("Save private contact","owner-contact-add")).data;
    assert.equal(added.contact_type,"EMERGENCY");
    assert.equal(added.verified,false);
    const list=(await throughGateway("Reload contacts","owner-contacts")).data;
    assert.equal(list[0].id,added.id);
    await button("Remove contact").click();
    assert.equal((await throughGateway("Confirm contact removal","owner-contact-remove")).data.id,added.id);
    assert.deepEqual((await throughGateway("Reload contacts","owner-contacts")).data,[]);
    await button("Close personal details").click();
  }
  const currentSessions=await throughGateway("Active sessions","security-sessions");
  assert.ok(currentSessions.data.some(s=>s.current));
  const knownDevices=await throughGateway("Sign-in devices","security-devices");
  assert.ok(Array.isArray(knownDevices.data));
  const activityLog=await throughGateway("Security activity","security-events");
  assert.ok(activityLog.data.items.length>0);
  const factors=await throughGateway("Sign-in methods","security-methods");
  assert.equal(factors.data.totp_enabled,true);
  const devices=await throughGateway("Manage push devices","push-devices");
  assert.deepEqual(devices.data,[]);
  await wait(page.getByText("No active push devices.",{exact:true}));
  await button("Close devices").click();
  const quietToggle=page.getByRole("checkbox",{name:"Quiet hours"});
  await quietToggle.check();
  const quietSave=await throughGateway("Save preferences","save-notifications");
  assert.deepEqual(quietSave.data.quiet_hours,{start:"22:00",end:"07:00",timezone:"Africa/Lagos"});
  assert.deepEqual(quietSave.data.always_on_categories,["SECURITY"]);
  await wait(page.getByText("Preferences saved.",{exact:true}));
  await quietToggle.uncheck();
  assert.equal((await throughGateway("Save preferences","save-notifications")).data.quiet_hours,null);
  await wait(page.getByText("Preferences saved.",{exact:true}));
  const own = await throughGateway("Manage linked accounts","links-identity");
  assert.equal(own.data.status,"ASSIGNED");
  assert.equal(own.data.can_link,true);
  await wait(page.getByText("No records here.",{exact:true}));
  const invitation = await fetch(capture + "/marketplace-link", {method:"POST",body:own.data.ownesto_id});
  assert.equal(invitation.status,202,"Marketplace link request must be accepted");
  const inbox = await throughGateway("Requests","links-requests");
  assert.equal(inbox.data.items[0].direction,"INCOMING");
  await wait(page.getByText(/Use my own accounts together/));
  await button("Approve request").click();
  const linked = await throughGateway("Confirm decision","links-approve");
  assert.equal(linked.data.state,"ACTIVE");
  const accounts = await throughGateway("Linked accounts","links-connected");
  assert.equal(accounts.data.items[0].id,linked.data.id);
  await button("End link").click();
  const stopped = await throughGateway("Confirm decision","links-revoke");
  assert.equal(stopped.data.state,"REVOKED");
  const consent = await throughGateway("Consent history","links-history");
  assert.ok(consent.data.items.length>=3);
  await throughGateway("Notices","links-notices");
  await button("Request a link").click();
  await page.getByLabel("Find by").selectOption("email");
  await page.getByLabel("Contact email").fill("alternate-"+email);
  await throughGateway("Send contact code","links-send-code");
  await enterCode(await newCode("","link"));
  await wait(page.getByText("Contact confirmed for this request."));
  await page.getByLabel("Why link these accounts?").fill("Recognise my basic profile");
  await page.getByLabel("Basic profile",{exact:true}).check();
  const sentLink=await throughGateway("Send link request","links-ask");
  assert.equal(sentLink.data.direction,"OUTGOING");
  await button("Withdraw request").click();
  const withdrawn=await throughGateway("Confirm decision","links-cancel");
  assert.equal(withdrawn.data.state,"CANCELLED");
  await button("Close linked accounts").click();
  await button("Change phone number").click();
  await page.getByLabel("New phone number").fill(phone);
  await button("Send confirmation code").click();
  await wait(page.getByText(/Enter the code sent to your new phone number/).or(page.getByLabel("Security method")));
  if (await page.getByLabel("Security method").isVisible()) {
    await freshFactor();
    await wait(page.getByText(/Enter the code sent to your new phone number/));
  }
  let telephoneCode = await newCode("", "phone");
  await enterCode(telephoneCode);
  await wait(page.getByText("Your phone number was confirmed."));
  await button("Link previous identity").click();
  await page.getByLabel("Security method").selectOption("SMS");
  const stepUpTicket=(await throughGateway("Send security code","step-up-challenge")).data;
  assert.equal(stepUpTicket.channel,"SMS");
  telephoneCode=await newCode(telephoneCode,"phone");
  await page.getByLabel("One-time code").fill(telephoneCode);
  await throughGateway("Confirm current account","step-up");
  await wait(page.getByLabel("Previous company email"));
  await button("Cancel linking").click();
  const signOut = page.waitForResponse((response) =>
    new URL(response.url()).pathname === "/api/ownesto/logout");
  await button("Sign out").click();
  assert.ok((await (await signOut).json()).data?.confirmed === true,
    "The gateway did not confirm session revocation");
  await wait(heading("Sign in to Ownesto"));
  await page.getByLabel("Email or phone number").fill(phone);
  await button("Send sign-in code").click();
  await enterCode(await newCode(telephoneCode, "phone"));
  await page.getByLabel("Security method").selectOption("TOTP");
  await freshFactor();
  await wait(heading("Your workspaces"));
  await wait(personal);
  await button("Sign out").click();
  await wait(heading("Sign in to Ownesto"));
  await button("I can’t access my email or phone").click();
  await page.getByLabel("Previous email or phone number").fill(email);
  await page.getByLabel("Email or phone you can access").fill("recovered-" + email);
  await button("Send verification code").click();
  await page.getByLabel("Allow recovery to resume on this private device").check();
  await page.getByLabel("One-time code").fill(await newCode("", "recover"));
  const proofResponse = page.waitForResponse(r => new URL(r.url()).pathname === "/api/ownesto/recovery-verify");
  await button("Verify code").click();
  {
  const verified = await proofResponse;
  assert.equal(verified.status(),200);
  const proof=(await verified.json()).data;
  assert.ok(proof.recovery_id && !("recovery_token" in proof),"Page must receive only an opaque request reference");
  const checkRecoveryCookie=async()=> (await page.context().cookies(origin)).find(c=>c.name==="ownesto-recovery");
  const saved=await checkRecoveryCookie();
  assert.ok(saved && saved.httpOnly && saved.sameSite==="Strict" && saved.expires>Date.now()/1000);
  const resume=async()=>{
    await page.reload();
    await button("I can’t access my email or phone").click();
    await button("Resume recovery").click();
  };
  const stale=await page.request.post(origin+"/api/ownesto/recovery-status",{
    headers:{origin,"X-Ownesto-Request":"1"},data:{recovery_id:"4d534b18-9b67-45ae-861f-69c59818cdd3"},
  });
  assert.equal(stale.status(),409,"Stale tab must not read the active recovery");
  for (const [index, kind] of ["Identity document", "Photo with your identity document"].entries()) {
    await page.getByLabel(kind, { exact: true }).setInputFiles({
      name: "test-recovery-" + index + ".pdf", mimeType: "application/pdf",
      buffer: Buffer.from("%PDF-1.7\n" + ("Synthetic recovery " + kind + " ").repeat(120)),
    });
    await wait(page.getByText("Uploaded for scanning", { exact: true }).nth(index));
    if(index===0){
      await resume();
      await wait(page.getByText("Uploaded for scanning", {exact:true}));
    }
  }
  await page.getByLabel("Full name on your identity document").fill("Ownesto Browser Test");
  for (let attempt = 0; attempt < 20; attempt++) {
    const response = page.waitForResponse(r => new URL(r.url()).pathname === "/api/ownesto/recovery-submit");
    await button("Submit for review").click();
    const res = await response;
    if (res.ok()) break;
    assert.equal((await res.json()).error.code, "EVIDENCE_NOT_READY");
    await delay(800);
  }
  await wait(page.getByText("Under review", { exact: true }));
  await resume();
  await wait(button("Check status"));
  const readback = page.waitForResponse(r => new URL(r.url()).pathname === "/api/ownesto/recovery-status");
  await button("Check status").click();
  assert.ok(["IN_REVIEW", "APPROVED"].includes((await (await readback).json()).data.status));
  await button("Cancel recovery request").click();
  await button("Confirm cancellation").click();
  await wait(page.getByText("Recovery cancellation confirmed.", { exact: true }));
  assert.ok(!(await checkRecoveryCookie()),"Recovery access must be dropped on cancellation");
  }
} catch (error) {
  // Playwright includes form values in action logs, even for one-time codes.
  const source = String(error.stack ?? "").split("\n").find(line=>line.includes("signed-gateway-registration.mjs:"));
  const summary = String(error.message).split("\n")[0].replace(/fill\(.*?\)/g,"fill([private])").replace(/\b\d{6}\b/g,"[code]");
  throw new Error(summary+" at "+(source?.match(/mjs:(\d+:\d+)/)?.[1]??"unknown step"));
} finally {
  await browser.close();
}
