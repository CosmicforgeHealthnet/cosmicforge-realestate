"use client";
import {useRef,useState,type FormEvent} from "react";
import {useQuery,useQueryClient} from "@tanstack/react-query";
import {v7} from "uuid";
import {ChevronRight,Layers3,Plus,Search} from "lucide-react";
import {ApiProblem,call} from "@/lib/browser-api";
import type {Authority} from "@/lib/governance";
import type {StructurePage} from "@/lib/structure-data";
import type {Workspace} from "@/lib/contracts";
import type {StockNode,StockHistory} from "@/lib/company-inventory";
import {inventoryTypes as types} from "@/lib/inventory-types";
import {allKinds,attributes,nested,parentOf,permits,states,type Kind} from "@/lib/inventory";
import {Button,Field,Problem} from "./ui";
import {ContactStepUp} from "./account-security";
import {words} from "./dashboard";

type Context={workspaceId:string;member:Authority;kinds:Kind[]};
type Source={kind:Kind;parent?:StockNode};
const ref=(n?:StockNode)=>n&&({kind:n.kind,id:n.id,version:n.version});
const available=(n:StockNode)=>!["ARCHIVED","RETIRED"].includes(n.state);
const write=(k:Kind)=>types[k].capability+":write";

export function CompanyInventory({workspace}:{workspace:Workspace}){
 const workspaceId=workspace.id;
 const access=useQuery({queryKey:["stock-access",workspaceId],queryFn:({signal})=>call<Authority>("my-authority",{workspaceId},signal)});
 const member=access.data;
 const kinds=member?allKinds.filter(k=>permits(member,types[k].capability+":read")):[];
 return <section className="panel stack">
  <header><p className="caption">{workspace.name} · Company inventory</p><h2>Sites and spaces</h2></header>
  {access.isPending?<p role="status">Checking your access…</p>:access.error?<Problem value={access.error}/>:!kinds.length||!member?
   <p>You need inventory read access in this company.</p>:<Browser key={kinds.join()} context={{workspaceId,member,kinds}}/>}
 </section>;
}
function Pager({offset,page,more=true}:{offset:number;page:(n:number)=>void;more?:boolean}){
 return <div className="cluster"><Button variant="ghost" disabled={!offset} onClick={()=>page(offset-20)}>Previous</Button>
  <span>Page {offset/20+1}</span><Button variant="secondary" disabled={!more||offset>=100000} onClick={()=>page(offset+20)}>Next page</Button></div>;
}
function Browser({context}:{context:Context}){
 const {workspaceId,member,kinds}=context;
 const [{kind,parent},browse]=useState<Source>({kind:kinds.includes("PROPERTY")?"PROPERTY":kinds[0]});
 const [q,query]=useState(""),[state,filter]=useState(""),[offset,page]=useState(0);
 const [selected,open]=useState<string>(),[edit,form]=useState<{kind:Kind;before?:StockNode;parent?:StockNode;inside?:boolean}>();
 const [trail,remember]=useState<StockNode[]>([]);
 const [notice,announce]=useState("");
 const detail=useQuery({queryKey:["stock",workspaceId,kind,selected],enabled:!!selected&&!edit,gcTime:0,
  queryFn:({signal})=>call<StockNode>("stock-record",{workspaceId,kind,reference:selected},signal)});
 const list=useQuery({queryKey:["stock",workspaceId,kind,parent?.id,q,state,offset],enabled:!selected&&!edit,gcTime:0,
  queryFn:({signal})=>call<{items:StockNode[]}>("stock-index",{workspaceId,kind,parent:ref(parent),q,state:state||undefined,offset},signal)});
 function go(source:Source,id?:string){browse(source);open(id);page(0);query("");filter("");announce("");}
 function back(){
  const last=trail.at(-1);
  if(last){remember(trail.slice(0,-1));go({kind:last.kind},last.id);}
  else {open(undefined);announce("");}
 }
 const n=detail.data;
 if(edit)return <Editor context={context} {...edit} cancel={()=>form(undefined)} saved={row=>{
  if(edit.parent&&!edit.inside)remember([...trail,edit.parent]);
  form(undefined);go({kind:row.kind},row.id);announce(edit.before?"Record updated.":"Draft saved. Check its location before activation.");
 }}/>;
 if(selected)return <>
  <div className="cluster"><Button variant="ghost" onClick={back}>← {trail.at(-1)?.name??types[kind].title}</Button>
   <Button variant="ghost" onClick={()=>detail.refetch()}>Refresh record</Button></div>
  {notice&&<p role="status">{notice}</p>}
  {detail.error?<Problem value={detail.error}/>:!n?<p role="status">Opening record…</p>:<>
   <div><p className="caption">{words(kind)} · {n.code} · {words(n.state)}</p><h3>{n.name}</h3>
   <p>{n.currency} · {n.timezone} · {n.capacity_code&&words(n.capacity_code)+" · "}{n.property_id?"Property check":"Record check"} · {words(n.verification.status)}</p></div>
   <dl className="stock-facts">{Object.entries(n.attributes).filter(([,v])=>typeof v!=="object").map(([key,v])=><div key={key}><dt>{words(key)}</dt><dd>{String(v)}</dd></div>)}</dl>
   <details><summary>Record and parent references</summary><p>Record {n.id} · Version {n.version}</p><p>Branch {n.branch_id}</p>
   {n.parents?.map(p=><p key={p.edge_id}>{words(p.relation)} · {p.parent_id}</p>)}{n.room_type_id&&<p>Room type {n.room_type_id}</p>}</details>
   {available(n)&&permits(member,write(kind),n)&&<Button variant="secondary" onClick={()=>form({kind,before:n})}>Edit name and code</Button>}
   <div className="cluster">{kinds.filter(k=>nested(k,kind)).map(k=><Button variant="secondary" key={k} onClick={()=>{remember([...trail,n]);go({kind:k,parent:n});}}>View {types[k].title.toLowerCase()}</Button>)}</div>
   {available(n)&&<div className="cluster">{kinds.filter(k=>parentOf(k,kind)&&permits(member,write(k),n)).map(k=><Button key={k} variant="ghost" onClick={()=>form({kind:k,parent:n})}><Plus size={16}/> Add {words(k).toLowerCase()}</Button>)}</div>}
   {permits(member,"structure:read")&&<History workspaceId={workspaceId} n={n} key={n.id}/>}
  </>}
 </>;
 const add=permits(member,write(kind),parent);
 return <>
  {parent?<div><Button variant="ghost" onClick={back}>← {parent.name}</Button><h3>{types[kind].title}</h3></div>:
   <div className="cluster"><label>Inventory group <select value={kind} onChange={e=>go({kind:e.target.value as Kind})}>
   {kinds.map(k=><option key={k} value={k}>{types[k].title}</option>)}</select></label></div>}
  {add&&(parent||types[kind].root)?<Button onClick={()=>form({kind,parent,inside:!!parent})}><Plus size={18}/> Add {words(kind).toLowerCase()}</Button>:add&&
    <p>To add a {words(kind).toLowerCase()}, open its parent in {kinds.filter(k=>parentOf(kind,k)).map(k=>types[k].title).join(", ")||"an authorised group"}.</p>}
  <form key={kind} className="cluster" onSubmit={e=>{e.preventDefault();const p=new FormData(e.currentTarget);query(String(p.get("q")).trim());filter(String(p.get("state")));page(0);}}>
   <Field name="q" label="Name or code" type="search" defaultValue={q} maxLength={200}/>
   <label>Status <select name="state" defaultValue={state}><option value="">All statuses</option>{states.map(s=><option value={s} key={s}>{words(s)}</option>)}</select></label>
   <Button type="submit" variant="secondary"><Search size={16}/> Search inventory</Button>
  </form>
  {list.error?<Problem value={list.error}/>:!list.data?<p role="status">Finding records…</p>:<>
   {!list.data.items.length&&<p>No visible records on this page. Check the filters or try another page.</p>}
   <div className="stock-list">{list.data.items.map(row=><button type="button" className="stock-entry" key={row.id} onClick={()=>open(row.id)}>
    <Layers3 aria-hidden="true"/><span><strong>{row.name}</strong><small>{row.code} · {words(row.state)}{row.attributes.city?" · "+String(row.attributes.city):""}</small></span><ChevronRight aria-hidden="true"/>
   </button>)}</div>
   <Pager offset={offset} page={page}/>
  </>}
 </>;
}
function History({workspaceId,n}:{workspaceId:string;n:StockNode}){
 const [show,toggle]=useState(false),[offset,page]=useState(0);
 const log=useQuery({queryKey:["stock",workspaceId,"history",n.id,n.version,offset],enabled:show,gcTime:0,queryFn:({signal})=>
  call<{items:StockHistory[]}>("stock-history",{workspaceId,kind:n.kind,reference:n.id,offset},signal)});
 return <details onToggle={e=>toggle(e.currentTarget.open)}><summary>Change history</summary>
  {log.error?<Problem value={log.error}/>:!log.data?<p role="status">Loading changes…</p>:<>
   {log.data.items.map(e=><p key={e.id}>{words(e.operation)} · {new Date(e.created_at).toLocaleString("en-NG",{timeZone:n.timezone})} {n.timezone}<br/>Staff account {e.actor_id}</p>)}
   {!log.data.items.length&&<p>No changes on this page.</p>}<Pager offset={offset} page={page} more={log.data.items.length===20}/></>}
 </details>;
}
const numbers=["capacity","floor_number","length_mm","width_mm","height_mm","beds","latitude","longitude"];
function Editor({context,kind,before,parent,inside,cancel,saved}:{context:Context;kind:Kind;before?:StockNode;parent?:StockNode;inside?:boolean;cancel:()=>void;saved:(row:StockNode)=>void}){
 const {member,workspaceId}=context;
 const cache=useQueryClient();
 const root=!before&&!parent,property=parent?.kind==="PROPERTY"?parent.id:parent?.property_id;
 const [offset,page]=useState(0),[room,choose]=useState<StockNode>(),[branch,select]=useState("");
 const branches=useQuery({queryKey:["stock",workspaceId,"branches",offset],enabled:root&&permits(member,"hierarchy:read"),
  queryFn:({signal})=>call<StructurePage>("company-units",{workspaceId,kind:"branches",offset,status:"ACTIVE"},signal)});
 const rooms=useQuery({queryKey:["stock",workspaceId,"types",property,offset],enabled:!before&&kind==="ROOM"&&!!property&&context.kinds.includes("ROOM_TYPE"),
  queryFn:({signal})=>call<{items:StockNode[]}>("stock-index",{workspaceId,kind:"ROOM_TYPE",parent:{kind:"PROPERTY",id:property,version:parent?.version},q:"",offset},signal)});
 const [error,fail]=useState<unknown>(),[busy,wait]=useState(false),[proof,secure]=useState(false);
 const pending=useRef<{input:string;intent:string}>(undefined);
 const canEdit=before||parent||branch&&permits(member,write(kind),{kind:"BRANCH",id:branch});
 async function save(e:FormEvent<HTMLFormElement>){
  e.preventDefault();if(busy||proof||!canEdit)return;
  wait(true);fail(undefined);
  const form=new FormData(e.currentTarget),value=(k:string)=>String(form.get(k)??"").trim();
  const data={workspaceId,kind,name:value("name"),code:value("code"),...(before?
   {reference:before.id,version:before.version,reason:value("reason")}:
   {parent:ref(parent),inside:!!inside,branch:branch||undefined,room:ref(room),capacity_code:value("capacity_code")||undefined,
    attributes:Object.fromEntries(attributes(kind).filter(k=>value(k)).map(k=>[k,numbers.includes(k)?Number(value(k)):value(k)]))})};
  const input=JSON.stringify(data);
  if(pending.current?.input!==input)pending.current={input,intent:v7()};
  try{
   const row=await call<StockNode>(before?"stock-edit":"stock-draft",{...data,intent:pending.current.intent});
   await cache.invalidateQueries({queryKey:["stock",workspaceId],refetchType:"none"});
   saved(row);
  }catch(e){if(e instanceof ApiProblem&&["MFA_REQUIRED","STEP_UP_REQUIRED"].includes(e.code))secure(true);fail(e);}
  finally{wait(false);}
 }
 return <>
  <div className="split"><h3>{before?"Edit":"New"} {words(kind).toLowerCase()}</h3><Button disabled={busy} variant="ghost" onClick={cancel}>Cancel</Button></div>
  {parent&&<p>{parent.kind==="PORTFOLIO"&&types[kind].member?"Portfolio membership":"Located in"} · {parent.name} · {parent.code} · {parent.currency} · {parent.timezone}</p>}
  {root&&(permits(member,"hierarchy:read")?<><label>Operating branch <select value={branch} onChange={e=>select(e.target.value)}>
   <option value="">Select an active branch</option>{branches.data?.items.map(b=><option key={b.id} value={b.id} disabled={!permits(member,write(kind),{kind:"BRANCH",id:b.id})}>{b.name} · {b.currency}</option>)}</select></label>
   <Problem value={branches.error}/><Pager offset={offset} page={n=>{select("");page(n);}} more={branches.data?.next!=null}/></>:
   <Field label="Authorised branch reference" value={branch} onChange={e=>select(e.target.value.trim())}/>)}
  {!before&&kind==="ROOM"&&<><label>Room type <select value={room?.id??""} onChange={e=>choose(rooms.data?.items.find(n=>n.id===e.target.value))}>
   <option value="">No type selected</option>{rooms.data?.items.filter(available).map(t=><option key={t.id} value={t.id}>{t.name} · {t.code}</option>)}</select></label>
   <Problem value={rooms.error}/>{rooms.data&&<Pager offset={offset} page={n=>{choose(undefined);page(n);}}/>}</>}
  <form className="stack" onSubmit={save}>
   <div className="stock-facts"><Field label="Record name" name="name" required maxLength={200} defaultValue={before?.name}/>
    <Field label="Inventory code" name="code" required maxLength={80} pattern="[A-Za-z0-9][A-Za-z0-9._\-]{0,79}" title="Start with a letter or digit. Use letters, digits, dot, underscore or hyphen." defaultValue={before?.code}/></div>
   {before?<><p>Changes apply to version {before.version}. Structure and placement will stay the same.</p><Field label="Reason for change" name="reason" minLength={3} maxLength={2000} required/></>:
    <><Field label="Operating capacity code (optional)" name="capacity_code" maxLength={80}/>
    <details><summary>Location and specifications</summary><div className="stock-facts">{attributes(kind).map(k=>
     <Field key={k} label={words(k)} name={k} type={numbers.includes(k)?"number":"text"} step={["latitude","longitude"].includes(k)?"any":undefined}
      min={k==="floor_number"?-100:k==="latitude"?-90:k==="longitude"?-180:0} max={k==="floor_number"?10000:k==="latitude"?90:k==="longitude"?180:["beds","capacity"].includes(k)?100000:1e9}
      maxLength={500} pattern={k==="jurisdiction"?"[A-Z]{2}":k==="area_square_metres"?"(0|[1-9][0-9]{0,11})(\\.[0-9]{1,6})?":undefined}/>)}</div>
    <p className="caption">Enter both coordinates together. Use a two-letter jurisdiction such as NG.</p></details></>}
   <Problem value={error}/>
   <Button type="submit" disabled={busy||proof||!canEdit}>{busy?"Saving…":before?"Save changes":"Save inventory draft"}</Button>
  </form>
  {proof&&<ContactStepUp busy={busy} onConfirm={async(method,code,challenge_id)=>{wait(true);try{await call("step-up",{method,code,challenge_id});secure(false);fail(undefined);}catch(e){fail(e);}finally{wait(false);}}}/>}
 </>;
}
