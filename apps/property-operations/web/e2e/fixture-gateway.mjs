// Isolated HTTP fixtures for browser tests. Default Ownesto never starts this server.
import { createHash } from "node:crypto";
import { createServer } from "node:http";
import assert from "node:assert/strict";

const port = process.env.OWNESTO_REVIEW === "local" ? 3108 : 3107;
const root = "/api/v1/property-operations";
const uuid = (number) => `0193bc5e-f780-7000-8000-${String(number).padStart(12, "0")}`;
// Every browser login owns a separate fixture state. A concurrent mobile
// sign-in cannot erase the state between a desktop save and reload.
const sessions=new Map();
let sequence=0;
function login(approver=false){
  const key=String(++sequence);
  sessions.set(key,{approver,chatState:{},authDevice:{},fixtureCompanyRequests:new Map()});
  if(sessions.size>512)sessions.delete(sessions.keys().next().value);
  return {...tokens,access_token:tokens.access_token+"."+key};
}
const account = uuid(1);
const home = uuid(2);
const companyA = uuid(3);
const companyB = uuid(4);
const sessionId = uuid(5);
const challengeId = uuid(6);
const propertyA = uuid(7);
const propertyB = uuid(8);

const workspaces = [
  { id: home, name: "Personal", kind: "INDIVIDUAL", role: "OWNER", membership_version: 1 },
  { id: companyA, name: "Iroko Estates", kind: "BUSINESS", role: "REPRESENTATIVE", membership_version: 1 },
  { id: companyB, name: "Lagoon Homes", kind: "BUSINESS", role: "STAFF", membership_version: 1 },
];

const tokens = {
  account_id: account, session_id: sessionId, token_type: "Bearer",
  access_token: "fixture-account-token", refresh_token: "fixture-refresh-token",
  access_token_expires_at: "2035-01-01T00:00:00Z", refresh_token_expires_at: "2035-01-31T00:00:00Z",
};

const draft = { id: uuid(20), title: "Test apartment", status: "DRAFT", category: "RESIDENTIAL", property_type: "APARTMENT", version: 1, timezone: "Africa/Lagos" };


