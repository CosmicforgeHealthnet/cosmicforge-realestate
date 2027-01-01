"use client";
import {useRef,useState,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {ApiProblem,call} from "@/lib/browser-api";
import type {CompanyOffer,OfferDetail,OfferSite,OfferSites} from "@/lib/company-offers";
import type {Workspace} from "@/lib/contracts";
import {Button,Field,Problem} from "./ui";
import {ContactStepUp} from "./account-security";
import {words} from "./dashboard";

const groups={PROPERTY:"Properties",PARCEL:"Land parcels",DEVELOPMENT:"Developments"};
const kinds={PROPERTY:["RENT","SALE","COMMERCIAL_LEASE"],PARCEL:["LAND_SALE","LAND_LEASE"],DEVELOPMENT:["OFF_PLAN"]};
const labels={SUBMIT:"Submit for review",PUBLISH:"Publish on Marketplace",PAUSE:"Pause offer",RESUME:"Resume publication",COMPLETE:"Record completion",WITHDRAW:"Withdraw offer",RETURN:"Return for changes",CREATE:"Save draft"};
const money=(currency:string,n:number)=>new Intl.NumberFormat("en-NG",{currency,style:"currency"}).format(n/10**digits(currency));
function digits(currency:string){return new Intl.NumberFormat("en-NG",{currency,style:"currency"}).resolvedOptions().maximumFractionDigits??2;}
function minor(raw:string,currency:string){
 const d=digits(currency),[whole,part=""]=raw.split(".");
 if(!/^\d+(\.\d+)?$/.test(raw)||part.length>d)throw new ApiProblem(400,"OFFER_PRICE");
 const value=Number(whole+part.padEnd(d,"0"));
 if(!Number.isSafeInteger(value)||value>1e15)throw new ApiProblem(400,"OFFER_PRICE");
 return value;
}
type Stage=keyof typeof labels;
export function CompanyOffers({workspace}:{workspace:Workspace}){
 const workspaceId=workspace.id;
 const [scope,group]=useState<OfferSite["scope"]>("PROPERTY"),[site,pick]=useState<OfferSite>();
 const [start,page]=useState(0),[after,cursor]=useState<string>(),[q,search]=useState("");
 const sites=useQuery({queryKey:["offer-sites",workspaceId,scope,start,after,q],enabled:!site,
  queryFn:({signal})=>call<OfferSites>("offer-sites",{workspaceId,scope,start,after,q},signal)});
 function reset(){page(0);cursor(undefined);search("");}
 if(site)return <Register site={site} workspace={workspace} close={()=>pick(undefined)}/>;
 return <section className="panel stack">
  <h2>Offer a place on Marketplace</h2>
  <p>{workspace.name} · Select a place to review terms, prepare a draft or manage a published offer.</p>
  <div className="cluster">{(Object.keys(groups) as OfferSite["scope"][]).map(k=><Button aria-pressed={scope===k} key={k} variant={scope===k?"primary":"secondary"} onClick={()=>{reset();group(k);}}>{groups[k]}</Button>)}</div>
  {scope!=="PROPERTY"&&<form key={scope} className="cluster" onSubmit={e=>{e.preventDefault();page(0);search(String(new FormData(e.currentTarget).get("q")).trim());}}>
   <Field name="q" label="Name or code" type="search" maxLength={120}/><Button type="submit">Search inventory</Button>
  </form>}
  {sites.isPending&&<p role="status">Checking your inventory access…</p>}
  <Problem value={sites.error}/>
  {sites.isError&&<Button onClick={()=>sites.refetch()}>Check again</Button>}
  {sites.isSuccess&&<>
   {!sites.data.items.length&&<p>No places available for offers on this page.</p>}
   <ul className="section-list">{sites.data.items.map(n=><li className="split" key={n.source}><div><strong>{n.name}</strong><p className="caption muted">{words(n.scope)} · {n.source.slice(-8)}</p></div><Button variant="secondary" onClick={()=>pick(n)}>Offers for {n.name}</Button></li>)}</ul>
   <div className="cluster">{after&&<Button variant="ghost" onClick={reset}>First properties</Button>}
   {sites.data.next&&<Button onClick={()=>cursor(sites.data.next)}>More properties</Button>}
   {start>0&&<Button variant="ghost" onClick={()=>page(start-20)}>Previous inventory</Button>}
   {scope!=="PROPERTY"&&start<100000&&<Button variant="ghost" onClick={()=>page(start+20)}>Next inventory page</Button>}</div>
  </>}
 </section>;
}
function PublicValue({name,value,currency}:{name:string;value:unknown;currency:string}){
 if(value==null)return null;
 if(Array.isArray(value))return value.length?<ul>{value.map((v,i)=><li key={i}><PublicValue name={name} value={v} currency={currency}/></li>)}</ul>:<span>None listed</span>;
 if(typeof value==="object")return <dl>{Object.entries(value).map(([field,v])=><div key={field}><dt>{words(field.replace(/_minor$/,""))}</dt><dd><PublicValue name={field} value={v} currency={currency}/></dd></div>)}</dl>;
 if(typeof value==="boolean")return value?"Yes":"No";
 return name.endsWith("_minor")&&typeof value==="number"?money(currency,value):String(value);
}
function Register({site,workspace,close}:{site:OfferSite;workspace:Workspace;close:()=>void}){
 const {scope,place,source}=site,key={scope,place,source,workspaceId:workspace.id};
 const [record,open]=useState<string>(),[stage,select]=useState<Stage>(),[filter,status]=useState(""),[offset,page]=useState(0);
 const [kind,purpose]=useState(kinds[scope][0]),[busy,wait]=useState(false),[error,fail]=useState<unknown>(),[notice,tell]=useState(""),[secure,unlock]=useState(false);
 const last=useRef({key:"",intent:""}),head=useRef<HTMLHeadingElement>(null);
 const list=useQuery({queryKey:["offer-page",key,filter,offset],enabled:!record&&!stage,staleTime:0,
  queryFn:({signal})=>call<{items:CompanyOffer[]}>("offer-page",{...key,state:filter||undefined,offset},signal)});
 const view=useQuery({queryKey:["offer-view",key,record],enabled:!!record,staleTime:0,refetchOnWindowFocus:false,
  queryFn:({signal})=>call<OfferDetail>("offer-view",{...key,record},signal)});
 const r=view.isSuccess&&!view.isFetching?view.data.record:undefined,create=stage==="CREATE";
 const proof=stage==="PUBLISH"||error instanceof ApiProblem&&["MFA_REQUIRED","STEP_UP_REQUIRED"].includes(error.code);
 const sale=["OFF_PLAN","SALE","LAND_SALE"].includes(kind);
 function go(id?:string,next?:Stage){open(id);select(next);fail(undefined);unlock(false);tell("");head.current?.focus();}
 async function save(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  if(!stage||busy||proof&&!secure)return;
  wait(true);fail(undefined);
  try{
   const data=new FormData(e.currentTarget),text=(k:string)=>String(data.get(k)??"").trim(),csv=(k:string)=>text(k).split(/[,\n]+/).map(x=>x.trim()).filter(Boolean);
   const currency=text("currency"),fee=(k:string)=>text(k)?minor(text(k),currency):undefined;
   const content={description:text("description"),property_type:text("property_type"),city:text("city"),state_region:text("state_region"),country_code:text("country_code").toUpperCase(),
    media:csv("media"),land_area_sqm:Number(text("land_area_sqm"))||undefined,features:csv("features"),floor_area_sqm:Number(text("floor_area_sqm"))||undefined,completion_on:text("completion_on")||undefined};
   const payload={...key,reason:text("reason"),confirmed:true,...(create?{kind,title:text("title"),currency,amount_minor:minor(text("amount"),currency),subject_id:text("unit")||undefined,
     attributes:{...content,terms:{frequency:text("frequency"),term_months:Number(text("term"))||undefined,deposit_minor:fee("deposit"),service_charge_minor:fee("service"),agency_fee_minor:fee("agency"),legal_fee_minor:fee("legal"),undisclosed_charges:csv("charges"),permitted_use:csv("use")}}}:
     {record,version:r?.version,action:stage,reference:text("reference")||undefined,attributes:stage==="SUBMIT"?content:undefined})};
   const signature=JSON.stringify(payload);
   if(last.current.key!==signature)last.current={key:signature,intent:v7()};
   const item=await call<CompanyOffer>(create?"offer-draft":"offer-move",{...payload,intent:last.current.intent});
   go(item.id);tell(item.title+" · "+words(item.state));last.current={key:"",intent:""};
   if(record===item.id)await view.refetch();
  }catch(err){fail(err);unlock(false);}finally{wait(false);}
 }
 const attr=(name:string)=>String(r?.attributes[name]??"");
 const media=r?.attributes.media?.join(", ");
 return <section className="panel stack wrap-anywhere">
  <div className="split"><div><p className="caption muted">{workspace.name} · {words(scope)}</p><h2 tabIndex={-1} ref={head}>{site.name}</h2></div>
  <Button disabled={busy} variant="ghost" onClick={()=>stage?go(record):record?go():close()}>{stage?"Cancel changes":record?"All offers":"Choose another place"}</Button></div>
  <Problem value={error??(record?view.error:!stage?list.error:null)}/>
  {notice&&<p role="status">{notice}</p>}
  {!record&&!stage&&<>
   <div className="split"><label className="field">Offer status<select value={filter} onChange={e=>{status(e.target.value);page(0);}}><option value="">All statuses</option>{["DRAFT","IN_REVIEW","PUBLISHED","PAUSED","WITHDRAWN","COMPLETED"].map(s=><option key={s} value={s}>{words(s)}</option>)}</select></label>
   {site.write&&<Button onClick={()=>go(undefined,"CREATE")}>New offer</Button>}</div>
   {list.isFetching&&<p role="status">Loading offers…</p>}{list.isError&&<Button onClick={()=>list.refetch()}>Retry offers</Button>}
   {list.isSuccess&&<>{!list.data.items.length&&<p>No matching offers on this page.</p>}
   <ul className="section-list">{list.data.items.map(o=><li className="split" key={o.id}><div><strong>{o.title}</strong><p>{money(o.currency,o.amount_minor)} · {words(o.attributes.terms.frequency)}</p><p className="caption muted">{words(o.kind)} · {words(o.state)}</p></div>
    <Button variant="secondary" onClick={()=>go(o.id)}>Review <span className="sr-only">{o.title}</span></Button></li>)}</ul>
    <div className="cluster">{offset>0&&<Button onClick={()=>page(offset-20)}>Previous offers</Button>}{list.data.items.length===20&&<Button onClick={()=>page(offset+20)}>Next offers</Button>}</div></>}
  </>}
  {record&&view.isFetching&&<p role="status">Checking offer and publication rights…</p>}
  {record&&view.isError&&<Button onClick={()=>view.refetch()}>Refresh offer</Button>}
  {record&&r&&view.data&&<>
   <header className="advice-head"><div><p className="caption">{words(r.kind)} · {words(r.state)} · Revision {r.version}</p><h3>{r.title}</h3></div><strong>{money(r.currency,r.amount_minor)} · {words(r.attributes.terms.frequency)}</strong></header>
   <p>{[attr("property_type"),attr("city"),attr("state_region"),attr("country_code")].filter(Boolean).join(" · ")}</p>
   <p>{attr("description")}</p>
   <p className="caption muted">Offer · {r.id}{r.subject_id?" · Unit "+r.subject_id:""}</p>
   <details open={stage==="PUBLISH"||stage==="RESUME"}><summary>Terms, charges and public content</summary>
   <dl className="section-list">{Object.entries({...r.attributes,...r.attributes.terms}).filter(([k,v])=>k!=="terms"&&v!=null).map(([k,v])=><div key={k}><dt>{words(k.replace(/_minor$/,""))}</dt><dd><PublicValue name={k} value={v} currency={r.currency}/></dd></div>)}</dl></details>
   <details><summary>Action history</summary><ol>{view.data.history.map((h,i)=><li key={i}>{new Date(h.created_at).toLocaleString("en-NG")} · {words(h.action)} · {words(h.to_state)}</li>)}</ol></details>
   {view.data.separated&&<p>An independent colleague must publish this submission.</p>}
   {!stage&&<div className="cluster">{view.data.moves.map(a=><Button key={a} variant={a==="SUBMIT"?"primary":"secondary"} onClick={()=>go(record,a)}>{labels[a]}</Button>)}
   <Button variant="ghost" onClick={()=>view.refetch()}>Refresh offer</Button></div>}
  </>}
  {stage&&(create||r)&&<>
   <form key={stage} className="stack advice-decision" onSubmit={save} onChange={e=>{const box=e.currentTarget.querySelector<HTMLInputElement>('[name="review"]');if(box&&box!==e.nativeEvent.target)box.checked=false;}}>
    <h3>{create?"Offer terms":labels[stage]}</h3>
    <fieldset disabled={busy} className="stack min-w-0">
    {create&&<>
     <label className="field">Offer type<select value={kind} onChange={e=>purpose(e.target.value)}>{kinds[scope].map(k=><option key={k} value={k}>{words(k)}</option>)}</select></label>
     <Field name="title" label="Public title" minLength={3} maxLength={200} required/>
     {scope!=="PARCEL"&&<Field name="unit" label="Unit reference" required={["RENT","OFF_PLAN"].includes(kind)}/>}
     <div className="cluster">
      <Field label="Price in major units" name="amount" inputMode="decimal" required/>
      <Field label="Currency" name="currency" defaultValue="NGN" pattern="[A-Z]{3}" required/>
      <label className="field">Frequency<select name="frequency" key={kind}>{[...(!sale?["MONTHLY","QUARTERLY","BIANNUAL","ANNUAL"]:[]),...(sale||kind==="LAND_LEASE"?["ONE_TIME"]:[])].map(f=><option key={f} value={f}>{words(f)}</option>)}</select></label>
     </div>
     {!sale&&<Field label="Term in months" type="number" min={1} max={1200} name="term"/>}
     <details><summary>Additional charges and use</summary><div className="stack">
      {["deposit","service","agency","legal"].map(n=><Field key={n} name={n} label={words(n)+(n==="deposit"?"":" fee")} inputMode="decimal"/>)}
      <Field label="Other charges to disclose, comma separated" name="charges"/>
      <Field label="Permitted uses, comma separated" name="use"/>
     </div></details>
    </>}
    {(create||stage==="SUBMIT")&&<>
     <h4>Public description</h4>
     <label className="field">Description<textarea name="description" rows={4} maxLength={6000} required={!create} minLength={create?0:40} defaultValue={attr("description")}/></label>
     <div className="cluster"><Field label="Property type" name="property_type" required minLength={2} defaultValue={attr("property_type")}/>
     <Field label="Town or city" name="city" minLength={2} required defaultValue={attr("city")}/>
     <Field label="State or region" name="state_region" minLength={2} required defaultValue={attr("state_region")}/>
     <Field label="Country code" name="country_code" pattern="[A-Za-z]{2}" required defaultValue={attr("country_code")||"NG"}/></div>
     {scope==="PARCEL"?<Field label="Land area (m²)" name="land_area_sqm" type="number" min="0.01" step="any" required={!create} defaultValue={attr("land_area_sqm")}/>:<Field label="Floor area (m²)" name="floor_area_sqm" type="number" min="0.01" step="any" defaultValue={attr("floor_area_sqm")}/>}
     {scope==="DEVELOPMENT"&&<Field type="date" name="completion_on" label="Expected completion" defaultValue={attr("completion_on")}/>}
     <Field label="Features, comma separated" name="features" defaultValue={attr("features")}/>
     <Field label="Company photo or plan references, comma separated" name="media" defaultValue={media} required={!create}/>
     <p>Use only files cleared for public viewing. Review requires a description of 40 characters and at least one approved file.</p>
    </>}
    {stage==="COMPLETE"&&<Field name="reference" label="Signed contract reference" required minLength={3} maxLength={300}/>}
    {["PUBLISH","RESUME"].includes(stage)&&<p className="alert">This will make the offer and its media public if the authority, legal and availability checks pass.</p>}
    {stage==="WITHDRAW"&&<p className="alert">Withdrawal ends this offer. You cannot reopen it.</p>}
    <Field name="reason" label="Audit reason" required minLength={3} maxLength={2000}/>
    <label><input type="checkbox" name="review" required/> I confirm the offer details and action for {site.name}</label></fieldset>
    <Button type="submit" disabled={busy||proof&&!secure}>{create?labels.CREATE:"Confirm "+labels[stage].toLowerCase()}</Button>
   </form>
   {proof&&!secure&&<ContactStepUp busy={busy} onConfirm={async(method,code,challenge_id)=>{wait(true);try{await call("step-up",{method,code,challenge_id});unlock(true);fail(undefined);}catch(e){fail(e);}finally{wait(false);}}}/>}
  </>}
 </section>;
}
