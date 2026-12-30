"use client";

import {useRef,useState,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {call} from "@/lib/browser-api";
import {equipment,scheduleEdit,scheduleInput,type Equipment,type Observation,type Schedule} from "@/lib/facilities";
import type {Unit} from "@/lib/property-data";
import {Button,Field,Problem} from "./ui";
import {words} from "./dashboard";

const tabs={equipment:"Asset register",schedules:"Preventive schedules",observations:"Inspection reports"};
type Panel=keyof typeof tabs;
type Scope={workspaceId:string;propertyId:string};
type Entry=Equipment|Schedule|Observation;
type Editor={old?:Entry;asset?:Equipment};

export function Facilities({workspaceId,propertyId,editable}:Scope&{editable:boolean}){
 const scope={workspaceId,propertyId};
 const [panel,setPanel]=useState<Panel>("equipment");
 const [editor,setEditor]=useState<Editor>();
 const [filter,setFilter]=useState("");
 const [limit,setLimit]=useState(15);
 const [notice,setNotice]=useState("");
 const items=useQuery({queryKey:["facilities",workspaceId,propertyId,panel],
  queryFn:({signal})=>call<Entry[]>(panel,scope,signal)});
 function pick(next:Panel,edit?:Editor){
  setNotice("");setPanel(next);setLimit(15);setFilter("");setEditor(edit);
 }
 const rows=items.data?.filter(v=>("name" in v?v.name+" "+v.asset_type:"title" in v?v.title+" "+v.category:v.summary+" "+v.kind)
   .toLowerCase().includes(filter.trim().toLowerCase()));
 return <section className="panel stack">
  <div className="cluster">{(Object.keys(tabs) as Panel[]).map(t=>
   <Button key={t} variant={panel===t?"primary":"ghost"} aria-pressed={t===panel} onClick={()=>pick(t)}>{tabs[t]}</Button>)}</div>
  {notice&&<p role="status">{notice}</p>}
  {editor?<Edit key={panel+editor.old?.id} scope={scope} panel={panel} {...editor}
    close={()=>setEditor(undefined)} saved={async()=>{setEditor(undefined);setNotice("Saved. Refreshing records…");
      const res=await items.refetch();setNotice(res.isError?"Saved. Reload the list to see your change.":"Record saved.");}}/>:<>
   <div className="split"><h3>{tabs[panel]}</h3>
    {editable&&panel!=="observations"&&<Button onClick={()=>setEditor({})}>{panel==="equipment"?"Register asset":"New schedule"}</Button>}</div>
   {panel==="schedules"&&<p>Active schedules generate maintenance requests before the due date. A schedule does not authorise work or payment.</p>}
   {panel==="observations"&&<p>These reports do not establish ownership, boundaries or lease terms.</p>}
   <Problem value={items.error}/>
   {items.isError&&<Button onClick={()=>items.refetch()}>Reload records</Button>}
   {items.isLoading&&<p role="status">Loading records…</p>}
   {(items.data?.length??0)>0&&<Field type="search" label="Filter these records" value={filter} onChange={e=>{setFilter(e.target.value);setLimit(15);}}/>}
   {rows?.length===0&&<p>{filter?"No matching records.":"No records for this property yet."}</p>}
   {rows?.slice(0,limit).map(row=><article className="panel stack" key={row.id}>
    <div className="split"><strong>{"name" in row?row.name:"title" in row?row.title:row.summary}</strong><span>{words(row.status)}</span></div>
    {"name" in row?<>
     <p>{[words(row.asset_type),row.make,row.model,row.serial_number].filter(Boolean).join(" · ")}</p>
     {row.unit_id&&<p>Unit · <code>{row.unit_id}</code></p>}
     <dl className="lease-summary">
      <div><dt>Installed</dt><dd>{row.installed_on??"Unknown"}</dd></div>
      <div><dt>Warranty until</dt><dd>{row.warranty_until??"Unknown"}</dd></div>
      <div><dt>Last service</dt><dd>{row.last_serviced_on??"Unknown"}</dd></div>
      <div><dt>Service due</dt><dd>{row.next_service_due??"Unscheduled"}</dd></div>
     </dl>
     {editable&&<div className="cluster"><Button variant="secondary" onClick={()=>setEditor({old:row})}>Edit asset</Button>
      {row.status==="ACTIVE"&&<Button onClick={()=>pick("schedules",{asset:row})}>Schedule service</Button>}</div>}
    </>:"title" in row?<>
     <p>{words(row.category)} · {words(row.priority)} priority · Every {row.interval_days} days</p>
     <p>Next due {row.next_due_on} · {row.lead_days} days’ notice</p>
     {row.asset_id&&<p>Asset · <code>{row.asset_id}</code></p>}
     {row.last_generated_on&&<p>Last request generated {row.last_generated_on}</p>}
     {editable&&row.status!=="RETIRED"&&<Button variant="secondary" onClick={()=>setEditor({old:row})}>Edit schedule</Button>}
    </>:<>
     <p>{words(row.kind)} · {words(row.category)} · {words(row.reported_via)}</p>
     <p>{new Date(row.created_at).toLocaleString("en-NG")} · {row.evidence_media_ids?.length??0} evidence files</p>
     {editable&&!["APPROVED","CLOSED"].includes(row.status)&&<Button onClick={()=>setEditor({old:row})}>Review report</Button>}
    </>}
   </article>)}
   {rows&&rows.length>limit&&<Button variant="secondary" onClick={()=>setLimit(n=>n+15)}>Show more records</Button>}
  </>}
 </section>;
}

function Edit({panel,old,asset,scope,close,saved}:Editor&{panel:Panel;scope:Scope;close:()=>void;saved:()=>Promise<void>}){
 const item=old&&"name" in old?old:undefined;
 const plan=old&&"title" in old?old:undefined;
 const report=old&&"summary" in old?old:undefined;
 const [error,setError]=useState<unknown>();
 const [warning,warn]=useState("");
 const [busy,setBusy]=useState(false);
 const token=useRef({key:"",id:""});
 const units=useQuery({queryKey:["property-units",scope.workspaceId,scope.propertyId,false],
  queryFn:({signal})=>call<Unit[]>("unit-list",{...scope,archived:false},signal),enabled:panel==="equipment"});
 const assets=useQuery({queryKey:["facilities",scope.workspaceId,scope.propertyId,"equipment"],
  queryFn:({signal})=>call<Equipment[]>("equipment",scope,signal),enabled:panel==="schedules"&&!plan});
 async function save(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  if(busy)return;
  const form=new FormData(e.currentTarget);
  const read=(k:string)=>String(form.get(k)??"").trim();
  const code=(v:string)=>v.trim().toUpperCase().replace(/ +/g,"_");
  const period={title:read("title"),interval_days:Number(read("interval")),lead_days:Number(read("lead")),priority:read("priority")};
  const draft=panel==="equipment"?equipment.safeParse({
   name:read("name"),asset_type:code(read("category")),unit_id:read("unit")||undefined,make:read("make")||undefined,
   model:read("model")||undefined,serial_number:read("serial")||undefined,status:read("status"),
   installed_on:read("installed")||undefined,warranty_until:read("warranty")||undefined,last_serviced_on:read("last")||undefined,
   service_interval_days:Number(read("interval"))||undefined
  }):report?{success:true,data:{status:read("status")}}:plan?scheduleEdit.safeParse({...period,next_due_on:read("due"),status:read("status")}):
   scheduleInput.safeParse({...period,asset_id:read("asset")||undefined,category:code(read("category")),first_due_on:read("due")});
  if(!draft.success){warn("Check the dates, service interval and category. Use letters, numbers and underscores for category codes.");return;}
  const action=report?"observation-status":(panel==="equipment"?"equipment":"schedule")+(old?"-edit":"-add");
  const key=JSON.stringify([action,draft.data]);
  if(token.current.key!==key)token.current={key,id:crypto.randomUUID()};
  setBusy(true);setError(undefined);warn("");
  try{
   await call(action,{...scope,draft:draft.data,...(old?{recordId:old.id,version:old.version}:{intent:token.current.id})});
   await saved();
  }catch(err){setError(err);}finally{setBusy(false);}
 }
 return <form className="stack" onSubmit={save}><fieldset className="stack" disabled={busy}>
  {panel==="equipment"?<>
   <h3>{item?"Edit asset":"Register asset"}</h3>
   <Field name="name" label="Asset name" defaultValue={item?.name} maxLength={120} required/>
   <Field name="category" label="Asset type" placeholder="Generator" defaultValue={item?.asset_type} maxLength={40} required/>
   <label className="field">Location<select name="unit" defaultValue={item?.unit_id??""}>
    <option value="">Whole property</option>
    {item?.unit_id&&!units.data?.some(u=>u.id===item.unit_id)&&<option value={item.unit_id}>Current unit · {item.unit_id}</option>}
    {units.data?.map(u=><option key={u.id} value={u.id}>{u.label}</option>)}</select></label>
   <Problem value={units.error}/>
   <Field name="make" label="Manufacturer" defaultValue={item?.make??""} maxLength={80}/>
   <Field name="model" label="Model" defaultValue={item?.model??""} maxLength={80}/>
   <Field name="serial" label="Serial number" defaultValue={item?.serial_number??""} maxLength={80}/>
   <Field name="installed" label="Installation date" type="date" defaultValue={item?.installed_on??""}/>
   <Field name="warranty" label="Warranty until" type="date" defaultValue={item?.warranty_until??""}/>
   <Field name="last" label="Last service date" type="date" defaultValue={item?.last_serviced_on??""}/>
   <Field name="interval" label="Service interval in days" type="number" min={1} max={3650} defaultValue={item?.service_interval_days??""}/>
   <label className="field">Asset status<select name="status" defaultValue={item?.status??"ACTIVE"}><option value="ACTIVE">Active</option><option value="RETIRED">Retired</option></select></label>
  </>:report?<>
   <h3>{report.summary}</h3><p>{report.note}</p>
   <label className="field">Report decision<select name="status" required defaultValue=""><option value="">Choose a decision</option>
    {report.status!=="ACKNOWLEDGED"&&<option value="ACKNOWLEDGED">Acknowledge</option>}<option value="CLOSED">Close report</option></select></label>
  </>:<>
   <h3>{plan?"Edit schedule":"Schedule preventive work"}</h3>
   <Field label="Task title" name="title" defaultValue={plan?.title??(asset?"Service "+asset.name:"")} maxLength={120} required/>
   {!plan&&<>
    <Problem value={assets.error}/>
    <label className="field">Scheduled asset<select name="asset" defaultValue={asset?.id??""}><option value="">Whole property</option>
     {asset&&!assets.data?.some(x=>x.id===asset.id)&&<option value={asset.id}>{asset.name}</option>}
     {assets.data?.filter(x=>x.status==="ACTIVE").map(x=><option key={x.id} value={x.id}>{x.name}</option>)}</select></label>
    <Field name="category" label="Maintenance category" required defaultValue={asset?.asset_type??""} maxLength={40}/>
   </>}
   <Field name="due" label="Next due date" type="date" defaultValue={plan?.next_due_on} required/>
   <Field name="interval" label="Repeat every (days)" type="number" min={1} max={3650} defaultValue={plan?.interval_days??asset?.service_interval_days??90} required/>
   <Field name="lead" label="Days of notice" type="number" min={plan?0:1} max={90} defaultValue={plan?.lead_days??7} required/>
   <label className="field">Task priority<select name="priority" defaultValue={plan?.priority??"NORMAL"}>{["LOW","NORMAL","HIGH"].map(v=><option key={v} value={v}>{words(v)}</option>)}</select></label>
   {plan&&<label className="field">Schedule status<select name="status" defaultValue={plan.status}><option value="ACTIVE">Active</option><option value="PAUSED">Paused</option><option value="RETIRED">Retire permanently</option></select></label>}
  </>}
  {old&&<label><input type="checkbox" required/> I reviewed the changes to this record.</label>}
  <Problem value={error}/>{warning&&<p role="alert">{warning}</p>}
  <div className="cluster"><Button type="submit">{busy?"Saving…":panel==="equipment"?"Save asset":report?"Save decision":"Save schedule"}</Button>
   <Button variant="ghost" onClick={close}>Cancel</Button></div>
 </fieldset></form>;
}
