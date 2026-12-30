import {z} from "zod";
import {id} from "./contracts";
import type {Authority} from "./governance";
import {checked,gateway,GatewayError} from "./gateway";

const kinds=z.enum(["regions","branches","departments","teams"]);
const life=z.enum(["ACTIVE","SUSPENDED","ARCHIVED"]);
const name=z.string().trim().min(1).refine(v=>!v.includes("\0")&&new TextEncoder().encode(v).length<=200);
const currency=z.string().regex(/^[A-Z]{3}$/);
const version=z.number().int().positive();
const record=z.object({id,organisation_id:id,version,name,status:life,region_id:id.nullish(),branch_id:id.nullish(),department_id:id.nullish(),
 timezone:z.string().optional(),currency:currency.optional()});
const args=z.strictObject({workspaceId:id,kind:kinds});
const single=args.extend({reference:id});
const changes=args.extend({intent:id,reference:id.optional(),version:version.optional(),name,status:life.optional(),
 timezone:z.string().trim().min(1).max(100).optional(),currency:currency.optional(),parent:id.optional(),parentVersion:version.optional()});
export type StructureKind=z.infer<typeof kinds>;
export type StructureRecord=z.infer<typeof record>&{editable:boolean};
export type StructurePage={items:StructureRecord[];next:number|null;canAdd:boolean};
export const structureActions=new Set(["company-units","company-unit","company-save-unit"]);
const types={regions:"REGION",branches:"BRANCH",departments:"DEPARTMENT",teams:"TEAM"};
const parentKind={regions:null,branches:"regions",departments:"branches",teams:"departments"} as const;
const field={regions:null,branches:"region_id",departments:"branch_id",teams:"department_id"} as const;
export async function structureData(action:string,value:unknown,member:Authority,bearer:string){
 const {kind}=args.strip().parse(value);
 const denied=()=>new GatewayError(403,"PERMISSION_DENIED");
 const stale=()=>new GatewayError(409,"VERSION_CONFLICT");
 const g=member.grants.filter(g=>g.capability==="hierarchy:write");
 function editable(k?:StructureKind,ref?:string){
  const grants=g.filter(v=>v.scope_kind==="COMPANY"&&v.scope_id===member.org&&(!k||v.inherit)||k&&v.scope_kind===types[k]&&v.scope_id===ref);
  return grants.some(v=>!v.deny)&&!grants.some(v=>v.deny);
 }
 if(!member.grants.some(v=>v.capability==="hierarchy:read"&&!v.deny))throw denied();
 const path=(k:StructureKind)=>"/api/v1/business/"+k;
 const schema=(k:StructureKind)=>record.refine(v=>v.organisation_id===member.org&&
    (k==="branches"?!!v.currency&&!!v.timezone:k==="departments"?!!v.branch_id:k==="teams"?!!v.department_id:true));
 const get=async(k:StructureKind,ref:string)=>checked(schema(k).refine(v=>v.id===ref),await gateway(path(k)+"/"+ref,"GET",undefined,bearer));
 const decorate=(v:z.infer<typeof record>)=>({...v,editable:editable(kind,v.id)});
 if(action==="company-units"){
  const {offset,status}=args.extend({offset:z.number().int().min(0).max(100000),status:life.optional()}).parse(value);
  const result=checked(z.object({items:z.array(schema(kind).refine(v=>!status||v.status===status)).max(20),limit:z.literal(20),offset:z.literal(offset),
   next_offset:z.number().int().min(offset).max(offset+20)}).refine(v=>v.next_offset>=offset+v.items.length),
   await gateway(path(kind)+"?limit=20&offset="+offset+(status?"&status="+status:""),"GET",undefined,bearer));
  const parent=parentKind[kind];
  return {items:result.items.map(decorate),next:result.next_offset===offset+20&&offset<100000?result.next_offset:null,
   canAdd:editable()||!!parent&&g.some(v=>v.scope_kind===types[parent]&&!v.deny)};
 }
 if(action==="company-unit")return decorate(await get(kind,single.parse(value).reference));
 const input=changes.parse(value);
 const {reference:ref,status,parent}=input;
 if(!!parent!==!!input.parentVersion||!!ref!==!!input.version||kind!=="branches"&&(input.currency||input.timezone||status==="SUSPENDED")||ref&&parent||!ref&&status)throw stale();
 const payload:Record<string,unknown>={name:input.name};
 if(ref){
   if(!editable(kind,ref))throw denied();
   const current=await get(kind,ref);
   if(current.version!==input.version)throw stale();
   payload.version=current.version;
   if(status&&status!==current.status){
     if(!editable())throw denied();
     payload.status=status;
   }
 }else if(parent){
   const target=parentKind[kind],column=field[kind];
   if(!target||!column||!editable(target,parent))throw denied();
   const source=await get(target,parent);
   if(source.status!=="ACTIVE"||source.version!==input.parentVersion)throw stale();
   payload[column]=parent;
 }else if(!editable()||kind==="departments"||kind==="teams")throw denied();
 if(input.currency)payload.currency=input.currency;
 if(input.timezone)payload.timezone=input.timezone;
 const result=await gateway(path(kind)+(ref?"/"+ref:""),ref?"PATCH":"POST",payload,bearer,{idempotencyKey:input.intent});
 return decorate(checked(schema(kind).refine(v=>(ref?v.id===ref&&v.version>input.version!:v.version===1)&&v.name===input.name&&(!status||v.status===status)&&(!parent||v[field[kind]!]===parent)),result));
}