export const fixture=createServer(async (req, res) => {
  function output(status, data) {
    res.writeHead(status, { "Content-Type": "application/json" });
    if (status === 204) res.end();
    else res.end(JSON.stringify(status < 400 ? { data } : { error: { code: data } }));
  }
  try {
    const url = new URL(req.url, "http://127.0.0.1");
    const path = url.pathname;
    if (path === "/ready") return output(200, {});
    let body = "";
    for await (const chunk of req) body += chunk;
    const input = body ? JSON.parse(body) : {};
    assert.equal(Object.keys(input).some((key) => /password/i.test(key)), false);
    const [auth,key]=req.headers.authorization?.split(".")??[];
    const state=sessions.get(key);
    if(auth&&!state)return output(401,"SESSION_EXPIRED");
    const {authDevice,chatState,fixtureCompanyRequests}=state??{};
    const scoped=(token)=>token+"."+key;
    if (path === root + "/auth/login" || path === root + "/auth/register") {
      assert.ok(input.email || input.phone);
      return output(202, { challenge_id: input.email==="approver@example.test"?uuid(924):challengeId, channel: "EMAIL", destination_hint: "a***@example.test", expires_at: "2035-01-01T00:00:00Z" });
    }
    if (path === root + "/auth/otp/verify") {
      assert.ok([challengeId,uuid(924)].includes(input.challenge_id));
      if (input.code !== "123456") return output(422, "INVALID_CODE");
      return output(200, { status: "AUTHENTICATED", tokens:login(input.challenge_id===uuid(924)) });
    }
    const recovery=root+"/auth/identity-recovery";
    if(path===recovery) return output(202,{challenge_id:challengeId,channel:"EMAIL",expires_at:"2035-01-01T00:00:00Z"});
    if(path===recovery+"/verify"){
      assert.equal(input.challenge_id,challengeId);
      assert.equal(input.code,"123456");
      assert.ok(!("remember" in input));
      return output(200,{recovery_token:"fixture-only".repeat(4),expires_at:"2035-01-01T00:00:00Z",
        evidence_required:["IDENTITY_DOCUMENT","PHOTO_WITH_DOCUMENT"]});
    }
    if(path===recovery+"/status"){
      assert.deepEqual(input,{recovery_token:"fixture-only".repeat(4)});
      return output(200,{status:"EVIDENCE_NEEDED"});
    }
    const directory="/api/v1/property-manager/directory",managers="/api/v1/owner/managers",
      quotes="/api/v1/owner/manager-quotes",appointments="/api/v1/owner/manager-appointments";
    if(path.startsWith(directory)||path.startsWith(managers+"/")||path.startsWith(quotes)||path.startsWith(appointments)){
      assert.equal(auth,path.startsWith(directory)?undefined:"Bearer fixture-owner-token");
      const coverage={region_code:"NG-LA",service_code:"LONG_LET_MANAGEMENT",property_category:"RESIDENTIAL"};
      const rule={model:"FIXED_PER_UNIT",interval:"MONTHLY",currency:"NGN",unit_amount_minor:1200000};
      const profile={profile_id:uuid(9451),profile_version_id:uuid(9452),display_name:"Ikeja Lettings",bio:"Residential letting and care in Lagos.",years_experience:8,
        languages:["en","yo"],region_codes:["NG-LA"],emergency_coverage:false,emergency_hours:"",
        offers:[{...coverage,...rule,price_book_id:uuid(9453),package_id:uuid(9455),capacity_available:true,from_price_minor:1200000}]};
      const service={...coverage,name:"Lagos care",package_id:uuid(9455),package_version_id:uuid(9456),description:"Monthly property management",
        terms:"Monthly inspections and rent statements",price_books:[{price_book_id:uuid(9453),price_book_version_id:uuid(9454),region_code:"NG-LA",currency:"NGN",
          version:{id:uuid(9454),number:1,rule,state:"PUBLISHED",effective_from:"2026-07-01T10:00:00Z"}}]};
      if(path===directory||path===managers+"/search")return output(200,{items:[profile]});
      if([directory,managers].some(prefix=>path===prefix+"/"+profile.profile_id))return output(200,profile);
      if(path===directory+"/"+profile.profile_id+"/packages")return output(200,{items:[service]});
      if(path===directory+"/"+profile.profile_id+"/availability")return output(200,{items:[{...coverage,units_available:2}]});
      if(req.method==="POST")assert.ok(req.headers["idempotency-key"]);
      const expires_at="2035-09-10T09:30:00Z";
      if(path===quotes&&req.method==="POST"){
        assert.equal(input.property_id,draft.id);
        assert.equal(input.expected_price_book_version_id,uuid(9454));
        assert.equal(input.profile_id,profile.profile_id);
        state.locked={...input,price_book_version_id:uuid(9454),id:uuid(9457),package_id:service.package_id,
          scope_digest:"fixture-limit",scope:[{...coverage,property_id:draft.id,unit_ids:[draft.id]}],unit_count:1,
          ...rule,estimated:false,formula:"1 unit at the published rate",gross_minor:1200000,tax_minor:0,total_minor:1200000,
          lines:[{kind:"UNIT",description:"Management",quantity:1,unit_amount_minor:1200000,amount_minor:1200000}],state:"LOCKED",expires_at};
        return output(201,{...state.locked,expires_at:"2035-09-10T09:30:00.000000900Z"});
      }
      if(path===quotes+"/"+uuid(9457))return output(200,state.locked);
      if(path===appointments&&req.method==="POST"){
        assert.deepEqual(input,{quote_id:state.locked.id});
        assert.equal(state.locked.state,"LOCKED");
        state.locked.state="ACCEPTED";
        state.appt={id:uuid(9458),profile_id:profile.profile_id,quote_id:state.locked.id,state:"REQUESTED",version:1,expires_at,quote:state.locked};
        return output(201,state.appt);
      }
      if(path===appointments+"/"+uuid(9458))return output(200,state.appt);
      if(path===appointments+"/"+uuid(9458)+"/cancel"){
        assert.equal(input.reason,"Release the hold");
        state.appt={...state.appt,state:"CANCELLED",version:2,reason:input.reason};
        return output(200,state.appt);
      }
      return output(404,"NOT_FOUND");
    }
    const obligations="/api/v1/owner/manager-fees/"+uuid(9471);
    const reports="/api/v1/owner/properties/"+draft.id+"/manager-reports";
    if(path.startsWith(obligations)||path.startsWith(reports)||path==="/api/v1/owner/manager-agreements/"+uuid(9461)+"/fees"){
      assert.equal(auth,"Bearer fixture-owner-token");
      if(req.method==="POST")assert.ok(req.headers["idempotency-key"]);
      const now="2027-01-03T10:00:00Z";
      state.report??={id:uuid(9472),property_id:draft.id,kind:"MONTHLY",state:"SUBMITTED",freshness:"CURRENT",
        window_start:"2026-12-01T10:00:00Z",window_end:now,summary:"Review the inspection record",submitted_at:now,
        content:{observations:["Review the gate lock"]},content_digest:"test",version:1};
      const report=state.report;
      if(path===reports)return output(200,{items:[report]});
      if(path===reports+"/"+report.id)return output(200,report);
      if(path===reports+"/"+report.id+"/comments"){
        report.comments=[{...input,author_party:"OWNER",created_at:now}];
        if(input.kind==="ACKNOWLEDGEMENT")report.state="ACKNOWLEDGED";
        report.version++;
        return output(201,report);
      }
      if(path===reports+"/"+report.id+"/document")return output(200,{state:"READY",report_id:report.id,media_id:uuid(9473),download:{media_id:uuid(9473),method:"GET",expires_at:"2035-09-10T09:30:00Z",url:"https://media.example.test/report"}});
      state.invoice??={obligation:{id:uuid(9471),agreement_id:uuid(9461),agreement_version_id:uuid(9463),charge_type:"ADDITIONAL_SERVICE",currency:"NGN",amount_minor:300000,
        period_start:"2027-01-01",period_end:"2027-01-02",due_on:"2027-01-10",state:"AWAITING_APPROVAL",version:1},component_ref:"fee-test",
        beneficiary:{role:"MANAGER",account_id:uuid(9474),wallet_id:uuid(9475),state:"VERIFIED"},payable:false,payments:[]};
      const f=state.invoice.obligation;
      if(path.endsWith("/fees"))return output(200,{items:[f]});
      if(path===obligations)return output(200,state.invoice);
      if(path===obligations+"/service-decision"){
       assert.equal(input.decision,"APPROVE");
       state.invoice.payable=true;f.state="DUE";f.version++;
       return output(200,f);
      }
      if(path===obligations+"/dispute"){
       assert.ok(input.reason);
       state.invoice.payable=false;f.state="DISPUTED";f.version++;
       return output(200,f);
      }
      if(path===obligations+"/checkout"){
       assert.equal(input.payer_email,"owner@example.test");
       assert.equal(state.invoice.payments.length,0);
       const result={id:uuid(9476),obligation_id:f.id,agreement_id:f.agreement_id,intent_id:uuid(9477),amount_minor:f.amount_minor,currency:f.currency,state:"CHECKOUT_PENDING",created_at:now,checkout_url:"https://checkout.example.test/isolated"};
       state.invoice.payments.push(result);state.invoice.payable=false;f.state="COLLECTION_PENDING";f.version++;
       return output(200,result);
      }
    }
    if(path.startsWith("/api/v1/owner/manager-agreements/")){
      assert.equal(auth,"Bearer fixture-owner-token");
      const agreement=uuid(9461),change=uuid(9462),version=uuid(9463);
      const root="/api/v1/owner/manager-agreements/"+agreement;
      const terms={schema:"pm-management-agreement-v1",parties:{source:"OWNER",source_party_id:account,manager:{profile_id:uuid(9451),owner_id:uuid(9450),owner_type:"INDIVIDUAL"}},
        service:{name:"Lagos care",service_code:"LONG_LET_MANAGEMENT",description:"Monthly management",terms:"Inspect once a month",property_category:"RESIDENTIAL",package_id:uuid(9455),package_version_id:uuid(9456)},
        scope:{items:[{property_id:draft.id,unit_ids:[draft.id],region_code:"NG-LA",property_category:"RESIDENTIAL"}],unit_count:1,property_count:1,digest:"fixture-scope"},
        price:{quote_id:uuid(9457),price_book_version_id:uuid(9454),currency:"NGN",interval:"MONTHLY",estimated:false,formula:"One dwelling",gross_minor:1200000,total_minor:1200000,tax_minor:0,
          lines:[{description:"Management",quantity:1,unit_amount_minor:1200000,amount_minor:1200000}]},
        term:{starts_on:"2027-01-01",ends_on:"2028-01-01",months:12,renewal:"BY_CONSENT"},
        obligations:{owner:"Review",manager:"Report"},reporting:"MONTHLY",permissions:{requested_capabilities:["property.view"],granted_by:"source assignment"},
        termination:{notice_days:30,handover:"Return the keys"},fees:"Monthly price",cancellation:"By notice",signature:"Accept the exact version"};
      const signature=digest=>({party:"OWNER",accepted_at:"2027-01-01T10:00:00Z",digest});
      state.agreement??={id:agreement,appointment_id:uuid(9458),current_version_id:version,terms,version_number:1,version:1,digest:"a".repeat(64),state:"PENDING_SIGNATURES"};
      if(path===root)return output(200,state.agreement);
      if(req.method==="POST")assert.ok(req.headers["idempotency-key"]);
      if(path===root+"/accept"){
        assert.deepEqual(input,{digest:state.agreement.digest});
        state.agreement={...state.agreement,state:"ACTIVE",version:2,acceptances:[signature(input.digest)]};
        return output(200,{agreement:state.agreement,assignment_ids:[uuid(9464)]});
      }
      if(path===root+"/amend"){
        assert.deepEqual(input.unit_ids,[draft.id]);
        const portion={interval:"MONTHLY",total_minor:1200000,period_days:30,remaining_days:10,amount_minor:400000};
        state.revision={id:change,agreement_id:agreement,version:1,number:1,base_version_id:version,proposed_version_id:uuid(9465),
          digest:"b".repeat(64),state:"QUOTED",expires_at:"2035-09-10T09:30:00Z",effective_on:input.effective_on,reason:input.reason,
          terms:{...terms,term:{...terms.term,months:input.term_months}},changes:["TERM"],requested_by_party:"OWNER",
          proration:{currency:"NGN",method:"PER_DAY",outgoing:portion,incoming:portion,charge_minor:400000,credit_minor:400000,adjustment_minor:0}};
        return output(201,state.revision);
      }
      if(path===root+"/amendments/"+change)return output(200,state.revision);
      if(path===root+"/amendments/"+change+"/accept"){
        assert.equal(input.digest,state.revision.digest);
        return output(200,{...state.revision,acceptances:[signature(input.digest)],state:"PENDING_SOURCE"});
      }
      if(path===root+"/amendments/"+change+"/reject")return output(200,{...state.revision,state:"REJECTED"});
      if(path===root+"/terminate"){
        assert.equal(input.reason,"Return access");
        return output(200,{agreement_id:agreement,revoked_assignment_ids:[uuid(9464)],pm_termination:"PENDING"});
      }
    }
    if (!auth) return output(401, "SIGN_IN_REQUIRED");
    if(path===root+"/auth/step-up/challenge"){
      assert.equal(auth,"Bearer fixture-account-token");
      if(input.method==="SMS")return output(422,"STEP_UP_METHOD_UNAVAILABLE");
      assert.deepEqual(input,{method:"EMAIL"});
      return output(202,{challenge_id:uuid(829),channel:"EMAIL",destination_hint:"a***@example.test",expires_at:"2035-01-01T00:00:00Z"});
    }
    if (path === root + "/auth/step-up"){
      if(input.method==="EMAIL"){
        assert.equal(input.challenge_id,uuid(829));
        if(input.code!=="123456")return output(422,"INVALID_VERIFICATION_CODE");
      }else assert.equal(input.challenge_id,undefined);
      return output(200, { verified: input.code === "123456" });
    }
    if (path === root + "/auth/identities/login") {
      return output(202, { challenge_id: challengeId, channel: "EMAIL", expires_at: "2035-01-01T00:00:00Z" });
    }
    if (path === root + "/auth/identities/verify") {
      assert.equal(input.consent, true);
      if (input.challenge_id === challengeId) return output(200, { status: "MFA_REQUIRED", mfa_token: "fixture-link", methods: ["EMAIL", "RECOVERY_CODE"] });
      assert.equal(input.method, "EMAIL");
      assert.equal(input.mfa_token, "fixture-link");
      if (input.code !== "123456") return output(422, "INVALID_CODE");
      return output(200, { status: "LINKED" });
    }
    if (path === root + "/me/ownesto-id") return output(200,{
      product:"property-operations",status:"ASSIGNED",ownesto_id:"AB2DE3GH45",can_link:true,
    });
    if(path===root+"/account-links")return output(200,[]);
    if(path===root+"/link-requests"){
      assert.equal(auth,"Bearer fixture-account-token");
      const item={id:uuid(72),product:"marketplace",ownesto_id:"BV2ME3QA45",masked_name:"A***",
        scopes:["identity.status"],direction:"INCOMING",state:"PENDING",purpose:"Use the same verification status",
        version:3,consent_hash:"a".repeat(64),lookup_kind:"OWNESTO_ID",
        created_at:"2026-03-04T11:00:00Z",expires_at:"2035-01-30T12:00:00Z"};
      return output(200,[item,{...item,id:uuid(73),expires_at:"2026-03-04T11:10:00Z",purpose:"Expired request"}]);
    }
    if(path==="/api/v1/business/organisation"){
      assert.equal(auth,"Bearer fixture-company-token");
      return output(200,{organisation_id:uuid(101),registration_number:"RC-3322",state:"ACTIVE"});
    }
    if(path.startsWith(root+"/property-claims")||path.endsWith("/sold-claims")){
      assert.equal(auth,"Bearer fixture-account-token");
      const at="2026-03-04T11:00:00Z";
      const item={id:uuid(156),title:"Palm Court",place:"Lekki, Lagos",is_unit:true,buyer_name:"Ada Okeke",buyer_kind:"PERSON",
        share_bps:5000,title_state:"PENDING",missing:["OTHER_BUYERS"],facts:{payment:"PENDING",registration:"PENDING",possession:"PENDING"},
        state:"REQUESTED",workspace_id:home,origin:"OWNER",version:2,notice:"Review required",statement:"",evidence:[],contested:false,
        reason_code:"",decision_reason:"",next_actions:["confirm","correct","withdraw"],updated_at:at,expires_at:"2035-02-01T10:00:00Z"};
      const company={...item,id:uuid(157),title:"Iroko office",buyer_name:"Iroko Estates",buyer_kind:"COMPANY",workspace_id:companyA,origin:"BUSINESS"};
      if(path.endsWith("/sold-claims"))return output(200,{items:[]});
      if(path.endsWith("/candidates"))return output(200,{waiting_at_marketplace:1,items:[
        {...item,title:"Garden apartment",candidate_ref:uuid(158),consent_ref:uuid(159),expected_version:5,registration_number:"",joint:true,closed_at:at},
        {...company,title:"Iroko annex",candidate_ref:uuid(160),consent_ref:uuid(161),expected_version:4,registration_number:"RC 3322",joint:true,closed_at:at},
        {...company,title:"Unrelated annex",candidate_ref:uuid(162),consent_ref:uuid(163),expected_version:4,registration_number:"RC 9999",joint:true,closed_at:at}]});
      if(req.method!=="GET")return output(503,"DEPENDENCY_UNAVAILABLE");
      if(path.endsWith("/"+item.id))return output(200,item);
      if(path.endsWith("/"+company.id))return output(200,company);
      return output(200,{items:[item,company]});
    }
    if (path === root + "/account") return output(200, { id: account, version: 1, state: "ACTIVE", origins: ["OWNER", "BUSINESS"] });
    if (path === root + "/companies" && req.method === "POST") {
      const key = req.headers["idempotency-key"];
      assert.deepEqual(Object.keys(input), ["name"]);
      assert.match(key, /^[a-f0-9-]{36}$/);
      const previous = fixtureCompanyRequests.get(input.name);
      if (!previous) {
        fixtureCompanyRequests.set(input.name, key);
        return output(503, "DEPENDENCY_UNAVAILABLE");
      }
      assert.equal(key, previous);
      fixtureCompanyRequests.delete(input.name);
      return output(201, { organisation_id: uuid(900), organisation_state: "DRAFT" });
    }
    if (path === root + "/workspaces" && req.method==="GET") {
      assert.equal(auth, "Bearer fixture-account-token");
      const after=url.searchParams.get("after");
      if (!after) return output(200,{items:[workspaces[0]],next_cursor:home});
      assert.equal(after,home);
      return output(200,{items:workspaces.slice(1),next_cursor:null});
    }
    if (path === root + "/workspaces/origins") return output(200, {
      items: workspaces.map((item, index) => ({
        origin: index === 0 ? "OWNER" : "BUSINESS", ...(index ? { organisation_id: uuid(100 + index) } : {}),
        workspace_id: item.id, name: item.name, role: item.role, verified: true,
      })),
    });
    const selection = /\/workspaces\/([^/]+)\/switch$/.exec(path)?.[1];
    if (selection) {
      assert.equal(auth, "Bearer fixture-account-token");
      const workspace = workspaces.find((item) => item.id === selection);
      return workspace ? output(200, { workspace, session_id: sessionId, access_token_expires_at: tokens.access_token_expires_at, access_token: scoped(`scope-${selection}`) }) : output(404, "NOT_FOUND");
    }
    const selected = /\/workspaces\/([^/]+)\/properties$/.exec(path)?.[1];
    if (selected) {
      assert.equal(auth, `Bearer scope-${selected}`);
      return output(200, { items: [{ id: selected === companyA ? propertyA : propertyB, state: "DRAFT", version: 1 }] });
    }
    if(path===root+"/properties/"+propertyA){
      assert.equal(auth,"Bearer scope-"+companyA);
      return output(200,{id:propertyA,state:"DRAFT",version:1});
    }
    const stock="/api/v1/business/properties",flats="/api/v1/business/units",stockId=uuid(4300),flatId=uuid(4301);
    const tower={id:stockId,kind:"PROPERTY",name:"Marina Tower",code:"MARINA",organisation_id:uuid(101),property_id:stockId,branch_id:uuid(491),currency:"NGN",timezone:"Africa/Lagos",state:"ACTIVE",version:2,tree_version:3,verification:{status:"VERIFIED"},attributes:{city:"Lagos"},parents:[]};
    if([stock,stock+"/"+stockId,stock+"/"+stockId+"/units",flats,flats+"/"+flatId,"/api/v1/business/inventory-nodes/"+flatId+"/history"].includes(path)){
     assert.equal(auth,"Bearer fixture-company-token");
     if(path===stock+"/"+stockId)return output(200,tower);
     if(path===flats+"/"+flatId){
      if(req.method==="PATCH"){
       assert(req.headers["idempotency-key"]);
       assert.equal(input.version,state.flat.version);
       assert.equal(input.attributes,undefined);
       state.flat={...state.flat,name:input.name,code:input.code,version:input.version+1};
      }
      return output(200,state.flat);
     }
     if(req.method==="POST"){
      assert.equal(input.parent_id,stockId);assert(req.headers["idempotency-key"]);
      state.flat={...tower,...input,id:flatId,kind:"UNIT",state:"DRAFT",version:1,parents:[{edge_id:uuid(4302),parent_id:stockId,relation:"CONTAINS"}]};
      return output(201,state.flat);
     }
     const offset=Number(url.searchParams.get("offset"));
     const rows=path.endsWith("history")?[{id:uuid(4303),actor_id:uuid(380),created_at:"2026-03-01T10:00:00Z",operation:"UPDATED"}]:
      [path===stock?tower:state.flat].filter(n=>n&&(!url.searchParams.get("state")||url.searchParams.get("state")===n.state)&&n.name.includes(url.searchParams.get("q")||""));
     return output(200,{items:offset?[]:rows,limit:20,offset});
    }
    if(path==="/api/v1/business/parcels"||path==="/api/v1/business/developments"){
     assert.equal(auth,"Bearer fixture-company-token");
     const land=path.endsWith("parcels"),offset=Number(url.searchParams.get("offset"));
     return output(200,{items:offset?[]:[{organisation_id:uuid(101),id:uuid(land?4120:4121),name:land?"Orchid plot":"Eko Gardens",kind:land?"PARCEL":"DEVELOPMENT"}],limit:20,offset});
    }
    const offerRoot=root+"/business/"+(path.includes("development-offers")?"development-offers":"market-offers");
    if(path===offerRoot||path.startsWith(offerRoot+"/")){
     assert.equal(auth,"Bearer scope-"+companyA);
     const items=chatState.offers??=[];
     const row=items.find(r=>path.startsWith(offerRoot+"/"+r.id));
     const place=row?.scope_id??input.scope_id??url.searchParams.get("scope_id");
     const kind=place===uuid(4120)?"PARCEL":place===uuid(4121)?"DEVELOPMENT":"PROPERTY";
     assert.equal(offerRoot.endsWith("development-offers"),kind==="DEVELOPMENT");
     if(kind==="PROPERTY")res.setHeader("X-Canonical-Property-ID",propertyA);
     if(req.method==="GET"&&row)return output(200,{record:row,history:[]});
     const source=kind==="PROPERTY"?uuid(981):place;
     if(req.method==="GET")return output(200,{items:items.filter(i=>i.scope_id===source),limit:20,offset:0});
     assert.ok(req.headers["idempotency-key"]);
     if(row){
      assert.equal(input.version,row.version);
      assert.ok(["SUBMIT","WITHDRAW"].includes(input.action));
      if(input.action==="SUBMIT"){assert.equal(input.attributes.media.length,1);assert.equal(input.attributes.terms,undefined);}
      Object.assign(row.attributes,input.attributes);
      row.state=input.action==="SUBMIT"?"IN_REVIEW":"WITHDRAWN";row.version++;return output(200,row);
     }
     if(kind==="PROPERTY")assert.equal(input.scope_id,propertyA);
     assert.equal(input.amount_minor,3500099);
     const draft={...input,scope_kind:kind,scope_id:source,property_id:kind==="PROPERTY"?source:null,id:uuid(4130+items.length),version:1,state:"DRAFT",last_actor_id:uuid(380),created_at:"2026-03-01T10:00:00Z"};
     items.push(draft);return output(201,draft);
    }
    const graphPath=root+"/business/inventory-nodes/"+propertyA+"/";
    const placePath=root+"/business/properties/"+propertyA;
    if(path.startsWith(graphPath)||path===placePath||path.startsWith(placePath+"/")&&!path.includes("/passport")){
      assert.equal(auth,"Bearer scope-"+companyA);
      const q=url.searchParams.get("q");
      res.setHeader("X-Canonical-Property-Id",q==="wrong scope"?propertyB:propertyA);
      const place={id:uuid(981),kind:"PROPERTY",name:"Marina Tower",version:1,state:"ACTIVE"};
      if(path===placePath)return output(200,place);
      if(path===graphPath+"summary")return output(200,{root_id:place.id,visible_count:65,counts_by_kind:{PROPERTY:1,UNIT:64},active_counts_by_kind:{PROPERTY:1,UNIT:60},counts_by_state:{ACTIVE:61,DRAFT:4}});
      const offset=Number(url.searchParams.get("offset")),limit=Number(url.searchParams.get("limit"));
      assert.equal(limit,50);
      if(path===graphPath+"hierarchy")return output(200,{root_id:place.id,limit,offset,items:[place,...Array.from({length:64},(_,i)=>({id:uuid(6500+i),kind:"UNIT",name:"Suite "+(i+1),version:1,state:i<60?"ACTIVE":"DRAFT",parent_id:place.id}))].slice(offset,offset+limit)});
      const kind={units:"UNIT",rooms:"ROOM","room-types":"ROOM_TYPE",facilities:"FACILITY"}[path.split("/").at(-1)];
      assert.ok(kind);
      const matches=[{id:uuid(6500),kind,property_id:place.id,name:"West "+kind,version:1,branch_id:uuid(6240),state:"ACTIVE"}].filter(v=>(!q||v.name.includes(q))&&(!url.searchParams.has("state")||url.searchParams.get("state")===v.state));
      return output(200,{items:matches.slice(offset,offset+limit),limit,offset});
    }
    if(path==="/api/v1/owner/account/status"){
      assert.equal(auth,"Bearer fixture-owner-token");
      return output(200,{account_id:uuid(811),status:"ACTIVE",identity_verification_status:"PENDING",
        activation_rule:"EMAIL_OR_PHONE",policy_version:"owner-v1",identity_verification_expires_at:null,closure_effective_at:null,
        gates:[{action:"LISTING_PUBLISH",allowed:false,missing:["IDENTITY_VERIFIED"]},{action:"PAYOUT",allowed:true,missing:[]}]});
    }
    if(path.startsWith("/api/v1/owner/privacy/")){
     assert.equal(auth,"Bearer fixture-owner-token");
     const list=rows=>{res.writeHead(200,{"Content-Type":"application/json"});return res.end(JSON.stringify({data:rows,page:{has_more:false,next_cursor:null}}));};
     if(req.method!=="GET")assert.ok(req.headers["idempotency-key"]);
     if(path.endsWith("/consents")){
       const choices=state.privacyChoices??={};
       if(req.method==="GET")return list(Object.values(choices));
       assert.equal(input.policy_version,"fixture-v1");
       return output(200,choices[input.purpose]={...input,decided_at:new Date().toISOString()});
     }
     if(path.endsWith("/requests")){
       if(req.method==="GET")return list(state.privacyRequest?[state.privacyRequest]:[]);
       return output(201,state.privacyRequest={...input,id:uuid(9341),status:"SUBMITTED",created_at:new Date().toISOString(),due_at:"2035-09-10T09:30:00Z",version:1,retained_categories:[]});
     }
     const v=state.privacyRequest;
     if(!v)return output(404,"NOT_FOUND");
     if(path.endsWith("/"+v.id+"/verify")){
       assert.equal(v.status,"SUBMITTED");
       v.version++;v.verified_at=new Date().toISOString();v.status="VERIFIED_REQUESTER";
     }
     return output(200,v);
    }
    if(path.startsWith("/api/v1/owner/profile")){
      assert.equal(auth,"Bearer fixture-owner-token");
      const profile=state.profile??={account_id:uuid(811),display_name:"Ada Okafor",preferred_name:null,bio:null,avatar_media_id:null,
       public_profile:false,languages:[],timezone:"Africa/Lagos",accessibility_needs:[],preferred_channel:"PUSH",marketing_opt_in:false,version:0,updated_at:new Date().toISOString()};
      const contacts=state.privateContacts??=[];
      if(req.method!=="GET")assert.ok(req.headers["idempotency-key"]);
      if(path.endsWith("/profile")){
       if(req.method==="PATCH"){
         if(req.headers["if-match"]!=='"'+profile.version+'"')return output(409,"VERSION_CONFLICT");
         if(input.preferred_name==="Concurrent edit"){profile.version++;profile.preferred_name="Other device";return output(409,"VERSION_CONFLICT");}
         Object.assign(profile,input);profile.version++;
       }
       return output(200,profile);
      }
      if(req.method==="GET")return output(200,contacts);
      if(req.method==="DELETE"){
        const index=contacts.findIndex(c=>path.endsWith("/"+c.id));
        if(index<0)return output(404,"NOT_FOUND");
        const [item]=contacts.splice(index,1);
        return output(200,{removed:true,id:item.id});
      }
      const contact={...input,id:uuid(4000+ ++sequence),verified:false,verified_at:null,created_at:new Date().toISOString(),email:input.email?.toLowerCase()??null};
      contacts.push(contact);
      return output(201,contact);
    }
    if(path==="/api/v1/owner/me"){
      assert.equal(auth,"Bearer fixture-owner-token");
      return output(200,{display_name:"Ada Okafor",email:"ada@example.test",email_verified:true,phone_verified:false});
    }
    if(path==="/api/v1/notifications/preferences"){
      assert.equal(auth,"Bearer fixture-owner-token");
      const defaults=["ACCOUNT","TRANSACTIONAL","ACTIVITY"].flatMap(category=>
        ["PUSH","EMAIL","SMS"].map(channel=>({category,channel,enabled:true})));
      if(req.method==="PUT"){
        assert.ok(input.preferences.every(p=>p.category!=="SECURITY"&&p.channel!=="WHATSAPP"));
        state.preferences=input;
      }
      return output(200,{...(state.preferences??{preferences:defaults,quiet_hours:null}),always_on_categories:["SECURITY"]});
    }
    if(path.startsWith("/api/v1/owner/me/")){
      assert.equal(auth,"Bearer fixture-owner-token");
      const action=path.slice("/api/v1/owner/me/".length);
      const time="2026-03-16T08:30:00Z";
      const other={session_id:uuid(991),current:false,device_id:uuid(992),device_name:"Travel phone",
        device_platform:"ANDROID",auth_method:"EMAIL_OTP",mfa_method:"TOTP",
        ip_address:"192.0.2.1",user_agent:"private-test-agent",created_at:time,last_refreshed_at:time,expires_at:"2035-02-01T10:00:00Z"};
      const saved={device_id:uuid(992),name:"Travel phone",platform:"ANDROID",trusted:authDevice.trusted===true,
        first_seen_at:time,last_seen_at:time,last_ip:"192.0.2.1"};
      if(action==="sessions")return output(200,[{...other,session_id:sessionId,device_id:uuid(990),device_name:"Current browser",current:true},
        ...(!authDevice.ended?[other]:[])]);
      if(action==="devices")return output(200,[{...saved,device_id:uuid(990),name:"Current browser",trusted:true},...(!authDevice.removed?[saved]:[])]);
      if(action==="mfa")return output(200,{totp_enabled:true,recovery_codes_remaining:7,fallback_methods:["EMAIL"]});
      if(action==="security-events"){
        const more=!url.searchParams.has("cursor");
        res.writeHead(200,{"Content-Type":"application/json"});
        return res.end(JSON.stringify({data:[{event_id:uuid(993),event_type:more?"DEVICE_TRUSTED":"SESSION_REVOKED",
          occurred_at:time,metadata:{unrelated:"private-info"}}],page:{has_more:more,next_cursor:more?"earlier":null}}));
      }
      if(req.method==="DELETE"&&action==="sessions/"+uuid(991)){authDevice.ended=true;return output(204);}
      if(req.method==="DELETE"&&action==="devices/"+uuid(992)){authDevice.removed=true;return output(204);}
      if(req.method==="POST"&&action==="devices/"+uuid(992)+"/trust"){
        authDevice.trusted=true;return output(200,{...saved,trusted:true,trusted_at:time});
      }
    }
    if(path.startsWith("/api/v1/notifications/push-endpoints")){
      assert.equal(auth,"Bearer fixture-owner-token");
      if(req.method==="DELETE"){
        assert.equal(path,"/api/v1/notifications/push-endpoints/"+uuid(995));
        state.pushRemoved=true;
        return output(204);
      }
      assert.equal(req.method,"GET");
      return output(200,state.pushRemoved?[]:[{endpoint_id:uuid(995),provider:"FCM",status:"ACTIVE",platform:"ANDROID",
        token_suffix:"secret",device_id:"private-device",app_version:"1.3.2",
        created_at:"2026-03-16T08:00:00Z",last_seen_at:"2026-03-16T08:30:00Z"}]);
    }
    if (path === "/api/v1/owner/verification" || path.startsWith("/api/v1/verification/cases")) {
      assert.equal(auth, "Bearer fixture-owner-token");
      assert.equal(req.method, "GET");
      const time = "2026-03-16T08:30:00Z";
      const item = {verification_id: uuid(996), verification_type:"IDENTITY", status:"VERIFIED", created_at:time,
        updated_at:time, decision_basis:"DOCUMENT_REVIEW", decided_at:time};
      if (path === "/api/v1/verification/cases/"+uuid(996)) return output(200,item);
      if (path === "/api/v1/verification/cases/"+uuid(997)) return output(200,item);
      assert.equal(url.searchParams.get("limit"), "20");
      const type = url.searchParams.get("verification_type");
      const later = url.searchParams.get("cursor")==="second";
      const more = !type && !later && path === "/api/v1/verification/cases";
      const older = {...item, verification_id:uuid(997), status:"EXPIRED"};
      const records = later ? [older] : type && type!=="IDENTITY" && type!=="BUSINESS" ? [] : [item];
      res.writeHead(200, {"Content-Type":"application/json"});
      return res.end(JSON.stringify({data:records,page:{has_more:more,next_cursor:more?"second":null}}));
    }
    const desk=root+"/business/stay-desk/requests";
    if(path===desk||path.startsWith(desk+"/")){
      assert.equal(auth,"Bearer scope-"+companyA);
      res.setHeader("X-Canonical-Property-ID",propertyA);
      const current=state.ticket??={id:uuid(7860),property_id:uuid(981),reservation_id:uuid(7861),kind:"CHANGE_DATES",state:"OPEN",statement:"Stay until Friday",created_at:"2026-03-05T13:30:00Z",version:1,details:{date_from:"2026-03-12",date_to:"2026-03-13"},answer:"",outcome_reference:""};
      if(path===desk){
        assert.equal(url.searchParams.get("property_id"),propertyA);
        assert.equal(url.searchParams.get("limit"),"20");
        return output(200,{items:url.searchParams.has("view")||current.state!=="DECLINED"?[current]:[],limit:20,offset:0});
      }
      assert.equal(path,desk+"/"+current.id+"/answer");
      assert.ok(req.headers["idempotency-key"]);
      assert.equal(input.version,current.version);
      if(input.state==="DONE")return output(409,"OUTCOME_NOT_RECORDED");
      return output(200,state.ticket={...current,...input,version:current.version+1});
    }
    if(path===root+"/workspaces/"+companyA+"/properties/origins"){
      assert.equal(auth,"Bearer scope-"+companyA);
      return output(200,{items:[{origin:"BUSINESS",source_property_id:uuid(981),property_id:propertyA,name:"Marina Tower"}]});
    }
    const enterprise=path.startsWith("/api/v1/business/"),site=enterprise?uuid(981):uuid(811);
    if(path==="/api/v1/business/properties/"+site){
      assert.equal(auth,"Bearer fixture-company-token");
      return output(200,{id:site,organisation_id:uuid(101),kind:"PROPERTY",state:"ACTIVE",currency:"NGN",version:5});
    }
    if(path==="/api/v1/owner/properties/"+site+"/ownership"){
      assert.equal(auth,"Bearer fixture-owner-token");
      return output(200,{property_id:site,primary:{is_primary:true,version:4,status:"VERIFIED"}});
    }
    const supplyRoot="/api/v1/"+(enterprise?"business":"owner")+"/supply/";
    if(path.startsWith(supplyRoot)){
      assert.equal(auth,enterprise?"Bearer fixture-company-token":"Bearer fixture-owner-token");
      const item=path.slice(supplyRoot.length),kind=url.searchParams.get("kind"),ref=uuid(980);
      const entry={id:uuid(982),title:"Portland cement",version:2,region:"LAGOS",unit:"BAG",currency:"NGN",listing_modes:["READY_STOCK"],
       variants:[{id:uuid(983),label:"50 kg",price_minor:850000,in_stock:true}],description:"For foundations and structural work",delivery_terms:"Gate delivery",warranty_terms:"Keep dry"};
      if(item==="catalogue"){
        assert.equal(url.searchParams.get("property_id"),site);
        if(kind==="wholesale"){
          assert.ok(enterprise);
          return output(200,{items:[{wholesale_price_book_id:uuid(984),title:"Cement by pallet",listing_id:entry.id,listing_version:2,unit:"BAG",
            currency:"NGN",variant_id:uuid(983),minimum_quantity:"12",tiers:[{unit_price_minor:830000}]}]});
        }
        if(kind==="services")return output(200,{items:[{id:uuid(985),name:"Drainage inspection",version:3,scope:"Check downpipes",property_type:["APARTMENT"],service_areas:["LAGOS"],price_model:"QUOTE",currency:"NGN",rate_minor:0}]});
        if(kind==="equipment")return output(200,{items:[{id:uuid(986),title:"Plate compactor",version:1,region:"LAGOS",inspected_until:"2035-09-10T08:30:00Z",
         terms:{rate_minor:1200000,deposit_minor:400000,minimum_units:1,maximum_units:5,currency:"NGN",rate_unit:"DAY",collection_terms:"Return to depot"}}]});
        if(kind==="vendors")return output(200,{items:[{product_id:uuid(982),title:entry.title,vendor_ref:"e".repeat(64),version:2,region:"LAGOS"}]});
        return output(200,{items:[entry]});
      }
      for(const testId of [970,971,972,973]){
       const command=uuid(testId),base="orders/"+command,scheduled=testId===971;
       if(item!==base&&!item.startsWith(base+"/"))continue;
       const order=chatState[command]??={id:command,action:"SUPPLY_SERVICE",version:2,direct:testId!==972,property_id:site,digest:"c".repeat(64),state:"ACCEPTED",
         terms:{scope:"Inspect kitchen plumbing",property_type:"APARTMENT",region:"LAGOS",listing_id:uuid(928),listing_version:1,source_version:4,
          deadline:"2035-09-10T08:30:00Z",amount_minor:580000,currency:"NGN"},
         provider:{booking_id:uuid(974),id:uuid(975),version:3,source_digest:"c".repeat(64),command_id:command,state:"ACCEPTED"}};
       if(item===base)return output(200,order);
       if(item===base+"/handover"){
        assert.equal(input.version,order.version);assert.equal(input.digest,order.digest);
        if(input.action==="GRANT")order.handover={...input.target,expires_at:input.target.expires_at.replace(".000Z","Z")};
        else{assert.deepEqual(input.target,order.handover);delete order.handover;}
        order.version++;return output(200,order);
       }
       const visit=chatState["visit"+command]??={booking_id:uuid(974),request_id:uuid(975),source_digest:order.digest,
        command_id:command,version:4,state:scheduled?"SCHEDULED":"SUBMITTED",before_count:scheduled?0:1,after_count:scheduled?0:1,
        starts_at:scheduled?"2035-09-10T08:30:00Z":"2026-03-01T10:00:00Z",ends_at:scheduled?"2035-09-10T09:30:00Z":"2026-03-01T11:00:00Z",
        ...(!scheduled&&{report_digest:"d".repeat(64),report_detail:"Supply pipe inspected and replaced"})};
       if(req.method==="GET"&&item===base+"/visit")return output(200,visit);
       if(item===base+"/visit/evidence"){
        assert.equal(input.index,0);assert.equal(input.report_digest,visit.report_digest);
        return output(200,{url:testId===973?"http://files.example.test/insecure":"https://files.example.test/restricted",expires_at:"2035-09-10T09:30:00Z"});
       }
       if(item===base+"/visit/feedback"){
        const rows=chatState["history"+command]??=[];
        if(req.method==="GET")return output(200,{...visit,items:rows});
        assert.equal(input.report_digest,visit.report_digest);assert.equal(input.version,visit.version);
        if(input.kind==="REVIEW"){assert.equal(input.dimensions.quality,5);assert.equal(input.independent,true);}
        const row={kind:input.kind,state:input.kind==="COMPLAINT"?"CLEARED":"PENDING",reason:input.reason,id:uuid(992+rows.length),
         created_at:new Date().toISOString(),parent_id:input.parent_id};
        rows.push(row);
        return output(202,{...visit,items:[row]});
       }
       assert.equal(item,base+"/visit");assert.equal(input.version,visit.version);
       if(input.action==="AUTHORIZE")assert.match(input.code,/^[0-9a-f]{16}$/);
       if(["ACCEPT","REWORK"].includes(input.action))assert.equal(input.report_digest,visit.report_digest);
       visit.state={AUTHORIZE:"SCHEDULED",REVOKE:"SCHEDULED",ACCEPT:"COMPLETED",REWORK:"REWORK"}[input.action];
       visit.version++;order.version++;
       return output(200,{id:visit.booking_id,state:visit.state,version:visit.version});
      }
      if(item.startsWith("rfqs")){
       const key="requests"+site,request=uuid(941),read="rfqs/"+request,previous=chatState[key];
       if(req.method==="POST")assert.ok(req.headers["idempotency-key"]);
       if(item==="rfqs"&&req.method==="GET"){
        assert.ok(enterprise);assert.equal(url.searchParams.get("property_id"),site);
        return output(200,{items:previous?[previous]:[]});
       }
       if(item==="rfqs"){
        assert.equal(input.property_id,site);assert.equal(input.source_version,enterprise?5:4);
        const zero=null; // ids.ID emits null for absent personal budget and organisation.
        if(enterprise){assert.ok(input.budget_id);assert.ok(input.budget_line_no);}
        const grant={budget_id:zero,budget_line_no:0,...input,id:request,digest:"f".repeat(64),organisation_id:enterprise?uuid(101):zero,
         owner_account_id:enterprise?undefined:uuid(811),lines:input.lines.map((l,i)=>({...l,id:uuid(942+i)}))};
        return output(201,chatState[key]={grant,version:1,state:"PROPOSED"});
       }
       if(!previous||!item.startsWith(read))return output(404,"UNKNOWN_REQUEST");
       if(item===read)return output(200,previous);
       assert.equal(input.version,previous.version);
       const g=previous.grant,l=g.lines[0];
       if(item===read+(enterprise?"/approve":"/authorize")){
        assert.equal(input.digest,g.digest);assert.equal(!!input.approval_id,enterprise);
        previous.state="APPROVED";previous.version++;
        return output(200,previous);
       }
       assert.equal(item,read+"/reconcile");
       assert.notEqual(previous.state,"PROPOSED");
       previous.state="PUBLISHED";previous.version++;
       previous.observed_at=new Date().toISOString();
       previous.supplier={request_id:g.id,source_digest:g.digest,state:"OPEN",version:2,committed_minor:0,
        offers:[{rfq:{request_id:g.id,line_id:l.id,request_version:2,bid_id:uuid(954),bid_version:1,offer_digest:"b".repeat(64)},
        product_id:uuid(955),product_version:7,variant_id:uuid(956),seller_id:g.invite[0],brand:l.allowed_brands[0]||"Lagos",grade:l.allowed_grades[0]||"A",
        quantity:l.quantity,unit:l.unit,unit_minor:600000,shipping_per_unit_minor:25000,tax_per_unit_minor:45100,lead_days:1,warranty:"Replace damaged packages",
        terms:"Delivery to the property gate",due_at:l.due_at,expires_at:g.deadline}]};
       return output(200,previous);
      }
      const saved=chatState[site];
      if(req.method==="GET"&&!item.includes("/")){
        assert.equal(url.searchParams.get("property_id"),site);
        const items=saved&&item==="orders"?[saved]:[];
        return output(200,enterprise?{items}:items);
      }
      if(req.method==="POST")assert.ok(req.headers["idempotency-key"]);
      if(item===(enterprise?"purchase-requests":"orders")){
        assert.equal(input.property_id,site);
        assert.equal(input.terms.source_version,enterprise?5:4);
        if(enterprise){assert.ok(input.budget_id);assert.ok(input.budget_line_no);}
        if(input.terms.rfq){
          assert.equal(input.terms.rfq.bid_id,uuid(954));assert.equal(input.terms.rfq.offer_digest,"b".repeat(64));
          assert.equal(input.terms.goods_tax_minor,112750);assert.equal(input.terms.amount_minor,1675250);
        }
        const result={...input,version:1,state:"PENDING",id:ref,digest:"c".repeat(64),direct:true};
        if(input.action==="SUPPLY_RETURN"){
          assert.equal(input.terms.listing_version,4);assert.equal(input.terms.original_command_id,ref);
          assert.equal(input.terms.delivery_digest,"d".repeat(64));assert.equal(input.terms.amount_minor,0);
          result.id=uuid(987);
        }
        return output(201,chatState[site]=result);
      }
      if(!saved)return output(404,"UNKNOWN_SUPPLY");
      const read="orders/"+saved.id;
      if(item===read)return output(200,saved);
      if(item===read+"/payment")return output(200,saved.payment);
      assert.equal(input.version,saved.version);
      if(item===read+"/reconcile"){
       const provider={source_digest:saved.digest,command_id:ref,id:uuid(988),version:3,state:"DISPATCHED",
         deliveries:[{id:uuid(989),reference:"LG-224",quantity:"2",digest:"d".repeat(64),dispatched_at:"2026-03-01T10:00:00Z"}]};
       if(saved.pending?.action==="ACCEPT"){
         provider.version=4;provider.state="ACCEPTED";provider.deliveries[0].decision="ACCEPT";delete saved.pending;
       }
       saved.provider=provider;saved.state=provider.state;saved.observed_at=new Date().toISOString();
      }else if(item===read+(enterprise?"/approve":"/authorize")){
       if(input.action==="AUTHORIZE"){
        assert.equal(input.digest,saved.digest);saved.state="AUTHORIZED";
       }else{
        assert.equal(input.action,"ACCEPT");assert.equal(input.digest,"d".repeat(64));
        saved.pending={action:input.action};
       }
      }else return output(404,"INVALID_ACTION");
      saved.version++;
      return output(200,saved);
    }
    const mailbox=root+"/workspaces/"+home;
    if(["customer-access","customer-files","financing-statuses","remedies"].includes(path.slice(mailbox.length+1).split("/")[0])&&path.startsWith(mailbox+"/")){
      assert.equal(auth,"Bearer scope-"+home);
      const stamp="2026-03-05T13:30:00Z";
      const base={property_id:uuid(811),record_id:uuid(815),source_domain:"individual-owner",kind:"tenancy"};
      const [group,key,step]=path.slice(mailbox.length+1).split("/");
      const r=chatState.holder??={passes:[],files:[],remedy:{...base,id:uuid(9823),title:"Lift service",reason:"SERVICE_FAILED",wanted:"COMPENSATION",
        statement:"The lift was unavailable",facts_support_it:false,facts:{},state:"ASKED",answer:"",reference:"",answer_by:"2031-02-01T10:00:00Z",version:1,updated_at:stamp,history:[]}};
      if(req.method==="GET"){
        if(key){assert.equal(key,r.passes[0].id);return output(200,r.passes[0]);}
        if(url.searchParams.get("property_id")!==uuid(811))return output(200,{items:r.passes});
        return output(200,{items:group==="customer-access"?r.passes:group==="customer-files"?r.files:group==="remedies"?[r.remedy]:
          [{...base,request_id:uuid(9824),status:"MET",updated_at:stamp}]});
      }
      assert.ok(req.headers["idempotency-key"]);
      if(group==="customer-access"&&!key){
        assert.equal(input.property_id,base.property_id);assert.equal(input.record_id,base.record_id);
        const {code,...body}=input;
        r.passes=[{...base,...body,title:"Acacia Court",id:uuid(9821),created_at:stamp,state:"NOT_YET",version:1,has_code:!!code,reset_due:false,history:[]}];
        return output(201,r.passes[0]);
      }
      if(group==="customer-access"){
        const a=r.passes[0];assert.equal(key,a.id);assert.equal(step,"steps");assert.equal(input.version,a.version);
        if(input.action==="REVOKE")return output(409,"REPLACEMENT_REQUIRED");
        a.version++;a.history.push({by:"HOLDER",action:input.action,note:input.note,at:stamp});return output(200,a);
      }
      if(group==="customer-files"&&!key){
        assert.ok(input.media_id);assert.equal(input.property_id,base.property_id);
        r.files=[{...input,id:uuid(9822),deal:base,reads:0,created_at:stamp}];return output(201,r.files[0]);
      }
      if(group==="customer-files"){
        assert.equal(key,r.files[0].id);assert.equal(step,"withdraw");r.files[0].withdrawn_at=stamp;return output(200,r.files[0]);
      }
      assert.equal(group,"remedies");assert.equal(key,r.remedy.id);assert.equal(input.version,r.remedy.version);
      Object.assign(r.remedy,{version:input.version+1,answer:input.note,state:input.action==="OFFER"?"OFFERED":"REFUSED",amount_minor:input.amount_minor,currency:input.currency});
      return output(200,r.remedy);
    }
    if(path==="/api/v1/media/uploads"||path==="/api/v1/media/"+uuid(9825)+"/complete"){
      assert.equal(auth,"Bearer fixture-owner-token");
      assert.ok(req.headers["idempotency-key"]);
      const media={media_id:uuid(9825),status:"READY",scan_status:"CLEAN"};
      if(path.endsWith("complete"))return output(200,media);
      assert.equal(input.access_classification,"DOMAIN_RESTRICTED");
      assert.equal(input.document_type,"SALE_EVIDENCE");
      return output(201,{media:{...media,status:"PENDING",scan_status:"PENDING"},upload:{url:"http://127.0.0.1:3106/fixture-transfer",method:"PUT"}});
    }
    if(path.startsWith(mailbox+"/works-permissions")){
      assert.equal(auth,"Bearer scope-"+home);
      const entry=chatState.works??{id:uuid(824),title:"Acacia Court",tenancy_id:uuid(825),property_id:uuid(811),source_domain:"individual-owner",
        works:"Replace the shelving in the kitchen.",state:"REQUESTED",files:1,version:1,conditions:"",created_at:"2026-03-05T13:30:00Z"};
      if(path.endsWith("works-permissions"))return output(200,{items:[entry]});
      if(path.endsWith("/files/0"))return output(200,{url:"https://files.example.test/temporary",method:"GET",expires_at:"2035-03-05T13:30:00Z"});
      assert.equal(path,mailbox+"/works-permissions/"+entry.id+"/answer");
      assert.ok(req.headers["idempotency-key"]);
      assert.equal(input.version,entry.version);
      chatState.works={...entry,state:{GRANT:"GRANTED",REFUSE:"REFUSED",REVOKE:"REVOKED"}[input.decision],version:entry.version+1,
        conditions:input.conditions,until:input.until?input.until+"T00:00:00Z":entry.until,answered_at:"2026-03-06T13:30:00Z"};
      return output(200,chatState.works);
    }
    const projects=root+"/personal/project-authorizations";
    if(path===projects||path.startsWith(projects+"/")){
      assert.equal(auth,"Bearer scope-"+home);
      res.setHeader("X-Canonical-Property-ID",uuid(813));
      const reference=projects+"/"+uuid(910);
      const base={id:uuid(910),project_id:uuid(911),contract_id:uuid(912),approval_id:uuid(913),source_domain:"individual-owner",
        contractor_account_id:uuid(914),inspector_account_id:uuid(915),currency:"NGN",scope:"Install courtyard drainage",property_id:uuid(811),budget_minor:22460050,
        expires_at:"2035-09-10T08:30:00Z",version:1,digest:"a".repeat(64),state:"PENDING"};
      const g=chatState.project||base;
      const schedule={grant:g,boq_version:2,variation:{reason:"Replace copper with PVC",previous_digest:"c".repeat(64)},digest:"b".repeat(64),
       lines:[{id:uuid(921),kind:"MATERIAL",type_id:uuid(922),specification:"PVC drainage pipes",quantity:"6",unit:"PIECE",ceiling_minor:18200000,invoice_required:true}]};
      const charges=reference+"/payments";
      if(path.startsWith(charges+"/")){
       const entry={kind:"TRADE",line_id:uuid(941),request_id:uuid(942),reference_id:uuid(943),payee_workspace_id:uuid(944),
        payee_account_id:uuid(945),category_key:"PLUMBING",amount_minor:22460050,currency:"NGN",evidence_digest:"e".repeat(64),receipt_digest:"b".repeat(64)};
       const zero="00000000-0000-0000-0000-000000000000";
       if(path===charges+"/payables")return output(200,{items:[entry]});
       if(req.method==="POST")assert.ok(req.headers["idempotency-key"]);
       if(path===charges+"/preview"){
        const {reference_id,...terms}=input;
        assert.equal(reference_id,entry.reference_id);assert.equal(input.amount_minor,1234550);
        chatState.preview={...terms,source_domain:g.source_domain,project_id:g.project_id,property_id:g.property_id,grant_id:g.id,contract_id:g.contract_id,
         sponsor_id:uuid(948),approved_payer_account_id:uuid(948),approval_id:zero,payable:entry,digest:"",schedule_digest:"b".repeat(64)};
        return output(200,{charge:chatState.preview,approval_digest:"c".repeat(64)});
       }
       if(path===charges+"/authorize"){
        assert.equal(input.charge_id,chatState.preview.charge_id);
        assert.equal(input.approval_digest,"c".repeat(64));
        assert.equal(input.amount_minor,1234550);
        chatState.charge={...chatState.preview,digest:"f".repeat(64),approval_id:input.charge_id};
        chatState.receiptPayment=undefined;
        return output(201,chatState.charge);
       }
       const charge=chatState.charge,basePath=charges+"/"+charge.charge_id;
       const receipt={intent_id:uuid(951),collection_state:"VERIFIED_SUCCESS",settlement_state:"SETTLED",funding_confirmed:true,remedy_review_required:false,
         refunded_minor:0,reversed_minor:0,refund_pending_minor:0};
       if(path===basePath)return output(200,{charge,...(chatState.receiptPayment?{payment:chatState.receiptPayment}:{state:"AUTHORIZED"})});
       if(path===basePath+"/checkout"){
        assert.equal(charge.mode,"IN_APP");assert.equal(chatState.receiptPayment,undefined);
        chatState.receiptPayment=receipt;
        if(charge.policy_version==="uncertain")return output(503,"SERVICE_UNAVAILABLE");
        return output(201,{intent_id:receipt.intent_id,wallet_id:charge.payer_wallet_id,amount_minor:charge.amount_minor,currency:"NGN",state:"PENDING",checkout_url:"https://pay.example.test/checkout"});
       }
       if(path===basePath+"/external"){
         assert.equal(charge.mode,"EXTERNAL");assert.equal(input.reference,"EXTERNAL-77");
         chatState.receiptPayment={...receipt,collection_state:"PENDING",settlement_state:"PENDING",funding_confirmed:false};
         return output(200,{state:"PENDING"});
       }
       if(path===basePath+"/allocate"){
         chatState.receiptPayment={...receipt,allocation:{allocation_id:uuid(954),quote_id:charge.charge_id,intent_id:receipt.intent_id,policy_id:charge.policy_id,
          version:1,lines:[{line_id:uuid(955),authority_id:charge.charge_id,component_ref:"payee",kind:"BENEFICIARY",amount_minor:charge.amount_minor-charge.tax_minor-charge.fee_minor,released_minor:0}]}};
         return output(200,chatState.receiptPayment);
       }
       if(path===basePath+"/release"){
         const l=chatState.receiptPayment.allocation.lines[0];assert.equal(l.released_minor,0);l.released_minor=l.amount_minor;
         return output(200,chatState.receiptPayment);
       }
       if(path===basePath+"/refunds/"+uuid(956))return output(200,{refund_id:uuid(956),case_id:uuid(957),amount_minor:50000,currency:"NGN",state:"PENDING",receipt:{...receipt,refund_pending_minor:50000}});
       return output(404,"NOT_FOUND");
      }
      if(path.startsWith(reference+"/handover")){
        const route=reference+"/handover",stamp="2026-03-05T13:30:00Z";
        const handover={id:uuid(928),contractor_account_id:g.contractor_account_id,inspector_account_id:g.inspector_account_id,
          version:3,digest:"f".repeat(64),state:"APPROVED",summary:"Drainage and inspection chambers installed",finding:"Runoff test passed",
          outcome:{digest:"e".repeat(64),currency:"NGN",supply_total_minor:17700000,grant_id:g.id,contract_id:g.contract_id,schedule_digest:schedule.digest,
          lines:[{line_id:uuid(921),request_id:uuid(923),amount_minor:15700000,evidence_digest:"1".repeat(64),received_orders:1,consumed:"6",waste:"0",loss:"0",returned:"0"},
            {line_id:uuid(925),request_id:uuid(926),amount_minor:2000000,evidence_digest:"2".repeat(64),booking_id:uuid(927),
             workmanship:{warranty_id:uuid(929),booking_id:uuid(927),terms:"Pipe joints covered for a year",starts_at:stamp,ends_at:"2027-03-05T13:30:00Z"}}]}};
        if(req.method==="POST"&&path!==route+"/evidence")assert.ok(req.headers["idempotency-key"]);
        if(path===route){
          if(req.method==="POST"){
           assert.equal(input.version,3);assert.equal(input.digest,handover.digest);assert.ok(input.reason);
           chatState.receipt={acceptance_id:uuid(930),accepted_at:stamp};
          }
          return output(200,{handover,...chatState.receipt});
        }
        if(path===route+"/evidence"){
          assert.equal(chatState.receipt,undefined);
          assert.deepEqual(input,{request_id:uuid(926),booking_id:uuid(927),phase:"AFTER",index:1,report_digest:"2".repeat(64)});
          return output(200,{url:"https://files.example.test/drainage",expires_at:"2035-09-10T08:30:00Z"});
        }
        assert.ok(chatState.receipt);
        if(path===route+"/defects"){
          const scope={grant_id:g.id,contract_id:g.contract_id,grant_digest:g.digest,schedule_digest:schedule.digest,acceptance_id:uuid(930),handover_digest:handover.digest};
          if(req.method==="POST"){
           assert.equal(input.handover_digest,handover.digest);assert.equal(input.acceptance_id,uuid(930));
           chatState.defect={report:input,version:1,digest:"a".repeat(64),state:"REPORTED"};
          }
          return output(200,{scope,items:chatState.defect?[chatState.defect]:[]});
        }
        if(path===route+"/aftercare"){
          if(req.method==="POST"){
            assert.equal(input.digest,handover.digest);assert.equal(input.acceptance_id,uuid(930));
            chatState.aftercare=input;
          }
          assert.ok(chatState.aftercare);
          return output(req.method==="POST"?201:200,{property_id:g.property_id,project_authorization_id:g.id,work:chatState.aftercare,linked_at:stamp,
            schedule_state:"ACTIVE",cleaning_state:"ASSIGNED",interval_days:30,next_due_on:"2026-04-04"});
        }
      }
      if(req.method==="GET"){
        if(path===reference)return output(200,g);
        if(path===reference+"/schedule")return output(200,schedule);
      }
      assert.equal(req.method,"POST");
      assert.ok(req.headers["idempotency-key"]);
      if(path===projects){
       assert.equal(input.property_id,uuid(813));
       assert.equal(input.budget_minor,22460050);
       assert.equal(input.currency,"NGN");
       assert.equal(input.contractor_account_id,uuid(914));
       assert.equal(input.inspector_account_id,uuid(915));
       chatState.project={...base,expires_at:input.expires_at};
       return output(201,chatState.project);
      }
      assert.ok(input.reason.length>=3);
      if(path===reference+"/schedule"){
       assert.equal(input.digest,schedule.digest);assert.equal(input.version,schedule.boq_version);
       return output(200,schedule);
      }
      assert.ok([reference+"/approve",reference+"/revoke"].includes(path));
      assert.equal(input.digest,g.digest);assert.equal(input.version,g.version);
      chatState.project={...g,version:g.version+1,digest:"d".repeat(64),state:path.endsWith("/approve")?"APPROVED":"REVOKED"};
      return output(200,chatState.project);
    }
    if(path===mailbox+"/construction-files/"+uuid(856)){
     assert.equal(auth,"Bearer scope-"+home);
     return output(200,{method:"GET",url:"https://media.example.test/plan.pdf",expires_at:"2035-09-10T09:30:00Z"});
    }
    const registered=root+"/personal/properties/"+uuid(813);
    if((path===registered||path.startsWith(registered+"/"))&&!path.includes("/passport")){
      assert.equal(auth,"Bearer scope-"+home);
      res.setHeader("X-Canonical-Property-ID",uuid(813));
      const row={id:uuid(785),property_id:uuid(811),status:"ACTIVE"},time="2026-03-05T13:30:00Z";
      if(path===registered)return output(200,{id:row.property_id});
      if(path.endsWith("/ownership"))return output(200,{property_id:row.property_id,primary:{id:row.id,status:"VERIFIED",claim_type:"SOLE_OWNER",verified_at:time},previous_records:[]});
      const key=path.split("/").at(-1),q=url.searchParams;
      const more=key==="history"&&!q.has("cursor");
      const samples={
        history:{event_type:"REGISTERED",summary:more?"Ownership reviewed":"Building registered",occurred_at:time},
        parcels:{parcel_ref:"Block 12",area_sqm:730,zoning:"Housing"},
        assets:{asset_type:"PUMP",name:"West pump",warranty_until:"2028-09-10",...(q.get("include_retired")?{property_id:uuid(899)}:{})},
        units:{label:"Suite 4",floor_number:0,unit_type:"APARTMENT"},
        utilities:{provider_name:"Estate Power",utility_type:"POWER",meter_type:"PREPAID",responsibility:"TENANT"},
        "meter-readings":{utility_account_id:row.id,unit:"kWh",value:14,reading_type:"ACTUAL",read_at:time},
        "utility-bills":{utility_account_id:row.id,amount_minor:580000,currency:"NGN",period_start:"2026-04-01",period_end:"2026-04-30"},
        observations:{kind:"HAZARD",category:"WATER",summary:"Check valve",created_at:time},
        "preventive-schedules":{title:"Clean tank",priority:"HIGH",next_due_on:"2027-02-01",interval_days:60}
      };
      assert.ok(samples[key]);
      res.writeHead(200,{"Content-Type":"application/json"});
      return res.end(JSON.stringify({data:[{...row,...samples[key]}],page:{has_more:more,next_cursor:more?"page2":null}}));
    }
    const pass=root+"/personal/properties/"+uuid(813)+"/passport";
    if(path===root+"/personal/properties/"+uuid(814)+"/passport"){
      res.setHeader("X-Canonical-Property-ID",uuid(813));
      return output(200,{source:"individual-owner",property_id:uuid(812),audience:"OWNER",notice:"mismatched property",synced_at:null,
        sections:{known:true,ownership_verified:true,completed_maintenance:1},components:[]});
    }
    if(path.startsWith(pass)){
      assert.equal(auth,"Bearer scope-"+home);
      res.setHeader("X-Canonical-Property-ID",uuid(813));
      const stamp="2026-03-05T13:30:00Z";
      const mapped={source:"individual-owner",property_id:uuid(811)};
      const offer={id:uuid(851),version:1,source:mapped.source,property_ref:mapped.property_id,report_id:uuid(852),revision:1,visibility:"BUYER",
        manifest_digest:"a".repeat(64),standing:"CURRENT",kind:"TITLE_REPORT",title:"Title search",public_summary:"Lagos registry search",
        issuer:"Ikeja Survey",state:"PROPOSED",verified:false,consented:true,valid_until:null,signed_at:stamp};
      const risk={id:uuid(853),category:"DOCUMENT",version:1,held:true,state:"HELD",notice:"Explain the name on the deed.",answer:"",can_answer:true,can_appeal:false,updated_at:stamp};
      if(req.method==="GET"){
        if(path===pass)return output(200,{...mapped,audience:"OWNER",synced_at:stamp,notice:"Verification is limited to the evidence reviewed.",
          sections:{known:true,ownership_verified:true,completed_maintenance:2,construction:[{id:uuid(855),title:"Garden apartment",kind:"BUILDING",completed_at:stamp,
           papers:[{id:uuid(856),kind:"SURVEY",title:"Site plan",standing:"CURRENT",given_at:stamp}],
           units:[{code:"A2",name:"North flat",kind:"FLAT",floor:0,bedrooms:2,area_sqm:75}],
           warranties:[{terms:"Exterior finishes",starts_at:stamp,ends_at:"2030-07-14T12:00:00Z"}]}],ownership:[{id:uuid(854),status:"VERIFIED",verified_at:stamp}]},
          components:chatState.accepted?[chatState.accepted]:[]});
        if(path===pass+"/cases")return output(200,{items:[chatState.risk||risk]});
        if(path===pass+"/offers")return output(200,{items:chatState.accepted?[]:[offer]});
        if(path===pass+"/grants")return output(200,{items:chatState.share?[chatState.share]:[]});
        if(path===pass+"/legal-reviews")return output(200,{items:chatState.review?[chatState.review]:[]});
      }
      assert.equal(req.method,"POST");
      assert.ok(req.headers["idempotency-key"]);
      if(path===pass+"/components/"+offer.id+"/decide"){
        assert.equal(input.action,"ACCEPT");assert.equal(input.visibility,"OWNER");assert.equal(input.version,1);
        chatState.accepted={...offer,visibility:input.visibility,state:"ACCEPTED",version:2};
        return output(200,chatState.accepted);
      }
      if(path===pass+"/cases/"+risk.id+"/answer"){
        assert.equal(input.version,1);
        chatState.risk={...risk,answer:input.answer,version:2,can_answer:false,state:"ANSWERED"};
        return output(200,chatState.risk);
      }
      if(path===pass+"/grants"){
        chatState.share={...mapped,...input,id:uuid(855),created_at:stamp,end_reason:"",ended_at:null};
        return output(201,chatState.share);
      }
      if(path===pass+"/grants/"+uuid(855)+"/revoke"){
        chatState.share={...chatState.share,ended_at:stamp,end_reason:"REVOKED"};
        return output(200,chatState.share);
      }
      if(path===pass+"/legal-reviews"){
        chatState.review={...input,source_domain:mapped.source,property_id:mapped.property_id,id:uuid(856),state:"REQUESTED",created_at:stamp,limitations:"",reason:""};
        return output(201,chatState.review);
      }
      return output(404,"UNKNOWN_PASSPORT_REQUEST");
    }
    if(path===mailbox+"/properties/origins"){
      assert.equal(auth,"Bearer scope-"+home);
      const older=url.searchParams.get("after");
      if(older)assert.equal(older,uuid(811));
      return output(200,{items:[{origin:"OWNER",source_property_id:older?uuid(812):uuid(811),property_id:older?uuid(814):uuid(813),
        name:older?"Wrong property response":"Acacia Court"}],...(!older&&{next_cursor:uuid(811)})});
    }
    if(path.startsWith(mailbox+"/conversations")||path.startsWith(mailbox+"/customer-reviews")){
      assert.equal(auth,"Bearer scope-"+home);
      const stamp="2026-03-05T13:30:00Z";
      const base={property_id:uuid(811),record_id:uuid(815),kind:"viewing",created_at:stamp,version:1};
      const conversation={...base,id:uuid(816),title:"Apartment viewing",customer_name:"Kemi Adeyemi",open:true,updated_at:stamp,
        unread:chatState.read?0:1,i_shared_contact:!!chatState.contact,they_shared_contact:false,their_contact:"do-not-display"};
      const item={...base,id:uuid(817),overall:4,accuracy:5,body:"The caretaker answered my questions.",benefit:"",state:"PUBLISHED",
        response:"",challenge:"",challenge_note:"",decision_reason:"",...chatState.review};
      if(path===mailbox+"/conversations"||path===mailbox+"/customer-reviews"){
        const source=url.searchParams.get("property_id");
        assert.ok(source===uuid(811)||source===uuid(812));
        return output(200,{items:[path.endsWith("reviews")?item:conversation]});
      }
      if(req.method==="POST")assert.ok(req.headers["idempotency-key"]);
      if(path===mailbox+"/customer-reviews/"+item.id+"/answer"){
        assert.equal(input.version,item.version);
        chatState.review={...item,version:item.version+1,...(input.action==="RESPOND"?{response:input.text}:
          {state:"CHALLENGED",challenge:input.reason,challenge_note:input.text})};
        return output(200,chatState.review);
      }
      const sub=mailbox+"/conversations/"+conversation.id;
      const incoming={id:uuid(818),mine:false,side:"CUSTOMER",body:"Could we discuss the kitchen layout?",files:1,warnings:["PAYMENT_OUTSIDE"],created_at:stamp};
      const old={...incoming,id:uuid(810),body:"Earlier viewing request",warnings:[],files:0};
      if(path===sub+"/messages/"+incoming.id+"/files/0"){
        return output(200,{url:"javascript:invalid",method:"GET",expires_at:"2035-03-05T13:30:00Z"});
      }
      if(path===sub+"/read"){assert.equal(input.message_id,incoming.id);chatState.read=true;}
      else if(path===sub+"/contact")chatState.contact=input.contact;
      else if(path===sub+"/messages"){
        assert.deepEqual(input.files,[]);
        chatState.sent={...incoming,id:uuid(819),body:input.text,files:0,mine:true,side:"HOLDER",warnings:[]};
      }else if(path===sub+"/calls")chatState.call={...input,asked_by:"HOLDER",state:"ASKED",id:uuid(820),version:1};
      else if(path===sub+"/calls/"+uuid(820)+"/answer"){
        assert.equal(input.version,1);assert.equal(input.decision,"CANCEL");chatState.call.state="CANCELLED";
      }else assert.equal(path,sub);
      const previous=url.searchParams.get("before");
      if(previous)assert.equal(previous,incoming.id);
      return output(200,{conversation,messages:previous?[old]:[...(chatState.sent?[chatState.sent]:[]),incoming],next_before:previous?null:incoming.id,calls:chatState.call?[chatState.call]:[]});
    }
    if (path === root + "/auth/origin-access") {
      assert.equal(auth, "Bearer fixture-account-token");
      if (input.origin === "BUSINESS" && input.organisation_id === uuid(101)) {
        return output(200, { access_token: scoped("fixture-company-token"), origin: "BUSINESS", organisation_id: uuid(101) });
      }
      if(input.origin==="BUSINESS"&&input.organisation_id===uuid(102))
        return output(200,{access_token:scoped("fixture-lagoon"),origin:"BUSINESS",organisation_id:uuid(102)});
      assert.equal(input.origin, "OWNER");
      return output(200, { origin:"OWNER", access_token: scoped("fixture-owner-token") });
    }
    const structure="/api/v1/business/regions",branch="/api/v1/business/branches";
    if(path===structure||path.startsWith(structure+"/")||path===branch||path.startsWith(branch+"/")){
      assert.equal(auth,"Bearer fixture-company-token");
      const region={id:uuid(490),organisation_id:uuid(101),status:"ACTIVE",name:"South West",version:2};
      const west={...region,id:uuid(491),name:"Ikeja",version:1,region_id:region.id,timezone:"Africa/Lagos",currency:"NGN"};
      if(path===structure){
        const offset=Number(url.searchParams.get("offset"));
        assert.equal(url.searchParams.get("limit"),"20");
        return output(200,{items:offset===0?[]:[region],offset,limit:20,next_offset:offset===0?20:21});
      }
      if(path===structure+"/"+region.id)return output(200,region);
      if(path===branch&&req.method==="GET")return output(200,{items:[west],limit:20,offset:0,next_offset:1});
      if(path===branch){
        assert(req.headers["idempotency-key"]);
        assert.deepEqual(input,{name:"Ikeja",region_id:region.id,timezone:"Africa/Lagos",currency:"NGN"});
        return output(201,west);
      }
      if(path===branch+"/"+west.id){
        if(req.method==="GET")return output(200,west);
        assert.equal(req.method,"PATCH");
        assert.deepEqual(input,{name:"Ikeja west",version:1,timezone:"Africa/Lagos",currency:"NGN"});
        return output(409,"VERSION_CONFLICT");
      }
    }
    if(path==="/api/v1/business/staff/me"){
      if(auth==="Bearer fixture-lagoon")return output(200,{account_id:uuid(390),role_name:"Guest services",status:"ACTIVE",grants:[]});
      assert.equal(auth,"Bearer fixture-company-token");
      return output(200,{staff_id:uuid(37),account_id:uuid(380),role_name:"Company representative",status:"ACTIVE",grants:
        ["property:read","pms:read","pms:write","maintenance:read","maintenance:write","finance:read","finance:write","professional:read","policies:read",...(state.approver?["policies:write","structure:read","structure:write","property:write","content:read","content:write","publication:approve","parcel:read","development:read","professional:write","data_room:grant","sales:read","sales:write"]:[]),"approvals:read","approvals:decide","approvals:create","finance:approve","hierarchy:read","hierarchy:write","staff:read","staff:write"].map(capability=>({
          capability,scope_id:uuid(101),scope_kind:"COMPANY",inherit:true,deny:false,require_mfa:true,effective_at:"2025-01-01T00:00:00Z",
          ...(capability==="finance:approve"&&!state.approver?{amount_limit_minor:5000000,currency:"NGN"}:{})
        }))});
    }
    const staffBase="/api/v1/business/staff";
    if(req.method==="GET"&&path===staffBase||path.startsWith(staffBase+"/"+uuid(36))||path.startsWith(staffBase+"/"+uuid(37))||path.startsWith(staffBase+"/"+uuid(38))){
      assert.equal(auth,"Bearer fixture-company-token");
      const person={staff_id:uuid(36),account_id:uuid(481),role_version:1,version:3,display_name:"Fixture employee",email:"fixture@example.test",
        role_name:"Operations",scope_kind:"COMPANY",scope_id:uuid(101),status:"ACTIVE",kind:"EMPLOYEE",effective_at:"2025-01-01T10:00:00Z",grants:[]};
      const next={...person,staff_id:uuid(37),account_id:uuid(380),display_name:"Test lead",email:"lead@example.test"};
      const pending={...person,status:"HANDOVER_PENDING",staff_id:uuid(38),account_id:uuid(482),display_name:"Test transfer",email:"transfer@example.test"};
      const move={handover_id:uuid(499),staff_id:pending.staff_id,successor_membership_id:next.staff_id,status:"PENDING",reason:"Change of duties",
        evidence_ids:[],version:1,created_at:"2026-03-01T10:00:00Z"};
      if(path===staffBase){
        const filter=url.searchParams.get("status");
        const items=[person,next,pending].filter(v=>!filter||v.status===filter);
        return output(200,{items,offset:0,limit:20,next_offset:items.length});
      }
      const record=[person,next,pending].find(v=>v.staff_id===path.split("/")[5]);
      if(req.method==="GET"&&path.endsWith("/handover"))return record===pending?output(200,move):output(404,"RESOURCE_NOT_FOUND");
      if(req.method==="GET")return output(200,record);
      assert(req.headers["idempotency-key"]);
      if(req.method==="PATCH"){
        assert.deepEqual(input,{version:person.version,status:"SUSPENDED",reason:"Access review"});
        return output(200,{...record,status:"SUSPENDED",version:4});
      }
      if(path.endsWith("/acknowledge")){
        assert.equal(input.version,move.version);
        return output(200,{handover_id:move.handover_id,status:"ACKNOWLEDGED",version:2});
      }
      assert.equal(path,staffBase+"/"+person.staff_id+"/handover");
      assert.deepEqual(input,{version:3,successor_membership_id:next.staff_id,reason:"Change of duties",evidence:[]});
      return output(201,{handover_id:uuid(500),staff_id:person.staff_id,status:"PENDING",version:1,staff_version:4});
    }
    if (path === "/api/v1/owner/dashboard") {
      assert.equal(auth, "Bearer fixture-owner-token");
      return output(200, {
        properties: 1, active_tenancies: 0, listings_by_status: {},
        preferences: { widgets: [] }, shortlet_revenue_30d: {},
        action_items: { overdue_rent: 0 }, portfolio: { property_verification: { NOT_STARTED: 1 }, pipeline: {}, operations: {}, properties_by_status: { DRAFT: 1 }, identity_verification: "VERIFIED" },
        rent_collected_30d: {}, arrears: {}, deposits_held: {}, obligations_due_next_30d: {},
        money_basis: "Payment and obligation projections.", upcoming: [],
      });
    }
    const saleProperty={...draft,id:uuid(831),status:"ACTIVE",title:"Ajah Garden Apartment"};
    const ownerSales="/api/v1/owner/transactions/sales",sales=root+"/personal/transactions/sales";
    const salePage=rows=>{
      res.writeHead(200,{"Content-Type":"application/json"});
      return res.end(JSON.stringify({data:rows,page:{has_more:false,next_cursor:null}}));
    };
    const outgoing="/api/v1/owner/properties/"+saleProperty.id+"/ownership-transfer",incoming="/api/v1/owner/ownership-transfers";
    const title={case_type:"TRANSFER",id:uuid(9678),property_id:uuid(9679),to_email:"ada@example.test",status:"OPEN",
      created_at:"2026-03-01T10:00:00Z",updated_at:"2026-03-01T10:00:00Z",version:1,recipient_accepted:false};
    if(path.startsWith(incoming)||path.startsWith(outgoing)){
      assert.equal(auth,"Bearer fixture-owner-token");
      if(req.method!=="GET")assert.ok(req.headers["idempotency-key"]);
      if(path===incoming+"/incoming")return salePage(state.acceptedTransfer?[]:[title]);
      if(path===incoming+"/"+title.id+"/accept"){
        assert.equal(state.acceptedTransfer,undefined);state.acceptedTransfer=true;
        return output(200,{...title,status:"EVIDENCE_PENDING",recipient_accepted:true,version:2});
      }
      if(path===outgoing&&req.method==="POST"){
        assert.equal(input.case_type,"SUCCESSION");
        assert.equal(input.to_email,"estate@example.test");
        state.transfer={...title,...input,property_id:saleProperty.id,id:uuid(9680)};
        return output(201,state.transfer);
      }
      if(!state.transfer)return output(404,"OWNERSHIP_TRANSFER_NOT_FOUND");
      if(path===outgoing+"/cancel"){
        assert.equal(state.transfer.status,"OPEN");
        state.transfer.version++;state.transfer.status="CANCELLED";
      }
      return output(200,state.transfer);
    }
    if(path==="/api/v1/owner/properties"&&url.searchParams.get("status")==="TRANSFER_PENDING"){
      return salePage(state.transfer?.status==="OPEN"?[{...saleProperty,status:"TRANSFER_PENDING",version:saleProperty.version+1}]:[]);
    }
    if(path==="/api/v1/owner/properties"&&url.searchParams.get("status")==="ACTIVE"){
       assert.equal(auth,"Bearer fixture-owner-token");
       return salePage([saleProperty]);
    }
    if(path==="/api/v1/owner/properties/"+saleProperty.id)return output(200,saleProperty);
    if(path.startsWith(ownerSales)||path.startsWith(sales)){
      assert.equal(auth,path.startsWith(ownerSales)?"Bearer fixture-owner-token":"Bearer scope-"+home);
      if(req.method!=="GET")assert.ok(req.headers["idempotency-key"]);
      if(path===sales){
        const filter=url.searchParams.get("status");
        return salePage(state.sale&&(!filter||state.sale.status===filter)?[state.sale]:[]);
      }
      if(path===ownerSales){
        assert.equal(input.property_id,saleProperty.id);
        state.sale={...input,created_at:new Date().toISOString(),id:uuid(9601),sale_kind:"PROPERTY",status:"INQUIRY",version:1,due_diligence:[]};
        return output(201,state.sale);
      }
      const s=state.sale;
      if(!s)return output(404,"RESOURCE_NOT_FOUND");
      if(path===sales+"/"+s.id){
        if(s.asking_price_minor===9750000000&&s.status==="INQUIRY"){
          s.status="OFFERING";
          s.version++;
          s.offers=[{id:uuid(3221),buyer_ref_id:uuid(3222),buyer_display_name:"Ife Bello",made_by:"BUYER",amount_minor:9500000000,currency:"NGN",
           financing:"CASH",conditions:["Survey review"],status:"SUBMITTED",created_at:new Date().toISOString(),expires_at:"2035-09-10T09:30:00Z"}];
        }
        return output(200,s);
      }
      const closing=ownerSales+"/"+s.id;
      if(path===closing+"/offers/"+uuid(3221)+"/decision"){
        assert.equal(s.status,"OFFERING");
        const offer=s.offers[0];
        if(input.decision==="ACCEPT"){
          assert.equal(input.settlement,"OFF_PLATFORM");
          offer.status="ACCEPTED";s.agreed_price_minor=offer.amount_minor;s.accepted_offer_id=offer.id;s.status="OFFER_ACCEPTED";
          s.milestones=[{id:uuid(3223),code:"SIGNATURES",kind:"DOCUMENT",title:"Executed sale contract",status:"PENDING",required_for_completion:true,paid_minor:0,evidence_media_ids:[],version:1}];
        }else if(input.decision==="COUNTER"){
          offer.status="COUNTERED";
          s.offers.push({...offer,id:uuid(3232),parent_offer_id:offer.id,made_by:"OWNER",status:"SUBMITTED",conditions:input.counter_conditions,amount_minor:input.counter_amount_minor});
        }else{assert.equal(input.decision,"DECLINE");offer.status="DECLINED";}
        s.version++;
        return output(200,s);
      }
      if(path===closing+"/milestones"){
        if(input.action==="ADD")s.milestones.push({...input,id:uuid(3224),version:1,status:"PENDING",paid_minor:0,evidence_media_ids:[]});
        else{
          assert.equal(input.action,"WAIVE");
          const m=s.milestones.find(x=>x.code===input.code);
          assert.notEqual(m.kind,"PAYMENT");
          m.status="WAIVED";m.version++;m.waived_reason=input.reason_code;
        }
        return output(200,s);
      }
      if(path===closing+"/advance"){
        assert.equal(input.to,({OFFER_ACCEPTED:"DUE_DILIGENCE",DUE_DILIGENCE:"CONTRACTING",CONTRACTING:"CONDITIONS_PENDING",CONDITIONS_PENDING:"CLOSING",CLOSING:"COMPLETED"})[s.status]);
        assert.ok(!["CLOSING","COMPLETED"].includes(input.to)||s.milestones.every(m=>!m.required_for_completion||m.status==="WAIVED"));
        s.status=input.to;s.version++;
        return output(200,s);
      }
      if(path===closing+"/ownership-transfer"){
        assert.equal(s.status,"COMPLETED");
        assert.equal(input.to_email,"buyer@example.test");
        return output(201,{...input,id:uuid(3231),sale_id:s.id,property_id:s.property_id,version:1,case_type:"SALE",recipient_accepted:false,status:"PENDING"});
      }
      if(path===ownerSales+"/"+s.id+"/end"){
        s.status={DISPUTE:"DISPUTED",RESUME:"INQUIRY",CANCEL:"CANCELLED",FAIL:"FAILED"}[input.action];
        s.version++;
        if(s.status==="CANCELLED"||s.status==="FAILED")s.end_reason=input.reason_code;
        return output(200,s);
      }
      const room=sales+"/"+s.id+"/data-room";
      if(path.startsWith(room)){
       if(path===room&&req.method==="POST")s.room??={id:uuid(785),sale_id:s.id,created_at:new Date().toISOString(),status:"OPEN",closed_at:null,grants:[],documents:[]};
       const r=s.room;
       if(!r)return output(404,"DATA_ROOM_NOT_FOUND");
       if(path===room+"/grants"){
        assert.deepEqual(input.categories,["TITLE"]);
        assert.equal(input.expires_in_days,4);
        assert.equal(input.purpose,"title.review");
        r.grants.push({...input,id:uuid(788),last_accessed_at:null,access_count:0,revoked_at:null,expires_at:"2035-09-10T09:30:00Z"});
       }
       if(path===room+"/grants/"+uuid(788)+"/revoke")r.grants[0].revoked_at=new Date().toISOString();
       return output(200,r);
      }
      const checks=sales+"/"+s.id+"/due-diligence";
      if(path===checks){
        const c={...input,id:uuid(9602),version:1,status:"OPEN",raised_by:"OWNER",evidence_media_ids:[],created_at:new Date().toISOString()};
        s.due_diligence.push(c);
        return output(201,c);
      }
      if(path===checks+"/"+uuid(9602)){
        const c=s.due_diligence[0];
        if(req.headers["if-match"]!=='"'+c.version+'"')return output(409,"VERSION_CONFLICT");
        if(input.finding==="Stale"){c.version++;return output(409,"VERSION_CONFLICT");}
        Object.assign(c,input);c.version++;
        return output(200,c);
      }
      return output(404,"RESOURCE_NOT_FOUND");
    }
    if (path === "/api/v1/owner/properties") {
      assert.equal(auth, "Bearer fixture-owner-token");
      if (req.method === "POST") {
        assert.match(req.headers["idempotency-key"], /^[a-f0-9-]+$/);
        assert.equal(input.address.country_code, "NG");
        return output(201, draft);
      }
      assert.ok([null, "DRAFT"].includes(url.searchParams.get("status")));
      res.writeHead(200, { "Content-Type": "application/json" });
      return res.end(JSON.stringify({ data: [draft], page: { has_more: false, next_cursor: null } }));
    }
    const collection=rows=>{
      res.writeHead(200,{"Content-Type":"application/json"});
      res.end(JSON.stringify({data:rows,page:{has_more:false,next_cursor:null}}));
    };
    const propertyPath="/api/v1/owner/properties/"+draft.id;
    const caseRoot="/api/v1/owner/disputes";
    if(path===caseRoot||path.startsWith(caseRoot+"/")){
      assert.equal(auth,"Bearer fixture-owner-token");
      const created_at="2026-03-01T10:00:00Z";
      if(req.method!=="GET")assert.ok(req.headers["idempotency-key"]);
      if(path===caseRoot){
        if(req.method==="GET"){
          const status=url.searchParams.get("status");
          return collection(state.dispute&&(!status||status===state.dispute.status)?[state.dispute]:[]);
        }
        assert.equal(input.target_id,draft.id);
        assert.equal(input.category,"SAFETY");
        state.dispute={...input,created_at,id:uuid(9343),property_id:draft.id,urgent:true,status:"OPEN",version:1,evidence:[]};
        return output(201,state.dispute);
      }
      const row=state.dispute;
      assert.ok(row);
      if(req.method==="GET"){assert.equal(path,caseRoot+"/"+row.id);return output(200,row);}
      assert.equal(path,caseRoot+"/"+row.id+"/updates");
      assert.notEqual(row.status,"WITHDRAWN");
      row.version++;
      if(input.action==="WITHDRAW"){assert.deepEqual(input,{action:"WITHDRAW"});row.status="WITHDRAWN";row.resolved_at=created_at;}
      else {assert.equal(input.action,"ADD_INFORMATION");row.evidence.push({note:input.note,created_at,submitted_by:"OWNER"});}
      return output(200,row);
    }
    const managerRoot="/api/v1/owner/manager-";
    if(path.startsWith(managerRoot)){
      assert.equal(auth,"Bearer fixture-owner-token");
      const suffix=path.substring(managerRoot.length);
      const created_at="2026-03-01T10:00:00Z",expires_at="2035-09-10T09:30:00Z";
      state.managementOffers??=[];
      const row=state.managerAssignment;
      if(suffix==="assignments"&&req.method==="GET")return collection(row?[row]:[]);
      if(suffix==="proposals"&&req.method==="GET")return collection(state.managementOffers);
      if(suffix==="approval-requests")return output(200,[]);
      if(req.method!=="GET")assert.ok(req.headers["idempotency-key"]);
      if(suffix==="proposals"){
        assert.deepEqual(input.capabilities,["property.view"]);
        const offer={...input,id:uuid(9352+state.managementOffers.length),created_at,expires_at,status:"SUBMITTED"};
        state.managementOffers.push(offer);
        return output(201,offer);
      }
      if(suffix.startsWith("proposals/")){
        const v=state.managementOffers.find(o=>suffix==="proposals/"+o.id+"/withdraw");
        v.status="WITHDRAWN";
        return output(200,v);
      }
      if(suffix==="assignments"){
        const offer=state.managementOffers.find(o=>o.id===input.proposal_id);
        offer.status="ACCEPTED";
        state.managerAssignment={...offer,...input,id:uuid(9361),version:1,status:"PROPOSED",permissions:{...input,created_at,version_no:1},permission_history:[],allowed_next_statuses:["ACCEPTED","TERMINATED"]};
        return output(201,state.managerAssignment);
      }
      if(suffix==="assignments/"+row.id+"/activity")return collection([]);
      if(suffix==="assignments/"+row.id+"/revoke"){
        row.status="TERMINATED";row.version++;row.allowed_next_statuses=[];return output(200,row);
      }
      assert.equal(suffix,"assignments/"+row.id);
      if(req.method==="PATCH"){
        assert.ok(req.headers["if-match"]);
        row.report_schedule=input.report_schedule;row.version++;
      }
      return output(200,row);
    }
    const roleRoot="/api/v1/owner/co-owner-invitations",consentRoot="/api/v1/owner/consents";
    if(path.startsWith(roleRoot)||path.startsWith(consentRoot)||path.startsWith(propertyPath+"/co-owners")||path===propertyPath+"/ownership"||path===propertyPath+"/consents"){
      assert.equal(auth,"Bearer fixture-owner-token");
      if(req.method!=="GET")assert.ok(req.headers["idempotency-key"]);
      const created_at="2026-03-01T10:00:00Z";
      const invite={party_id:uuid(9301),property_id:draft.id,property_title:"Test apartment",party_role:"CO_OWNER",share_bps:2000,capabilities:[],created_at};
      const voter={id:uuid(9302),property_id:draft.id,property_title:"Test apartment",party_id:invite.party_id,action_type:"OWNERSHIP_TRANSFER",target_type:"property",target_id:draft.id,decision:"PENDING",expires_at:"2035-09-10T09:30:00Z",created_at};
      state.roles??=[{id:uuid(9303),linked:true,display_name:"Test Principal",party_role:"OWNER",status:"ACTIVE",share_bps:8000,capabilities:[],created_at}];
      if(path===roleRoot)return collection(state.roleReply?[]:[invite]);
      if(path.startsWith(roleRoot+"/")){
        const yes=path.endsWith("/accept");
        assert.equal(path,roleRoot+"/"+invite.party_id+(yes?"/accept":"/decline"));
        state.roleReply=true;
        return output(200,{...invite,id:invite.party_id,display_name:"Test invitee",linked:yes,status:yes?"ACTIVE":"REVOKED"});
      }
      if(path===consentRoot)return collection(state.vote?[]:[voter]);
      if(path===consentRoot+"/"+voter.id+"/decision"){
        state.vote=input.decision;
        return output(200,{...voter,decision:input.decision});
      }
      if(path===propertyPath+"/ownership")return output(200,{property_id:draft.id,primary:{status:"DRAFT",claim_type:"SOLE",documents:[]},parties:state.roles});
      if(path===propertyPath+"/consents"){
        if(req.method==="GET")return collection(state.requests??[]);
        assert.equal(input.target_id,draft.id);
        state.requests=[{...voter,...input}];
        return output(201,{...input,threshold:"ALL",satisfied:false,consents:state.requests});
      }
      if(req.method==="DELETE"){
        const p=state.roles.find(r=>path.endsWith("/"+r.id));
        assert.notEqual(p.party_role,"OWNER");p.status="REVOKED";return output(200,p);
      }
      const entry={...input,invite_email:input.email,id:uuid(9310+state.roles.length),created_at,status:input.email?"INVITED":"ACTIVE",linked:false};
      state.roles.push(entry);
      return output(201,entry);
    }
    if(path===propertyPath+"/assets"){
      assert.equal(auth,"Bearer fixture-owner-token");
      assert.equal(url.searchParams.get("include_retired"),"true");
      return collection([{id:uuid(187),property_id:draft.id,name:"West wing pump",asset_type:"PUMP",version:2,status:"ACTIVE",
       installed_on:"2025-01-01",last_serviced_on:"2026-03-01",service_interval_days:30,next_service_due:"2026-03-31"}]);
    }
    if(path===propertyPath+"/preventive-schedules"){
      assert.equal(auth,"Bearer fixture-owner-token");
      return collection([{id:uuid(188),property_id:draft.id,title:"Inspect backup power",category:"POWER",version:4,status:"RETIRED",interval_days:90,lead_days:7,priority:"NORMAL",next_due_on:"2026-07-14"}]);
    }
    if(path===propertyPath+"/observations"||path.startsWith(propertyPath+"/observations/")){
      assert.equal(auth,"Bearer fixture-owner-token");
      if(req.method==="POST"){
        assert.equal(path,propertyPath+"/observations/"+uuid(189)+"/status");
        assert.equal(req.headers["if-match"],'"5"');
        assert.equal(input.status,"ACKNOWLEDGED");
        return output(409,"VERSION_CONFLICT");
      }
      return collection([{id:uuid(189),property_id:draft.id,kind:"LAND_ISSUE",category:"DRAINAGE",version:5,
        summary:"Blocked drainage channel",status:"REPORTED",reported_via:"MANAGER",created_at:"2026-02-01T10:00:00Z",
        evidence_media_ids:[],note:"A site report does not establish a boundary."}]);
    }
    if(path.endsWith("/"+draft.id+"/service-charge-budgets")||path.startsWith("/api/v1/owner/service-charge-budgets/")){
      assert.equal(auth,"Bearer fixture-owner-token");
      if(req.method!=="GET")return output(503,"PROVIDER_UNAVAILABLE");
      const row={id:uuid(155),property_id:draft.id,period_start:"2027-01-01",period_end:"2027-12-31",currency:"NGN",
        status:"APPROVED",total_expected_minor:4500000,version:2,lines:[{category:"CLEANING",expected_minor:4500000,
          billed_minor:375000,actual_minor:0,paid_minor:0,adjusted_minor:-12500}]};
      if(path.endsWith("/items"))return collection([{id:uuid(157),category:"CLEANING",item_type:"BILLED",amount_minor:375000,
        description:"February cleaning",incurred_on:"2027-02-01",evidence_media_ids:[],created_at:"2027-02-01T10:00:00Z"},
        {id:uuid(158),category:"CLEANING",item_type:"ADJUSTMENT",amount_minor:-12500,adjusts_id:uuid(157),
        description:"Cleaning credit",incurred_on:"2027-02-02",evidence_media_ids:[],created_at:"2027-02-02T10:00:00Z"}]);
      return path.endsWith("/"+row.id)?output(200,row):collection([row]);
    }
    if(path.endsWith("/"+draft.id+"/meter-readings")||path.endsWith("/"+draft.id+"/utility-bills")){
      assert.equal(auth,"Bearer fixture-owner-token");
      assert.equal(url.searchParams.get("utility_account_id"),uuid(150));
      return collection([]);
    }
    if(path==="/api/v1/owner/properties/"+draft.id+"/utilities"){
      assert.equal(auth,"Bearer fixture-owner-token");
      if(req.method!=="GET")return output(503,"PROVIDER_UNAVAILABLE");
      return collection([{id:uuid(150),property_id:draft.id,utility_type:"WATER",provider_name:"Garden water",
        account_ref_last4:"4411",meter_type:"SHARED",responsibility:"SHARED",status:"ACTIVE",version:1,allocation_rule_version:0}]);
    }
    if (path === "/api/v1/owner/properties/" + draft.id) return output(200, draft);
    if (path.startsWith("/api/v1/owner/inquiries")) {
      assert.equal(auth, "Bearer fixture-owner-token");
      const lead = {
        id:uuid(63), property_id:draft.id, listing_id:uuid(30), customer_ref_id:uuid(64),
        customer_display_name:"Enquiry fixture", channel:"MARKETPLACE", priority:"NORMAL",
        status:"NEW", version:1, allowed_next_statuses:["ACKNOWLEDGED","CLOSED_LOST"],
        created_at:"2026-04-04T10:00:00Z",updated_at:"2026-04-04T10:00:00Z",
      };
      if (path.endsWith("/"+lead.id)) return output(200,lead);
      assert.equal(req.method,"GET");
      const status = url.searchParams.get("status");
      res.writeHead(200, {"Content-Type":"application/json"});
      return res.end(JSON.stringify({data:status && status!=="NEW"?[]:[lead],page:{has_more:false,next_cursor:null}}));
    }
    if(path==="/api/v1/owner/notice-templates"){
      assert.equal(auth,"Bearer fixture-owner-token");
      return output(200,[]);
    }
    if(path==="/api/v1/owner/properties/"+draft.id+"/legal-policy"){
      assert.equal(auth,"Bearer fixture-owner-token");
      return output(200,{country:"NG",region:null,approved:false,version_no:0,rules:{deposit_response_days:7,deposit_release_days_max:180,
        deposit_silence_acceptance:false,automatic_late_fees:false,max_late_fee_bps:500}});
    }
    if(path.startsWith("/api/v1/owner/tenancies")||path.startsWith("/api/v1/owner/rent-obligations/")){
      assert.equal(auth,"Bearer fixture-owner-token");
      if(req.method!=="GET")return output(503,"PROVIDER_UNAVAILABLE");
      const tenant={id:uuid(120),property_id:draft.id,agreement_id:uuid(121),customer_ref_id:uuid(122),
        tenant_display_name:"Imani Bello",status:"ACTIVE",start_date:"2026-02-01",end_date:"2027-01-31",
        frequency:"MONTHLY",currency:"NGN",rent_minor:24000000,recurring_fees_minor:0,rent_collection:"PLATFORM",deposit_handling:"PLATFORM",
        outstanding:{outstanding_minor:4000000,open_obligations:1}};
      const due={id:uuid(123),tenancy_id:tenant.id,status:"OVERDUE",currency:"NGN",amount_minor:24000000,paid_minor:20000000,
        refunded_minor:0,kind:"RENT",period_start:"2026-12-01",period_end:"2026-12-31",due_date:"2026-12-01"};
      const list=items=>{
        res.writeHead(200,{"Content-Type":"application/json"});
        res.end(JSON.stringify({data:items,page:{has_more:false,next_cursor:null}}));
      };
      if(path.endsWith("/tenancies"))return list(!url.searchParams.get("status")||url.searchParams.get("status")==="ACTIVE"?[tenant]:[]);
      if(path.endsWith("/"+tenant.id))return output(200,tenant);
      if(path.endsWith("/rent-obligations"))return list([due]);
      if(path.endsWith("/"+due.id))return output(200,{...due,last_payment_status:"PARTIAL",history:[
        {from_status:"DUE",to_status:"PARTIAL",source:"PAYMENT_SERVICE",paid_minor:20000000,occurred_at:"2026-12-01T10:00:00Z"}]});
      if(path.endsWith("/keys"))return list([{id:uuid(124),item_type:"KEY",label:"Garden entrance",quantity:2,
        issued_at:"2026-02-01T11:00:00Z",returned_at:"2026-03-01T11:00:00Z",returned_quantity:1}]);
      if(path.endsWith("/deposit"))return output(200,{id:uuid(127),amount_minor:40000000,currency:"NGN",status:"HELD",
        funded_minor:40000000,disputed_minor:0,deduction_total_minor:0,released_minor:0,release_due_days:14,version:2,deductions:[]});
      if(path.endsWith("/notices"))return list([{id:uuid(129),tenancy_id:tenant.id,notice_type:"GENERAL",summary:"Sample handover notice",
        status:"ISSUED",issued_by:"OWNER",delivery_channel:"PLATFORM",effective_date:"2026-12-10"}]);
      if(path.endsWith("/renewals"))return list([]);
      if(path.endsWith("/move-in-checklist"))return output(200,{id:uuid(125),phase:"MOVE_IN",tenancy_id:tenant.id,status:"SUBMITTED",
        items:[{id:uuid(126),room:"Kitchen",item:"Hob",condition:"GOOD",recorded_by_party:"OWNER",addendum:false,recorded_at:"2026-02-01T11:00:00Z"}]});
      return output(404,"NOT_FOUND");
    }
    if(path.startsWith("/api/v1/owner/agreements")){
      assert.equal(auth,"Bearer fixture-owner-token");
      if(req.method!=="GET")return output(503,"PROVIDER_UNAVAILABLE");
      const created_at="2026-12-01T10:00:00Z";
      const lease={id:uuid(95),property_id:draft.id,listing_id:uuid(30),offer_id:uuid(96),agreement_kind:"RESIDENTIAL_LEASE",
        source:"RENTAL_OFFER",status:"SIGNING",version:4,signing_method:"OFFLINE",signing_version_no:2,
        created_at,updated_at:created_at,current_version:{version_no:2,created_at,terms:{start_date:"2027-01-01",term_months:12,due_day:1,
          frequency:"MONTHLY",currency:"NGN",rent_minor:24000000,rent_collection:"PLATFORM",deposit_handling:"OFF_PLATFORM",deposit_minor:60000000}},
        participants:[{id:uuid(97),role:"OWNER",party_domain:"individual-owner",display_name:"Ada Okeke",sign_required:true},
          {id:uuid(98),role:"TENANT",party_domain:"marketplace",display_name:"Tomi Adebayo",sign_required:true}],
        signatures:[{participant_id:uuid(97),status:"SIGNED",method:"OFFLINE",signed_at:created_at,attested_by:"OWNER"},
          {participant_id:uuid(98),status:"AWAITING_CONFIRMATION",method:"OFFLINE"}]};
      if(path.endsWith("/"+uuid(121)))return output(200,{...lease,id:uuid(121),tenancy_id:uuid(120),status:"EFFECTIVE",
        current_version:{...lease.current_version,terms:{...lease.current_version.terms,late_fee_minor:1200000}}});
      if(path.endsWith("/"+lease.id))return output(200,lease);
      if(path.endsWith("/"+lease.id+"/versions"))return output(200,[lease.current_version]);
      const status=url.searchParams.get("status");
      res.writeHead(200,{"Content-Type":"application/json"});
      return res.end(JSON.stringify({data:status&&status!==lease.status?[]:[lease],page:{has_more:false,next_cursor:null}}));
    }
    if(path.startsWith("/api/v1/owner/applications")){
      assert.equal(auth,"Bearer fixture-owner-token");
      const app={id:uuid(81),property_id:draft.id,listing_id:uuid(30),customer_ref_id:uuid(64),version:1,
        status:"UNDER_REVIEW",allowed_next_statuses:["APPROVED","DECLINED","CONDITIONAL","WAITLISTED","INFO_REQUESTED"],
        term_months:12,occupants:2,has_pets:false,desired_move_in:"2030-01-01",created_at:"2026-12-01T10:00:00Z",
        participants:[{id:uuid(82),role:"PRIMARY",display_name:"Tomi Adebayo",identity_verification_linked:true}],
        screening_policy:{id:uuid(83),version_no:1,criteria:[{type:"MAX_OCCUPANTS",int_value:3}]},
        screening_results:[],evidence:[],decisions:[],offers:[]};
      if(path.endsWith("/"+app.id))return output(200,app);
      if(req.method==="POST"){
        assert.match(req.headers["idempotency-key"], /^[a-f0-9-]+$/);
        const saved={...app,version:2,allowed_next_statuses:[]};
        if(path.endsWith("/request-info"))return output(200,{...saved,status:"INFO_REQUESTED",evidence:input.items.map(i=>({...i,id:uuid(84),status:"REQUESTED",purpose:"application-review",request_note:i.note,access_count:0}))});
        if(path.endsWith("/screening"))return output(200,{...app,version:2,screening_results:input.results.map(v=>({...v,recorded_at:"2026-12-02T10:00:00Z"}))});
        if(path.endsWith("/decision"))return output(200,{...saved,status:input.decision,decisions:[{reason_codes:[],conditions:[],...input,policy_version:"1",human_review:false,decided_at:"2026-12-02T10:00:00Z"}]});
        return output(503,"PROVIDER_UNAVAILABLE");
      }
      const status=url.searchParams.get("status");
      res.writeHead(200,{"Content-Type":"application/json"});
      return res.end(JSON.stringify({data:status&&status!==app.status?[]:[app],page:{has_more:false,next_cursor:null}}));
    }
    if (path.startsWith("/api/v1/owner/viewings")) {
      assert.equal(auth, "Bearer fixture-owner-token");
      const visit={id:uuid(71),property_id:draft.id,listing_id:uuid(30),customer_ref_id:uuid(64),customer_display_name:"Appointment fixture",
        mode:"PHYSICAL",status:"REQUESTED",host_type:"OWNER",occupied:true,occupant_consent_recorded:false,access_code_issued:false,
        video_session:"NOT_APPLICABLE",starts_at:"2035-02-02T10:00:00Z",ends_at:"2035-02-02T11:00:00Z",version:1,attendance:[],
        allowed_next_statuses:["CONFIRMED","RESCHEDULED","CANCELLED","NO_SHOW"]};
      if(path.endsWith("/"+visit.id))return output(200,visit);
      if(req.method==="POST"){
        assert.match(req.headers["idempotency-key"], /^[a-f0-9-]+$/);
        const saved={...visit,version:2};
        if(path.endsWith("/occupant-consent")){
          assert.equal(input.consent_ref,"notice-11");
          return output(200,{...saved,occupant_consent_recorded:true});
        }
        if(path.endsWith("/reschedule")){
          return output(200,{...saved,proposed_starts_at:input.starts_at,proposed_ends_at:input.ends_at,
            status:"RESCHEDULED",allowed_next_statuses:["CONFIRMED","CANCELLED"]});
        }
        if(path.endsWith("/cancel")){
          assert.equal(input.reason_code,"CUSTOMER_REQUEST");
          return output(200,{...saved,cancel_reason:input.reason_code,status:"CANCELLED",allowed_next_statuses:[]});
        }
      }
      res.writeHead(200,{"Content-Type":"application/json"});
      return res.end(JSON.stringify({data:[visit],page:{has_more:false,next_cursor:null}}));
    }
    if (path === "/api/v1/owner/listings") {
      assert.equal(auth, "Bearer fixture-owner-token");
      if (req.method === "POST") {
        assert.match(req.headers["idempotency-key"], /^[a-f0-9-]+$/);
        assert.equal(input.property_id, draft.id);
        return output(201, {
          id: uuid(30), property_id: draft.id, status: "DRAFT", title: input.title,
          transaction_type: input.transaction_type, version: 1, allowed_next_statuses: ["PUBLISHED", "ARCHIVED"],
        });
      }
      res.writeHead(200, { "Content-Type": "application/json" });
      return res.end(JSON.stringify({ data: [], page: { has_more: false, next_cursor: null } }));
    }
    const listingPath = "/api/v1/owner/listings/" + uuid(30);
    if (path === listingPath) return output(200, {
      id: uuid(30), property_id: draft.id, status: "DRAFT", title: "Test listing",
      transaction_type: "RENT_LONG_TERM", version: 1, allowed_next_statuses: ["PUBLISHED", "ARCHIVED"],
    });
    if (path === listingPath + "/availability" && req.method==="GET") return output(200,{
      version:2, status:"AVAILABLE",allowed_next_statuses:["SOLD","OCCUPIED","TEMP_UNAVAILABLE","APPLICATION_UNDER_REVIEW"],
    });
    if (path === listingPath + "/pricing") return output(200, { listing_id: uuid(30), version: 0, active: null });
    if (path === listingPath + "/preview") return output(200, {
      publishable: false, problems: [{ code: "MISSING_EVIDENCE", message: "Add approved ownership evidence." }],
      snapshot: { title: "Test listing" },
    });
    const companyCharge=path.startsWith(root+"/business/");
    const holder=companyCharge?companyA:home;
    const professional=root+(companyCharge?"/business":"/personal")+"/professional-services";
    if(path.startsWith(professional+"/passport-consents")){
      assert.equal(auth,"Bearer scope-"+holder);
      const item=(n,state)=>({id:uuid(companyCharge?n+500:n),version:1,state,source:companyCharge?"business-operations":"individual-owner",property_ref:uuid(811),mandate_id:uuid(235),
        report_id:uuid(868),visibility:"OWNER",kind:"TITLE_REPORT",title:(companyCharge?"Company file ":"Report ")+n,public_summary:"Private title check",standing:"CURRENT",
        manifest_digest:"a".repeat(64),consented_at:null,end_reason:""});
      const proposals=chatState["proposals-"+holder]??=[item(865,"PROPOSED"),item(866,"ACCEPTED"),item(867,"PROPOSED")];
      if(req.method==="GET"){
        assert.equal(url.searchParams.get("limit"),"20");
        return output(200,{items:proposals,next_cursor:null});
      }
      assert.ok(req.headers["idempotency-key"]);
      const proposal=proposals.find(r=>path.endsWith("/"+r.id));
      assert.equal(input.version,proposal.version);
      if(input.allow)proposal.consented_at="2026-03-05T13:30:00Z";
      else proposal.state=proposal.state==="ACCEPTED"?"WITHDRAWN":"REJECTED";
      proposal.version++;
      return output(200,proposal);
    }
    const policyRoot=root+"/business/approval-policies";
    if((path===policyRoot+"/evaluate"||path===root+"/business/approvals")&&input.action==="PROFESSIONAL_DATA_ROOM_GRANT"){
      assert.equal(auth,"Bearer scope-"+companyA);
      assert.equal(input.scope_id,propertyA);
      assert.equal(input.scope_kind,"PROPERTY");
      assert.ok(req.headers["idempotency-key"]);
      assert.deepEqual(input.operation,{domain:"data_room_grant",action:"CREATE",scope_id:uuid(981),parent_id:uuid(942),subject_id:uuid(945),kind:"VIEW_ONLY",ends_at:input.operation.ends_at});
      assert.ok(input.operation.ends_at.endsWith(":00Z"));
      res.setHeader("X-Canonical-Property-ID",propertyA);
      const policy={action:input.action,organisation_id:uuid(101),id:uuid(951),version:2,risk:"HIGH",separation_of_duties:true,distinct_across_levels:true,
        levels:[{capability:"approvals:decide",count:1,require_mfa:true}]};
      const scope={organisation_id:uuid(101),kind:"PROPERTY",id:uuid(981)},operation_digest="a".repeat(64);
      if(path===policyRoot+"/evaluate")return output(200,{required:true,policy,scope,operation_digest});
      return output(201,{approval:{id:uuid(952),requester_id:uuid(380),policy,scope,deadline:"2035-09-10T00:00:00Z",state:"PENDING"},version:1,operation_digest});
    }
    if(path===policyRoot+"/evaluate"||path===root+"/business/approvals"&&input.operation?.supply_rfq_id||path===root+"/business/approvals"&&input.operation?.supply_order_id){
      assert.equal(auth,"Bearer scope-"+companyA);
      assert.ok(state.approver);
      assert.equal(input.action,"COMMERCIAL_EXPENSE_APPROVAL");
      assert.equal(input.scope_id,uuid(101));
      assert.equal(input.currency,"NGN");
      const publish=input.operation.decision==="PUBLISH";
      assert.equal(input.amount_minor,publish?2050075:1675250);
      assert.deepEqual(input.operation,publish?{supply_rfq_id:uuid(941),version:1,digest:"f".repeat(64),decision:"PUBLISH"}:
        {supply_order_id:uuid(980),version:1,digest:"c".repeat(64),decision:"AUTHORIZE"});
      const policy={action:input.action,organisation_id:uuid(101),id:uuid(938),version:3,risk:"HIGH",separation_of_duties:true,distinct_across_levels:true,
        levels:[{capability:"finance:approve",count:2,require_mfa:true}]};
      const scope={organisation_id:uuid(101),kind:"COMPANY",id:uuid(101)},operation_digest="a".repeat(64);
      if(path===policyRoot+"/evaluate")return output(200,{required:true,policy,scope,operation_digest});
      assert.ok(req.headers["idempotency-key"]);
      return output(201,{approval:{id:uuid(publish?918:919),requester_id:uuid(380),policy,scope,deadline:"2035-09-10T00:00:00Z",state:"PENDING"},version:1,operation_digest});
    }
    if(path.startsWith(policyRoot)){
      assert.equal(auth,"Bearer scope-"+companyA);
      const records=chatState.policies??=[];
      const current=records.find(r=>path.startsWith(policyRoot+"/"+r.policy.id));
      if(req.method==="GET"){
        if(current)return output(200,current);
        const offset=Number(url.searchParams.get("offset"));
        assert.equal(url.searchParams.get("limit"),"25");
        return output(200,{items:records.slice(offset,offset+25),offset,limit:25});
      }
      assert.ok(req.headers["idempotency-key"]);
      assert.ok(state.approver);
      if(current)assert.equal(current.policy.version,input.version);
      if(path.endsWith("/activation")){
        current.policy.active=input.active;
        return output(200,{active:input.active,policy_id:current.policy.id});
      }
      assert.equal(input.scope_kind,"COMPANY");assert.equal(input.scope_id,uuid(101));
      assert.ok(input.levels.every(l=>l.require_mfa));
      assert.ok(input.levels.some(l=>l.capability==="finance:approve"));
      if(current){assert.equal(req.method,"PATCH");current.policy.active=false;}
      const p={policy_key:uuid(933),policy:{...input,organisation_id:uuid(101),id:uuid(933+records.length),active:true,
       scope:{organisation_id:uuid(101),kind:"COMPANY",id:uuid(101)},version:records.length+1,distinct_across_levels:true,separation_of_duties:true,effective_at:new Date().toISOString()}};
      records.unshift(p);
      return output(201,p);
    }
    const grantRoot=root+"/business/approvals";
    const proposal={professional_charge_id:uuid(341),decision:"APPROVE_PROFESSIONAL_CHARGE",digest:"c".repeat(64)};
    const action="COMMERCIAL_EXPENSE_APPROVAL";
    const terms={scope_id:uuid(350),scope_kind:"COMPANY",operation:proposal,amount_minor:5000000,currency:"NGN"};
    if(path.startsWith(grantRoot)){
      assert.equal(auth,"Bearer scope-"+companyA);
      const approval={id:uuid(351),requester_id:uuid(352),scope:{kind:"COMPANY",id:terms.scope_id},policy:{action,levels:[{capability:"finance:approve",count:1}]},level:0,deadline:"2035-09-10T00:00:00Z",state:"PENDING"};
      const entry=(id,state)=>({version:3,operation_digest:"b".repeat(64),approval:{...approval,id,state,requester_id:state==="DRAFT"?uuid(380):uuid(352),
       scope:{organisation_id:uuid(101),kind:"COMPANY",id:uuid(101)},policy:{action,id:uuid(385),version:1,risk:"HIGH",organisation_id:uuid(101),distinct_across_levels:true,
       levels:[{capability:"finance:approve",count:1,require_mfa:true}]}}});
      if(path===grantRoot&&req.method==="GET"){
        const offset=Number(url.searchParams.get("offset")),state=url.searchParams.get("state");
        if(state==="PENDING"&&!offset)return output(200,{limit:20,offset,next_offset:20,items:[]});
        const items=["DRAFT","PENDING"].includes(state)?[entry(uuid(state==="DRAFT"?381:382),state)]:[];
        return output(200,{items,offset,limit:20,next_offset:offset+items.length});
      }
      for(const [id,state] of [[uuid(381),"DRAFT"],[uuid(382),"PENDING"]]){
        const rec=entry(id,state);
        if(path===grantRoot+"/"+id)return output(200,{...rec,context:{operation:proposal,reason:"Annual valuation",amount_minor:5000000,currency:"NGN"}});
        if(path.startsWith(grantRoot+"/"+id+"/")){
          assert.equal(input.version,3);
          assert.equal(input.reason,"Checked against mandate");
          assert(req.headers["idempotency-key"]);
          const end=path.split("/").pop();
          if(end==="decision"){assert.equal(input.level,0);assert.deepEqual(input.evidence,[]);assert.equal(input.outcome,"REJECTED");}
          else assert(["submit","cancel"].includes(end));
          return output(200,{version:4,approval:{...rec.approval,state:end==="submit"?"PENDING":end==="cancel"?"CANCELLED":"REJECTED"}});
        }
      }
      if(path===grantRoot){
        assert.deepEqual(input,{...terms,action,reason:"Valuation due"});
        return output(201,{approval,version:1});
      }
      if(path===grantRoot+"/"+approval.id)return output(200,{approval,version:1,context:{operation:proposal,reason:"Valuation due",amount_minor:terms.amount_minor,currency:terms.currency}});
      if(path===grantRoot+"/"+uuid(355))return output(200,{approval:{...approval,id:uuid(355)},version:1,context:{operation:{...proposal,digest:"f".repeat(64)},reason:"Other",amount_minor:terms.amount_minor,currency:terms.currency}});
      if(path===grantRoot+"/"+approval.id+"/decision"){
        assert.deepEqual(input,{level:0,version:1,outcome:"APPROVED",reason:"Checked independently"});
        return output(200,{approval:{...approval,state:"APPROVED",level:1},version:2});
      }
    }
    const visits=professional+"/bookings";
    if(path===visits||path.startsWith(visits+"/")||path===professional+"/timeline"){
      assert.equal(auth,"Bearer scope-"+holder);
      const event={id:uuid(483),account_id:uuid(484),mandate_id:uuid(236),request_id:null,representative_id:uuid(485),
       title:"Property walk-through",state:"PROPOSED",kind:"SITE_VISIT",mode:"IN_PERSON",version:2,
       starts_at:"2030-05-01T10:00:00Z",ends_at:"2030-05-01T11:00:00Z",timezone:"Africa/Lagos",
       reschedules:1,directions:"Meet at the main gate",access_requirements:"Signed visitor pass",
       attendee_name:"Test lead",attendee_authority:"Surveyor",reason:""};
      if(path===visits)return output(200,{items:[event],next_cursor:null});
      if(path===visits+"/"+event.id+"/answer"){
        assert(req.headers["idempotency-key"]);
        assert.deepEqual(input,{version:2,state:"CONFIRMED",allows_access:false,scope:"",reason:""});
        return output(200,{...event,state:"CONFIRMED",version:3});
      }
      return output(200,{mandates:[{id:event.mandate_id,title:"Test valuation",state:"ACTIVE",practice:"Independent appraisals",service:"VALUATION",property_ref:propertyA,project_ref:null}],
        steps:[{...event,at:event.starts_at,remote:false,action:"",currency:"",amount_minor:0}],more:true,
        money:["NGN","USD"].map(currency=>({currency,paid_minor:30000,refunded_minor:4000,approved_minor:0,awaiting_approval_minor:20000,disputed_minor:0})),
        decisions:"Refer to the property service."});
    }
    const complaints=professional+"/complaints",objection=professional+"/mandates/"+uuid(416)+"/review/object";
    if(path===objection||path===complaints||path.startsWith(complaints+"/")){
      assert.equal(auth,"Bearer scope-"+holder);
      const open={id:uuid(471),version:1,mandate_id:uuid(416),state:"OPEN",kind:"SERVICE",
        statement:"The report was incomplete.",wanted:"Full report",evidence_ids:[],response:"",proposal:"",resolution:"",
        closed_at:null,respond_by:"2099-05-01T10:00:00Z"};
      const answered={...open,id:uuid(472),state:"ANSWERED",version:2,statement:"A visit was missed.",wanted:"Repeat visit",
       response:"We can visit again.",proposal:"Repeat the valuation visit"};
      const dismissed={...open,id:uuid(473),state:"DISMISSED",version:3,statement:"Survey reference missing.",resolution:"No finding"};
      if(path===complaints)return output(200,{items:[open,answered,dismissed],next_cursor:null});
      assert(req.headers["idempotency-key"]);
      if(path===complaints+"/"+answered.id+"/settle"){
        assert.deepEqual(input,{version:2,action:"ACCEPT",note:""});
        return output(200,{...answered,state:"RESOLVED",version:3,resolution:answered.proposal});
      }
      if(path!==objection)assert.equal(path,complaints+"/"+dismissed.id+"/appeal");
      assert.equal(input.reason,path===objection?"WRONG_DECISION":"NEW_EVIDENCE");
      return output(201,{id:uuid(474),version:1,state:"OPEN",side:"CLIENT",subject_type:path===objection?"REVIEW":"COMPLAINT",subject_id:path===objection?uuid(475):dismissed.id});
    }
    const room=professional+"/mandates/"+uuid(236)+"/evidence";
    if(path===room||path.startsWith(professional+"/files")||path.startsWith(professional+"/evidence/")){
      assert.equal(auth,"Bearer scope-"+holder);
      const entry={id:uuid(410),mandate_id:uuid(236),label:"Survey drawing",version:1,revision:0,category:"SURVEY",client_visible:true,required:true,
       confidentiality:"STANDARD",requested_from:"CLIENT",media_id:null,state:"REQUESTED",mime_type:"",size_bytes:0,sha256:"",due_on:null,reason:"",provenance:""};
      const media_id=uuid(413), pathId=professional+"/files/"+media_id;
      if(path===room)return output(200,{items:[entry,{...entry,id:uuid(411),label:"Locked evidence",media_id:uuid(412),state:"QUARANTINED",size_bytes:100,sha256:"a".repeat(64),requested_from:"PROVIDER"}]});
      if(path===professional+"/files"){
        assert.equal(input.resumable,true);assert.equal(input.size_bytes,16);
        return output(201,{media_id,parts:{part_size_bytes:8,part_count:2}});
      }
      if(path===pathId+"/parts"){
        const expires_at="2035-09-10T00:00:00Z";
        return output(200,{part_size_bytes:8,part_count:2,received:[1],expires_at,next:[
          {number:2,method:"PUT",url:"https://storage.example.test/survey/2",headers:null,expires_at,size_bytes:8}]});
      }
      if(path===pathId+"/complete")return output(200,{media_id,status:"PROCESSING"});
      if(path===pathId)return output(200,{media_id,status:"READY"});
      if(path===professional+"/evidence/"+entry.id+"/file"){
        assert.deepEqual(input,{media_id,provenance:"Surveyor office"});
        return output(200,{...entry,media_id,revision:1,version:2,state:"PROVIDED",sha256:"c".repeat(64),size_bytes:16,mime_type:"application/pdf"});
      }
    }
    if(path.startsWith(professional+"/reports")){
      assert.equal(auth,"Bearer scope-"+holder);
      const hash=v=>createHash("sha256").update(v).digest("hex");
      const date="2026-03-10T09:00:00Z";
      const file={evidence_id:uuid(402),label:"Survey notes",sha256:"c".repeat(64),mime_type:"application/pdf",size_bytes:1500};
      const make=(id,title,altered)=>{
        const m={id:uuid(236),title:"Test valuation mandate",property_ref:propertyB,property_label:"Test apartment"};
        const content=JSON.stringify({title,kind:"VALUATION",language:"en",mandate:m,blocking:false,outcome:"REVIEW",valid_until:null,
          body:{summary:"Survey of building condition",plain_summary:"Check the flashing.",methodology:"Visual inspection",assumptions:[],findings:[
           {title:"Roof",detail:"Flashing is loose.",severity:"MEDIUM",recommendation:"Arrange repairs."}],conclusion:"Repair the affected area.",limitations:"External only",reliance:"Named client only"}});
        const manifest=JSON.stringify({report_id:id,mandate_id:m.id,revision:1,content_sha256:hash(content),attachments:[file]});
        return {id,title,mandate_id:m.id,kind:"VALUATION",revision:1,delivered_at:date,signed_at:date,state:"SIGNED",valid_until:null,
        content:altered?content+" ":content,manifest,manifest_digest:hash(manifest),acknowledged_at:null,reviews:[],
        signatures:[{id:uuid(404),report_id:id,account_id:uuid(405),discipline:"VALUATION",manifest_digest:hash(manifest),created_at:date}],
        integrity:{signatures_valid:true,current:true,content_intact:true,manifest_intact:true,signature_class:"PLATFORM_INTEGRITY",legal_equivalence:"NOT_CLAIMED"}};
      };
      const records=[make(uuid(400),"Condition survey",false),make(uuid(401),"Changed survey",true)];
      const root=professional+"/reports";
      if(path===root)return output(200,{items:records,next_cursor:null});
      for(const report of records){
        const route=root+"/"+report.id;
        if(path===route)return output(200,report);
        if(path===route+"/files/"+file.evidence_id+"/download"){
          assert.equal(input.purpose,"Review repairs");
          return output(200,{access_id:uuid(409),method:"GET",url:"javascript:denied",watermark:"Client",sha256:file.sha256,expires_at:"2035-01-01T00:00:00Z"});
        }
        if(path===route+"/query"){
         assert.equal(input.notes,"Which section needs repairs?");
         return output(200,{id:report.id,state:report.state});
        }
      }
    }
    if(path.startsWith(root+"/business/professional-appointments")||path.startsWith(root+"/business/data-rooms")||path.startsWith(root+"/business/due-diligence")){
     assert.equal(auth,"Bearer scope-"+companyA);
     res.setHeader("X-Canonical-Property-ID",propertyA);
     const make=(key,kind,status,title,extra={})=>({id:uuid(key),scope_id:uuid(981),property_id:uuid(981),scope_kind:"PROPERTY",title,kind,state:status,created_at:"2026-03-01T10:00:00Z",version:1,...extra});
     const base=root+"/business/professional-appointments";
     const records=chatState.companyCases??={
       [base]:[make(942,"ARCHITECT","IN_PROGRESS","Garden layout")],
       [base+"/"+uuid(942)+"/findings"]:[make(943,"DEFECT","RECORDED","Service door clearance",{last_actor_id:uuid(380),parent_id:uuid(942),evidence_refs:[uuid(946)]})],
       [base+"/"+uuid(942)+"/data-room-grants"]:[make(944,"VIEW_ONLY","ACTIVE","Plan review",{parent_id:uuid(942),subject_id:uuid(945),ends_at:"2035-09-11T00:00:00Z"})],
       [root+"/business/data-rooms"]:[make(945,"DEVELOPMENT","OPEN","Floor plans")],
       [root+"/business/due-diligence"]:[make(947,"TECHNICAL","OPEN","Check access",{subject_id:uuid(948)})],
     };
     const group=records[path];
     if(group&&req.method==="GET"){
      assert.equal(url.searchParams.get("scope_id"),propertyA);
      return output(200,{items:group,limit:20,offset:0});
     }
     if(req.method!=="GET")assert.ok(req.headers["idempotency-key"]);
     if(group&&path===base){
      assert.equal(input.scope_id,propertyA);
      assert.equal(input.counterparty_reference,"professional-services-service:account:"+uuid(933));
      const row=make(949,input.kind,"REQUESTED",input.title,{counterparty_reference:input.counterparty_reference});
      group.push(row);return output(201,row);
     }
     for(const [name,rows] of Object.entries(records)){
      for(const row of rows){
       if(path===name+"/"+row.id)return output(200,{record:row,history:[]});
       if(path!==name+"/"+row.id+"/transitions")continue;
       assert.equal(input.version,row.version);
       assert.equal(req.method,"POST");
       assert.ok(["REVOKE","LOCK","START_REVIEW"].includes(input.action));
       if(input.action==="START_REVIEW")assert.equal(input.external_reference,"Design 001");
       row.version++;row.state={REVOKE:"REVOKED",LOCK:"LOCKED",START_REVIEW:"IN_REVIEW"}[input.action];
       return output(200,row);
      }
     }
    }
    const advice=root+"/personal/professional-appointments";
    if(path===advice||path.startsWith(advice+"/")){
     assert.equal(auth,"Bearer scope-"+home);
     res.setHeader("X-Canonical-Property-ID",propertyB);
     const make=(status,n)=>({id:uuid(n),version:3,professional_ref:uuid(933),professional_label:"Test surveyor",property_id:draft.id,
      purpose:"VALUATION",scope:"Assess the market value",status,quote_amount_minor:520000,currency:"NGN",paid_minor:0,
      quote_valid_until:"2035-09-10T00:00:00Z",licence_ref:"Survey test",conflict_declared:true,conflict_note:"Prior work for the developer",
      report_signed:false,findings:[],created_at:"2026-03-01T10:00:00Z"});
     const quote=make("QUOTING",934);
     const report={...make("REPORT_SUBMITTED",935),report_signed:true,report_media_id:uuid(936),
       findings:[{id:uuid(937),category:"SURVEY",severity:"HIGH",summary:"Check the north boundary"}]};
     if(req.method!=="GET")assert.ok(req.headers["idempotency-key"]);
     if(path===advice){
      if(req.method==="GET")return collection([quote,report]);
      assert.equal(input.property_id,propertyB);
      assert.equal(input.professional_ref,uuid(933));
      assert.equal(input.professional_label,"Test surveyor");
      return output(201,{...make("REQUESTED",938),quote_amount_minor:null,scope:input.scope});
     }
     if(req.method==="GET")return output(200,path.endsWith(report.id)?report:quote);
     if(path.endsWith("/use")){
      assert.equal(path,advice+"/"+report.id+"/findings/"+uuid(937)+"/use");
      assert.equal(input.target_type,"maintenance_request");
      return output(200,{...report,findings:[{...report.findings[0],used_in_type:input.target_type,used_in_id:input.target_id}]});
     }
     assert.equal(req.method,"PATCH");
     assert.equal(req.headers["if-match"],'"3"');
     assert.deepEqual(input,{action:"APPOINT",fee_collection:"OFF_PLATFORM",acknowledge_conflict:true});
     return output(200,{...quote,fee_collection:input.fee_collection,version:4,status:"APPOINTED"});
    }
    const offering = {
      practitioners:[{account_id:uuid(933),name:"Test surveyor",issuing_body:"Survey board",profession:"SURVEYOR",region:"NG",valid_until:"2035-05-01T00:00:00Z"}],
      id: uuid(44), provider_name: "Test Valuers", verified_firm: false, service: "VALUATION",
      title: "Test valuation service", description: "A fixture valuation for browser review.",
      jurisdictions: ["NG"], consultation_modes: ["WRITTEN"], accepting: true, turnaround_days: 10,
      notice: "This record belongs to the isolated test fixture.",
    };
    if (path === professional + "/offerings") {
      assert.equal(auth, `Bearer scope-${holder}`);
      return output(200, { items: [offering], next_cursor: null });
    }
    if (path === professional + "/offerings/" + offering.id) {
      assert.equal(auth, `Bearer scope-${holder}`);
      return output(200, offering);
    }
    const quote = {
      id: uuid(46), state: "OPEN", purpose: "Test valuation purpose", scope: "A fixture request about a test property.",
      service: "VALUATION", jurisdiction: "NG", currency: "NGN",
    };
    if(path.includes("/professional-services/")&&(path.includes("/invoices")||path.includes("/charges/")||path.includes("/external-payments/"))){
      assert.equal(auth,"Bearer scope-"+holder);
      const at="2026-03-01T10:00:00Z";
      const invoice={id:uuid(340),mandate_id:uuid(236),number:"TEST-040",version:2,state:"ISSUED",currency:"NGN",fee_minor:5000000,expense_minor:0,
        total_minor:5000000,credited_minor:0,tax_minor:250000,notes:"Check property address",digest:"a".repeat(64),issued_at:at,reason:"",
        lines:[{component:"MILESTONE",description:"Full valuation",amount_minor:5000000,tax_minor:250000,tax_code:"TEST",tax_bps:500}],
        instalments:[{label:"Full amount",amount_minor:5000000,due_on:"2026-03-15"}]};
      const charge={id:uuid(341),invoice_id:invoice.id,mandate_id:invoice.mandate_id,version:1,sequence:1,state:"PROPOSED",label:"Full amount",
        component:"MILESTONE",amount_minor:5000000,currency:"NGN",due_on:at,digest:"c".repeat(64),approved_at:null,reason:"",intent_id:null,line_state:"",
        checked_at:null,net_minor:0,released_minor:0,reserved_minor:0,paid_out_minor:0,refunded_minor:0,disputed_at:null,dispute:""};
      const external={id:uuid(342),charge_id:charge.id,state:"RECORDED",version:1,amount_minor:5000000,currency:"NGN",method:"TRANSFER",reference:"TEST-RECEIPT-1",paid_on:at,reason:"",decided_at:null,media_id:uuid(343),sha256:"e".repeat(64)};
      if(path===professional+"/mandates/"+invoice.mandate_id+"/invoices")return output(200,{items:[invoice],next_cursor:null});
      if(path===professional+"/invoices/"+invoice.id)return output(200,{...invoice,charges:[charge],external_payments:[external],refunds:[],credit_notes:[]});
      if(companyCharge&&path===professional+"/charges/"+charge.id+"/company-approval")return output(200,{...terms,approval_action:action,state:"PROPOSED"});
      if(path===professional+"/charges/"+charge.id)return output(200,charge);
      if(path===professional+"/charges/"+charge.id+"/answer"){
        assert.equal(input.approve,true);assert.equal(input.digest,charge.digest);assert.ok(req.headers["idempotency-key"]);
        return output(409,"TERMS_CHANGED");
      }
      if(path===professional+"/external-payments/"+external.id+"/confirm"){
        assert.equal(input.approve,false);assert.equal(input.reason,"Unknown receipt");assert.equal(input.version,1);assert.ok(req.headers["idempotency-key"]);
        return output(200,{...external,version:2,state:"REJECTED",decided_at:at,reason:input.reason});
      }
    }
    if(path.startsWith(professional+"/approvals/")||path.startsWith(professional+"/escalations/")||path.startsWith(professional+"/mandates/")){
      const mandate_id=uuid(236),root=professional+"/mandates/"+mandate_id;
      const warning={mandate_id,id:uuid(293),case_id:uuid(294),title:"Access restricted",advice:"Use the east entrance.",resolution:"",acknowledged_at:null,resolved_at:null,state:"OPEN",version:1};
      const review={mandate_id,id:uuid(296),subject_type:"VARIATION",subject_id:uuid(297),state:"PENDING",version:2,
        title:"Revised allowance",amount_minor:250000,currency:"NGN",detail:{cost_before_minor:1200000,cost_after_minor:1450000,variation:{title:"Second site visit"}},
        digest:"b".repeat(64),decided_at:null,reason:""};
      if(path===root+"/escalations"||path===root+"/approvals"){
        assert.equal(auth,"Bearer scope-"+holder);
        return output(200,{items:[path.endsWith("approvals")?review:warning],next_cursor:null});
      }
      if(path===professional+"/escalations/"+warning.id+"/acknowledge"){
        assert.equal(auth,"Bearer scope-"+holder);assert.ok(req.headers["idempotency-key"]);
        return output(200,{...warning,version:2,state:"ACKNOWLEDGED",acknowledged_at:"2026-03-01T10:00:00Z"});
      }
      if(path===professional+"/approvals/"+review.id+"/decide"){
        assert.equal(auth,"Bearer scope-"+holder);assert.ok(req.headers["idempotency-key"]);
        assert.equal(input.digest,review.digest);assert.equal(input.reason,"Access agreed");
        return output(200,{...review,version:3,state:input.approve?"APPROVED":"DECLINED",decided_at:"2026-03-02T10:00:00Z"});
      }
    }
    if(path.startsWith(professional+"/mandates")){
      assert.equal(auth,"Bearer scope-"+holder);
      const root=professional+"/mandates";
      const pending={id:uuid(236),title:"Test valuation mandate",version:2,state:"ACTIVE",request_id:quote.id,service:"VALUATION",jurisdiction:"NG",
        currency:"NGN",fee_minor:5000000,expense_cap_minor:200000,source_fee:false,property_label:"Test apartment",property_ref:companyCharge?propertyA:propertyB,
        client_accepted_by:"Test Client",client_accepted_at:"2026-03-01T10:00:00Z",provider_accepted_at:"2026-03-01T12:00:00Z",
        starts_on:null,ends_on:"2030-04-04T00:00:00Z",end_reason:"",completed_at:null};
      const route=root+"/"+pending.id;
      const change={id:uuid(237),mandate_id:pending.id,state:"PROPOSED",version:1,digest:"c".repeat(64),kind:"EXPENSE_CAP",
        description:"Include travel for a second site visit",amount_minor:150000,ends_on:null,answered_at:null};
      const ended={...pending,id:uuid(416),state:"COMPLETED",title:"Original valuation"};
      pending.lead_id=uuid(239);
      if(path===root)return output(200,{items:[pending,ended],next_cursor:null});
      if(path===root+"/"+ended.id)return output(200,{...ended,members:[],changes:[]});
      if(path===root+"/"+ended.id+"/evidence"){
        const shared={id:uuid(417),mandate_id:ended.id,label:"Client instructions",category:"LETTER",state:"ACCEPTED",version:2,revision:1,client_visible:true,
          confidentiality:"STANDARD",required:false,requested_from:"CLIENT",media_id:uuid(418),mime_type:"application/pdf",size_bytes:150,sha256:"c".repeat(64),due_on:null,reason:"",provenance:"Client"};
        return output(200,{items:[shared,{...shared,id:uuid(419),label:"Restricted file",state:"QUARANTINED"}]});
      }
      if(path===root+"/"+ended.id+"/handover"){
        assert.deepEqual(input,{to_mandate:pending.id,evidence_ids:[uuid(417)],report_ids:[],reason:"Continue the appraisal"});
        assert(req.headers["idempotency-key"]);
        return output(201,{...input,id:uuid(420),from_mandate:ended.id,created_at:"2026-03-01T10:00:00Z"});
      }
      if(path===route)return output(200,{...pending,members:[{mandate_id:pending.id,account_id:uuid(239),role:"LEAD",discipline:"VALUATION",active:true}],changes:[change]});
      if(path===route+"/changes/"+change.id+"/answer"){
        assert.equal(input.accept,true);assert.equal(input.digest,change.digest);assert.ok(req.headers["idempotency-key"]);
        return output(409,"TERMS_CHANGED");
      }
    }
    const reviewPath=professional+"/requests/"+quote.id;
    const issued={id:uuid(273),request_id:quote.id,revision:2,state:"ISSUED",basis:"MILESTONE",amount_minor:5000000,
      currency:"NGN",assumptions:"Safe access",reliance:"Client only",exclusions:"No legal opinion",expense_policy:"Pre-approved",
      cancellation_terms:"Before the visit",expense_cap_minor:250000,no_show_fee_minor:50000,starts_on:null,
      ends_on:"2032-05-04T00:00:00Z",valid_until:"2032-03-04T12:00:00Z",digest:"a".repeat(64),deliverables:["Signed valuation"],
      lines:[{code:"WORK",description:"Inspect property",component:"MILESTONE",hours:"",rate_minor:0,due_on:"",amount_minor:5000000}]};
    if(path===reviewPath||path.startsWith(reviewPath+"/")||path.startsWith(professional+"/quotes/")){
      assert.equal(auth,"Bearer scope-"+home);
      if(req.method==="POST")assert.ok(req.headers["idempotency-key"]);
      if(path===reviewPath)return output(200,{...quote,state:"QUOTED",quotes:[issued],messages:[],client_id:uuid(281),
       conflict:"CLEAR",mandate_id:null,property_ref:propertyB,property_label:"Test apartment"});
      if(path===reviewPath+"/conflict")return output(200,{id:uuid(274),request_id:quote.id,parties:[],interests:[],findings:[],
       statement:"The valuer has reviewed the parties.",outcome:"CLEAR",digest:"b".repeat(64),waived_at:null,waived_by:""});
      if(path===professional+"/quotes/"+issued.id+"/accept"){
       assert.equal(input.digest,issued.digest);assert.equal(input.capacity,"Property owner");
       return output(201,{id:uuid(275),quote_id:issued.id,request_id:quote.id,terms_digest:issued.digest,fee_minor:issued.amount_minor,
         currency:issued.currency,state:"PENDING"});
      }
    }
    if (path === professional + "/requests") {
      assert.equal(auth, `Bearer scope-${home}`);
      if (req.method === "POST") {
        assert.equal(input.origin_type, "PROPERTY_ENQUIRY");
        assert.equal(input.origin_id, req.headers["idempotency-key"]);
        assert.equal(input.property_ref, propertyB);
        return output(201, quote);
      }
      return output(200, { items: [quote], next_cursor: null });
    }
    const issue = {
      id: uuid(51), property_id: draft.id, status: "OPEN", title: "Test water leak",
      description: "Fixture water leak in the kitchen.", priority: "HIGH", category: "PLUMBING",
      responsibility: "OWNER", version:1, currency:"NGN", created_at: "2026-01-15T12:00:00Z",
    };
    if (path === "/api/v1/owner/maintenance" && req.method === "POST") {
      assert.equal(auth, "Bearer fixture-owner-token");
      assert.equal(input.property_id, draft.id);
      assert.equal(input.priority, issue.priority);
      state.repairState=issue;
      return output(201, issue);
    }
    const requestPath="/api/v1/owner/maintenance/"+issue.id;
    if(path===requestPath||path.startsWith(requestPath+"/")){
      assert.equal(auth,"Bearer fixture-owner-token");
      if(req.method==="GET")return output(200,state.repairState??issue);
      assert.ok(req.headers["idempotency-key"]);
      if(req.method==="PATCH"){
        assert.equal(req.headers["if-match"],'"1"');
        assert.equal(input.budget_minor,1500000);
        assert.equal(input.responsibility,"OWNER");
        state.repairState={...issue,...input,version:2,status:"TRIAGED"};
      }else if(path===requestPath+"/request-quotes"){
        assert.equal(input.sourcing,"SELF_SOURCED");
        state.repairState={...state.repairState,sourcing:input.sourcing,version:3,status:"QUOTING"};
      }else return output(409,"VERSION_CONFLICT");
      return output(200,state.repairState);
    }
    const stay={id:uuid(52),property_id:draft.id,listing_id:uuid(30),status:"CONFIRMED",
      check_in:"2026-12-30",check_out:"2027-01-02",guests:2,version:4,total_minor:9000000,extensions_total_minor:1500000,currency:"NGN",
      payment_collection:"PLATFORM",paid_minor:9000000,refund_due_minor:0,refunded_minor:0,
      guest_list:[{id:uuid(221),primary:true,display_name:"Test lead guest",verification_status:"PENDING"}]};
    const stayPath="/api/v1/owner/shortlet/bookings/"+stay.id;
    if(path===stayPath){
      assert.equal(auth,"Bearer fixture-owner-token");
      if(req.method==="PATCH"){
        assert.equal(input.action,"CHECK_IN");
        assert.equal(req.headers["if-match"],'"4"');
        return output(422,"GUEST_VERIFICATION_REQUIRED");
      }
      return output(200,stay);
    }
    if(path==="/api/v1/owner/listings/"+stay.listing_id+"/shortlet/turnover"){
      assert.equal(auth,"Bearer fixture-owner-token");assert.equal(url.searchParams.get("booking_id"),stay.id);
      return collection([{id:uuid(223),listing_id:stay.listing_id,booking_id:stay.id,version:1,job_type:"INSPECTION",
        status:"SCHEDULED",scheduled_for:"2026-12-30T10:00:00Z",checklist:["Inspect bedding"],assignee_type:"OWNER",evidence_media_ids:[]}]);
    }
    if(path===stayPath+"/damage-claims"){
      assert.equal(auth,"Bearer fixture-owner-token");
      return collection([{id:uuid(224),booking_id:stay.id,version:1,status:"GUEST_ACCEPTED",items:[],currency:"NGN",
        claimed_minor:450000,paid_minor:0,settlement:"PLATFORM",respond_by:"2027-01-03T11:00:00Z"}]);
    }
    if (path === "/api/v1/owner/maintenance" || path === "/api/v1/owner/shortlet/bookings") {
      assert.equal(auth, "Bearer fixture-owner-token");
      const data = path.endsWith("bookings") ? [stay] : [];
      res.writeHead(200, { "Content-Type": "application/json" });
      return res.end(JSON.stringify({ data, page: { has_more: false, next_cursor: null } }));
    }
    const report = {
      id: uuid(60), report_type: "PORTFOLIO", from: "2026-01-01", to: "2026-01-31",
      status: "QUEUED", created_at: "2026-01-31T12:00:00Z",
    };
    if (path === "/api/v1/owner/reports/portfolio") {
      assert.equal(auth, "Bearer fixture-owner-token");
      assert.equal(url.searchParams.get("from"), report.from);
      return output(200, {
        from: report.from, to: report.to, properties: 1, rentable_units: 2, occupied_units: 1, occupancy_bps: 5000,
        rent_due: { NGN: 1200000 }, rent_collected: { NGN: 900000 }, arrears: { NGN: 300000 },
        deposits_held: {}, maintenance_spend: {}, professional_fees: {}, net_income: { NGN: 900000 },
        sources: "Test portfolio data from the isolated fixture.",
      });
    }
    if (path === "/api/v1/owner/reports/export") {
      assert.equal(auth, "Bearer fixture-owner-token");
      assert.equal(input.from, report.from);
      assert.equal(input.to, report.to);
      return output(202, report);
    }
    if (path === "/api/v1/owner/reports/" + report.id) {
      assert.equal(auth, "Bearer fixture-owner-token");
      return output(200, {
        ...report, status: "READY", download_url: `http://127.0.0.1:${port}/fixture-report.pdf`,
        download_expires_at: "2035-01-01T00:00:00Z",
      });
    }
    if (path === "/api/v1/owner/reports") {
      res.writeHead(200, { "Content-Type": "application/json" });
      return res.end(JSON.stringify({ data: [], page: { has_more: false, next_cursor: null } }));
    }
    if (path === root + "/auth/logout") return output(204);
    return output(404, "NOT_FOUND");
  } catch {
    return output(500, "FIXTURE_ASSERTION_FAILED");
  }
}).listen(port, "127.0.0.1");
