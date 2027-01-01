import {z} from "zod";
import {id} from "./contracts";
import {checked,gateway,GatewayError} from "./gateway";
import type {Authority} from "./governance";
import {allKinds,attributes,nested,parentOf,permits,states,type Kind,type Link} from "./inventory";
import {inventoryTypes as types} from "./inventory-types";

export const inventoryActions=new Set(["stock-index","stock-record","stock-history","stock-draft","stock-edit"]);
const kind=z.enum(allKinds),state=z.enum(states),version=z.number().int().positive();
const text=(max:number)=>z.string().trim().refine(v=>!v.includes("\0")&&new TextEncoder().encode(v).length<=max);
const code=z.string().regex(/^[A-Za-z0-9][A-Za-z0-9._-]{0,79}$/);
const base=z.strictObject({workspaceId:id,kind});
const parent=z.strictObject({kind,id,version});
const single=base.extend({reference:id});
const offset=z.number().int().min(0).max(100000);
const node=z.object({id,organisation_id:id,branch_id:id,kind,code,name:z.string().min(1),state,version,tree_version:version,
 property_id:id.nullish(),room_type_id:id.nullish(),capacity_code:z.string().optional(),timezone:z.string(),currency:z.string(),
 parents:z.array(z.object({edge_id:id,parent_id:id,relation:z.string()})).nullish(),verification:z.object({status:z.string()}),
 attributes:z.record(z.string(),z.json()),activated_at:z.string().nullish()});
