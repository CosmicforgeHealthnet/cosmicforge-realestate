"use client";

import {useRef,useState,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {call} from "@/lib/browser-api";
import type {StructureKind,StructureRecord,StructurePage} from "@/lib/structure-data";
import type {Authority} from "@/lib/governance";
import type {Workspace} from "@/lib/contracts";
import {words} from "./dashboard";
import {Button,Field,Problem} from "./ui";

const title={regions:"Region",branches:"Branch",departments:"Department",teams:"Team"};
const child={regions:"branches",branches:"departments",departments:"teams",teams:null} as const;
const parent={regions:null,branches:"regions",departments:"branches",teams:"departments"} as const;
export function CompanyStructure({workspace,member,back}:{workspace:Workspace;member:Authority;back:()=>void}){
 const workspaceId=workspace.id;
 const [kind,pick]=useState<StructureKind>("regions");
 const [status,filter]=useState("");
 const [offset,page]=useState(0);
 const [selected,open]=useState<string>();
 const [edit,show]=useState<{target:StructureKind;existing?:StructureRecord;under?:StructureRecord}>();
 const [error,fail]=useState<unknown>();
 const [busy,send]=useState(false);
 const [notice,tell]=useState("");
 const token=useRef({key:"",intent:""});
 const rows=useQuery({queryKey:["company-hierarchy",workspaceId,kind,status,offset],enabled:!selected&&!edit,
  queryFn:({signal})=>call<StructurePage>("company-units",{workspaceId,kind,status:status||undefined,offset},signal)});
 const item=useQuery({queryKey:["company-unit",workspaceId,kind,selected],enabled:!!selected&&!edit,refetchOnWindowFocus:false,
  queryFn:({signal})=>call<StructureRecord>("company-unit",{workspaceId,kind,reference:selected},signal)});
 const company=member.grants.filter(g=>g.capability==="hierarchy:write"&&g.scope_kind==="COMPANY"&&g.scope_id===member.org);
 const admin=company.some(g=>!g.deny)&&!company.some(g=>g.deny);
 function reset(k=kind){pick(k);open(undefined);filter("");page(0);show(undefined);fail(undefined);tell("");}
 const target=edit?.target??kind,existing=edit?.existing,r=item.data;
 const next=child[kind],above=parent[kind];
 async function save(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  if(!edit||busy)return;
  const form=new FormData(e.currentTarget);
  const fields={workspaceId,kind:target,reference:existing?.id,version:existing?.version,parent:edit.under?.id,parentVersion:edit.under?.version,name:form.get("name"),
   status:form.get("status")||undefined,timezone:form.get("zone")||undefined,currency:form.get("currency")||undefined};
  const key=JSON.stringify(fields);
  if(token.current.key!==key)token.current={key,intent:v7()};
  fail(undefined);send(true);
  try{
   const result=await call<StructureRecord>("company-save-unit",{...fields,intent:token.current.intent});
   token.current.key="";reset(target);open(result.id);tell(result.name+" · Saved revision "+result.version);
   if(selected===result.id)await item.refetch();
  }catch(e){fail(e);}finally{send(false);}
 }
 return <section className="panel stack practice-view proposal-review">
  <div className="split"><h2>Company structure</h2><Button variant="ghost" disabled={busy} onClick={back}>Back to my authority</Button></div>
  <p>{workspace.name} · {member.role_name}</p>
  {notice&&<p role="status">{notice}</p>}
  {edit?<form className="stack" onSubmit={save}>
   <h3>{existing?"Edit":"Add"} {title[target].toLowerCase()}</h3>
   {edit.under&&<p>Under {edit.under.name} · {edit.under.id}</p>}
   {existing&&<p>Revision {existing.version} · {existing.id}</p>}
   <Field name="name" label={title[target]+" name"} required maxLength={200} defaultValue={existing?.name}/>
   {target==="branches"&&<>
    <p>Blank fields inherit company defaults for a new branch. These are operating settings for this branch.</p>
    <Field name="zone" label="Time zone" maxLength={100} defaultValue={existing?.timezone} placeholder="Africa/Lagos"/>
    <Field name="currency" label="Operating currency" maxLength={3} pattern="[A-Z]{3}" defaultValue={existing?.currency} placeholder="NGN"/>
   </>}
   {existing&&admin&&<label className="field">Operating status<select name="status" defaultValue={existing.status}>
    <option value="ACTIVE">Active</option>{target==="branches"&&<option value="SUSPENDED">Suspended</option>}<option value="ARCHIVED">Archived</option></select></label>}
   <label><input type="checkbox" required/> I reviewed the company and these changes. Status changes can affect staff access.</label>
   <Problem value={error}/>
   <div className="cluster"><Button type="submit" disabled={busy}>Save {title[target].toLowerCase()}</Button><Button disabled={busy} variant="ghost" onClick={()=>{show(undefined);fail(undefined);}}>Cancel</Button></div>
  </form>:selected?<>
   <Button variant="ghost" onClick={()=>{open(undefined);tell("");}}>Back to {kind}</Button>
   {item.isFetching&&<p role="status">Reading record…</p>}
   {item.isError?<><Problem value={item.error}/><Button onClick={()=>item.refetch()}>Retry</Button></>:r&&<>
    <div className="proposal-brief"><p>{title[kind]} · {words(r.status)}</p><h3>{r.name}</h3>
     <p>Revision {r.version} · {r.id}</p>
     {r.timezone&&<p>{r.timezone} · {r.currency}</p>}
     {above&&(r.region_id||r.branch_id||r.department_id)&&<p>{title[above]} · {r.region_id??r.branch_id??r.department_id}</p>}
    </div>
    {r.editable&&<div className="cluster"><Button variant="secondary" onClick={()=>{tell("");show({target:kind,existing:r});}}>Edit {title[kind].toLowerCase()}</Button>
     {next&&r.status==="ACTIVE"&&<Button onClick={()=>{tell("");show({target:next,under:r});}}>Add {title[next].toLowerCase()}</Button>}</div>}
   </>}
  </>:<>
   <div className="cluster">{(Object.keys(title) as StructureKind[]).map(k=><Button variant={kind===k?"primary":"secondary"} key={k} aria-pressed={kind===k} onClick={()=>reset(k)}>{words(k)}</Button>)}</div>
   <div className="split">
    <label className="field">Status<select value={status} onChange={e=>{filter(e.target.value);page(0);}}>
     <option value="">All statuses</option><option value="ACTIVE">Active</option>{kind==="branches"&&<option value="SUSPENDED">Suspended</option>}<option value="ARCHIVED">Archived</option>
    </select></label>
    {admin&&rows.data?.canAdd&&!rows.isError&&(kind==="regions"||kind==="branches")&&<Button onClick={()=>show({target:kind})}>{kind==="regions"?"Add region":"Add branch without region"}</Button>}
   </div>
   {above&&rows.data?.canAdd&&<p>To add a {title[kind].toLowerCase()} under a {title[above].toLowerCase()}, open an active record in {words(above)}.</p>}
   {rows.isFetching&&<p role="status">Loading {kind}…</p>}
   {rows.isError?<><Problem value={rows.error}/><Button onClick={()=>rows.refetch()}>Retry</Button></>:rows.data&&<>
    {!rows.data.items.length&&<p>No visible {kind} on this page.</p>}
    <ul className="section-list">{rows.data.items.map(v=><li className="split" key={v.id}>
     <div><strong>{v.name}</strong><p>{words(v.status)} {v.currency&&" · "+v.currency+" · "+v.timezone}</p></div>
     <Button variant="secondary" aria-label={"Open "+v.name} onClick={()=>open(v.id)}>View details</Button></li>)}</ul>
    <div className="cluster">{offset>0&&<Button variant="ghost" onClick={()=>page(offset-20)}>Previous page</Button>}{rows.data.next!=null&&<Button onClick={()=>page(rows.data!.next!)}>Next page</Button>}</div>
   </>}
  </>}
 </section>;
}
