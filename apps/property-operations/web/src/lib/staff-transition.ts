import {z} from "zod";
import {id} from "./contracts";
import type {Authority} from "./governance";
import {checked,gateway,GatewayError} from "./gateway";

const text=z.string(),positive=z.number().int().positive();
const time=z.iso.datetime({offset:true});
const life=z.enum(["ACTIVE","INVITED","SUSPENDED","HANDOVER_PENDING","TERMINATED"]);
const grant=z.object({capability:text,scope_kind:text,scope_id:id,inherit:z.boolean(),deny:z.boolean(),require_mfa:z.boolean(),
 amount_limit_minor:z.number().int().nonnegative().nullish(),currency:text.nullish(),effective_at:time,expires_at:time.nullish()});
const basic=z.object({staff_id:id,account_id:id,display_name:text,email:text,role_name:text,scope_kind:text,scope_id:id,status:life,version:positive});
const employee=basic.extend({role_version:positive,kind:text,department_id:id.nullish(),team_id:id.nullish(),effective_at:time,expires_at:time.nullish(),grants:z.array(grant)});
const transfer=z.object({handover_id:id,staff_id:id,successor_membership_id:id,status:z.enum(["PENDING","ACKNOWLEDGED","COMPLETED","CANCELLED"]),
 reason:text,evidence_ids:z.array(id).nullish(),version:positive,created_at:time,acknowledged_at:time.nullish(),completed_at:time.nullish(),completion_reason:text.nullish()});
const options=z.enum(["start","acknowledge","complete","suspend","terminate"]);
export type ExitAction=z.infer<typeof options>;
export type StaffSummary=z.infer<typeof basic>;
export type StaffPage={items:StaffSummary[];next:number|null};
export type EmployeeView={record:z.infer<typeof employee>;transfer?:z.infer<typeof transfer>;choices:ExitAction[];self:boolean};
const base=z.strictObject({workspaceId:id});
const detail=base.extend({reference:id});
const action=detail.extend({version:positive,choice:options,intent:id,reason:text.trim().min(3).refine(v=>new TextEncoder().encode(v).length<=2000),
 handover:id.optional(),revision:positive.optional(),successor:id.optional(),successorVersion:positive.optional(),evidence:z.array(id).max(30)});
export const employeeActions=new Set(["staff-directory","staff-record","staff-decision"]);
export async function employeeData(operation:string,value:unknown,member:Authority,bearer:string){
 const denied=()=>new GatewayError(403,"PERMISSION_DENIED"),stale=()=>new GatewayError(409,"VERSION_CONFLICT");
 const has=(p:string)=>member.grants.some(g=>g.capability===p&&!g.deny);
 if(!has("staff:read"))throw denied();
 const root="/api/v1/business/staff";
 const get=(suffix:string)=>gateway(root+suffix,"GET",undefined,bearer);
 const valid=(m:StaffSummary)=>m.scope_kind!=="COMPANY"||m.scope_id===member.org;
 if(operation==="staff-directory"){
  const {offset,status}=base.extend({offset:z.number().int().min(0).max(100000),status:life.optional()}).parse(value);
  const page=checked(z.object({items:z.array(basic.refine(m=>valid(m)&&(!status||m.status===status))).max(20),
   offset:z.literal(offset),limit:z.literal(20),next_offset:z.number().int().min(offset).max(offset+20)}).refine(v=>v.next_offset>=offset+v.items.length),
   await get("?limit=20&offset="+offset+(status?"&status="+status:"")));
  return {items:page.items,next:page.next_offset===offset+20&&offset<100000?page.next_offset:null};
 }
 const {reference}=detail.strip().parse(value);
 const read=async(ref:string)=>checked(employee.refine(v=>v.staff_id===ref&&valid(v)),await get("/"+ref));
 const record=await read(reference);
 const suffix="/"+reference+"/handover";
 let move:z.infer<typeof transfer>|undefined;
 try{move=checked(transfer.refine(v=>v.staff_id===reference),await get(suffix));}
 catch(e){if(!(e instanceof GatewayError&&e.status===404&&e.code==="RESOURCE_NOT_FOUND"))throw e;}
 const self=record.account_id===member.account_id;
 const grants=member.grants.filter(g=>g.capability==="staff:write"&&(g.scope_kind===record.scope_kind&&g.scope_id===record.scope_id||
   g.inherit&&g.scope_kind==="COMPANY"&&g.scope_id===member.org));
 const canEdit=!self&&grants.some(g=>!g.deny)&&!grants.some(g=>g.deny);
 const choices:ExitAction[]=[];
 if(move?.status==="PENDING"&&move.successor_membership_id===member.staff_id)choices.push("acknowledge");
 if(canEdit){
  if(["ACTIVE","SUSPENDED"].includes(record.status))choices.push("start");
  if(move?.status==="ACKNOWLEDGED")choices.push("complete");
  if(["ACTIVE","HANDOVER_PENDING"].includes(record.status))choices.push("suspend");
  if(record.status!=="TERMINATED"&&(move?.status==="COMPLETED"||record.status==="INVITED"))choices.push("terminate");
 }
 if(operation==="staff-record"){detail.parse(value);return {record,transfer:move,choices,self};}
 const cmd=action.parse(value);
 if(record.version!==cmd.version||move?.handover_id!==cmd.handover||move?.version!==cmd.revision)throw stale();
 if(!choices.includes(cmd.choice))throw denied();
 const post=(path:string,data:unknown,method="POST")=>gateway(root+path,method,data,bearer,{idempotencyKey:cmd.intent});
 if(cmd.choice==="start"){
  if(!cmd.successor||cmd.successor===reference||new Set(cmd.evidence).size!==cmd.evidence.length)throw stale();
  const successor=await read(cmd.successor);
  if(successor.status!=="ACTIVE"||successor.version!==cmd.successorVersion)throw stale();
  const receipt=checked(z.object({handover_id:id,staff_id:z.literal(reference),status:z.literal("PENDING"),version:positive,staff_version:positive.gt(record.version)}),
   await post(suffix,{version:record.version,successor_membership_id:cmd.successor,reason:cmd.reason,evidence:cmd.evidence}));
  return {state:receipt.status,reference:receipt.handover_id};
 }
 if(cmd.successor||cmd.successorVersion||cmd.evidence.length)throw stale();
 if(cmd.choice==="acknowledge"||cmd.choice==="complete"){
  if(!move)throw stale();
  const expected=cmd.choice==="complete"?"COMPLETED":"ACKNOWLEDGED";
  const receipt=checked(z.object({handover_id:z.literal(move.handover_id),status:z.literal(expected),version:positive.gt(move.version)}),
   await post(suffix+"/"+move.handover_id+"/"+cmd.choice,{version:move.version,reason:cmd.reason}));
  return {state:receipt.status,reference:receipt.handover_id};
 }
 const status=cmd.choice==="suspend"?"SUSPENDED":"TERMINATED";
 const updated=checked(employee.refine(v=>v.staff_id===reference&&v.account_id===record.account_id&&v.status===status&&v.version>record.version),
  await post("/"+reference,{version:record.version,status,reason:cmd.reason},"PATCH"));
 return {state:updated.status,reference};
}
