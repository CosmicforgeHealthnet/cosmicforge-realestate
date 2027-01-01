import {z} from "zod";
import {id,type Workspace} from "./contracts";
import {checked,gateway,GatewayError,prefix} from "./gateway";

const kinds = {units:"UNIT", facilities:"FACILITY", rooms:"ROOM","room-types":"ROOM_TYPE"} as const;
const state=z.enum(["DRAFT","ACTIVE","INACTIVE","ARCHIVED","RETIRED"]);
const input=z.strictObject({workspaceId:id,propertyId:id,group:z.enum(["hierarchy","summary","units","facilities","rooms","room-types"]),
  branch:id.optional(),q:z.string().trim().min(1).refine(v=>Buffer.byteLength(v)<=200).optional(),state:state.optional(),
  offset:z.int().min(0).max(100000).multipleOf(50)});
const node=z.object({id,name:z.string().trim().min(1),kind:z.string().min(1),state,version:z.int().positive()});
const tree=node.extend({parent_id:id.optional(),room_type_id:id.optional()});
const item=node.extend({branch_id:id,property_id:id.nullish()});
const counts=z.record(z.string().regex(/^[A-Z_]{1,60}$/),z.int().min(0).max(10000));
const sum=(values:Record<string,number>)=>Object.values(values).reduce((a,b)=>a+b,0);
const summary=z.object({root_id:id,visible_count:z.int().min(0).max(10000),counts_by_kind:counts,active_counts_by_kind:counts,counts_by_state:counts})
  .refine(v=>sum(v.counts_by_kind)===v.visible_count&&sum(v.counts_by_state)===v.visible_count&&
    sum(v.active_counts_by_kind)===(v.counts_by_state.ACTIVE??0)&&
    Object.entries(v.active_counts_by_kind).every(([k,n])=>n<=(v.counts_by_kind[k]??0)));
export type StockGroup=z.infer<typeof input>["group"];
export type StockReport={title:string}&({summary:z.infer<typeof summary>}|{items:(z.infer<typeof node>&{parent?:string;roomType?:string})[]});

export async function inventoryData(value:unknown,scope:{workspace:Workspace;access_token:string}):Promise<StockReport>{
 const {workspaceId,propertyId,group,offset,state:status,q,branch}=input.parse(value);
 if(scope.workspace.kind!=="BUSINESS"||scope.workspace.id!==workspaceId)throw new GatewayError(403,"PERMISSION_DENIED");
 const get=(route:string)=>gateway(prefix+"/business/"+route,"GET",undefined,scope.access_token,{canonicalProperty:propertyId});
 const property=checked(node.extend({kind:z.literal("PROPERTY")}),await get("properties/"+propertyId));
 const title=property.name;
 const graph=group==="hierarchy"||group==="summary";
 if(graph&&(branch||status||q)||group==="summary"&&offset)throw new GatewayError(400,"INVALID_REQUEST");
 const root="inventory-nodes/"+propertyId+"/";
 if(group==="summary"){
   const report=checked(summary.refine(v=>v.root_id===property.id),await get(root+"summary"));
   return {title,summary:report};
 }
 const page=z.object({offset:z.literal(offset),limit:z.literal(50)});
 if(group==="hierarchy"){
   const {items}=checked(page.extend({root_id:z.literal(property.id),items:z.array(tree).max(50)})
     .refine(p=>new Set(p.items.map(v=>v.id)).size===p.items.length),await get(root+"hierarchy?limit=50&offset="+offset));
   const names=new Map(items.map(item=>[item.id,item.name]));
   return {title,items:items.map(v=>({...node.parse(v),parent:names.get(v.parent_id??""),roomType:names.get(v.room_type_id??"")}))};
 }
 const params=new URLSearchParams({limit:"50",offset:String(offset)});
 if(status)params.set("state",status);
 if(q)params.set("q",q);
 if(branch)params.set("branch_id",branch);
 const {items}=checked(page.extend({items:z.array(item).max(50)}).refine(p=>
   new Set(p.items.map(v=>v.id)).size===p.items.length&&p.items.every(v=>v.kind===kinds[group]&&
   (!v.property_id||v.property_id===property.id)&&(!branch||v.branch_id===branch)&&(!status||v.state===status))),
   await get("properties/"+propertyId+"/"+group+"?"+params));
 return {title,items:items.map(v=>node.parse(v))};
}