const event=z.object({id,operation:z.string(),actor_id:id,created_at:z.iso.datetime({offset:true})});
const input=base.extend({intent:id,name:text(200).refine(Boolean),code});
const dimension=z.number().int().min(0).max(1000000000).optional();
const capacity=z.number().int().min(0).max(100000).optional();
const fields=z.strictObject({
 classification:text(500).optional(),city:text(500).optional(),address:text(500).optional(),
 jurisdiction:z.string().regex(/^[A-Z]{2}$/).optional(),layout:text(500).optional(),
 area_square_metres:z.string().regex(/^(0|[1-9][0-9]{0,11})(\.[0-9]{1,6})?$/).optional(),
 latitude:z.number().min(-90).max(90).optional(),longitude:z.number().min(-180).max(180).optional(),
 beds:capacity,capacity,length_mm:dimension,width_mm:dimension,height_mm:dimension,
 floor_number:z.number().int().min(-100).max(10000).optional(),manufacturer:text(500).optional(),serial:text(500).optional(),
 model:text(500).optional(),warranty_reference:text(500).optional(),survey_reference:text(500).optional(),cadastral_reference:text(500).optional(),
}).refine(v=>(v.latitude==null)===(v.longitude==null));
export type StockNode=z.infer<typeof node>;
export type StockHistory=z.infer<typeof event>;
export async function companyInventory(op:string,value:unknown,m:Authority,bearer:string){
 const {kind:k}=base.strip().parse(value);
 const cap=types[k].capability;
 const deny=()=>new GatewayError(403,"PERMISSION_DENIED"),stale=()=>new GatewayError(409,"VERSION_CONFLICT");
 const read=(kind:Kind)=>{if(!permits(m,types[kind].capability+":read"))throw deny();};
 read(k);
 const schema=(kind:Kind)=>node.refine(n=>n.kind===kind&&n.organisation_id===m.org);
 const path=(kind:Kind,owner?:Link)=>"/api/v1/business/"+(owner&&nested(kind,owner.kind)?
   types[owner.kind].path+"/"+owner.id+"/"+types[kind].nested:types[kind].path);
 const get=async(kind:Kind,id:string)=>{
  read(kind);
  return checked(schema(kind).refine(n=>n.id===id),await gateway(path(kind)+"/"+id,"GET",undefined,bearer));
 };
 const resolve=async(link:z.infer<typeof parent>)=>{
  const n=await get(link.kind,link.id);
  if(n.version!==link.version||["RETIRED","ARCHIVED"].includes(n.state))throw stale();
  return n;
 };
 if(op==="stock-index"){
  const p=base.extend({offset,q:text(200),state:state.optional(),branch:id.optional(),parent:parent.optional()}).parse(value);
  if(p.parent&&!nested(k,p.parent.kind))throw deny();
  const query=new URLSearchParams({limit:"20",offset:String(p.offset),q:p.q});
  if(p.branch)query.set("branch_id",p.branch);
  if(p.state)query.set("state",p.state);
  const own=p.parent;
  return checked(z.object({limit:z.literal(20),offset:z.literal(p.offset),items:z.array(schema(k).refine(n=>
    (!p.state||n.state===p.state)&&(!p.branch||p.branch===n.branch_id)&&(!own||
    (own.kind==="PROPERTY"?n.property_id===own.id:n.parents?.some(v=>v.parent_id===own.id&&v.relation==="CONTAINS"))))).max(20)}),
    await gateway(path(k,own)+"?"+query,"GET",undefined,bearer));
 }
 if(op==="stock-record")return get(k,single.parse(value).reference);
 if(op==="stock-history"){
  const p=single.extend({offset}).parse(value);
  if(!permits(m,"structure:read"))throw deny();
  await get(k,p.reference);
  return checked(z.object({items:z.array(event).max(20),limit:z.literal(20),offset:z.literal(p.offset)}),
   await gateway("/api/v1/business/inventory-nodes/"+p.reference+"/history?limit=20&offset="+p.offset,"GET",undefined,bearer));
 }
 if(op==="stock-edit"){
  const p=input.extend({reference:id,version,reason:text(2000).refine(v=>v.length>=3)}).parse(value);
  const before=await get(k,p.reference);
  if(!permits(m,cap+":write",before))throw deny();
  if(p.version!==before.version||["ARCHIVED","RETIRED"].includes(before.state))throw stale();
  return checked(schema(k).refine(n=>n.id===p.reference&&n.version>p.version&&n.branch_id===before.branch_id&&n.name===p.name&&n.code===p.code),
    await gateway(path(k)+"/"+p.reference,"PATCH",{version:p.version,name:p.name,code:p.code,reason:p.reason},bearer,{idempotencyKey:p.intent}));
 }
 const p=input.extend({inside:z.boolean(),parent:parent.optional(),branch:id.optional(),room:parent.optional(),capacity_code:code.optional(),attributes:fields}).parse(value);
 if(!!p.branch===!!p.parent||!p.parent&&!types[k].root||p.parent&&!parentOf(k,p.parent.kind)||
   Object.keys(p.attributes).some(field=>!attributes(k).includes(field))||p.room&&(k!=="ROOM"||p.room.kind!=="ROOM_TYPE"))throw deny();
 const target=p.parent?await resolve(p.parent):undefined;
 const branch=target?.branch_id??p.branch!;
 if(!permits(m,cap+":write",target??{kind:"BRANCH",id:branch}))throw deny();
 const room=p.room?await resolve(p.room):undefined;
 if(room&&room.property_id!==(target?.kind==="PROPERTY"?target.id:target?.property_id))throw stale();
 const membership=target?.kind==="PORTFOLIO"&&types[k].member;
 const body={name:p.name,code:p.code,attributes:p.attributes,capacity_code:p.capacity_code,branch_id:p.branch,
   room_type_id:room?.id,...(membership?{portfolio_ids:[target.id]}:{parent_id:target?.id})};
 return checked(schema(k).refine(n=>n.branch_id===branch&&n.state==="DRAFT"&&n.code===p.code&&n.name===p.name&&
  (!room||n.room_type_id===room.id)&&(!target||n.parents?.some(e=>e.parent_id===target.id&&e.relation===(membership?"MEMBERSHIP":"CONTAINS")))),
  await gateway(path(k,p.inside?target:undefined),"POST",body,bearer,{idempotencyKey:p.intent}));
}
