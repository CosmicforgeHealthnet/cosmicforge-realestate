import {inventoryTypes as types} from "./inventory-types";
import type {Authority} from "./governance";

export type Kind=keyof typeof types;
export const allKinds=Object.keys(types) as Kind[];
export const states=["DRAFT","ACTIVE","INACTIVE","ARCHIVED","RETIRED"] as const;
export type Link={kind:Kind;id:string};
export function nested(kind:Kind,parent?:Kind){
 return !!parent && !!types[kind].nested && parent===(kind==="DEVELOPMENT_PHASE"?"DEVELOPMENT":"PROPERTY");
}
export function parentOf(kind:Kind,parent:Kind){
 return (types[kind].parents as readonly string[]).includes(parent)||parent==="PORTFOLIO"&&types[kind].member;
}
export function permits(m:Authority,cap:string,target?:{kind:string;id:string;branch_id?:string;property_id?:string|null}){
 const grants=m.grants.filter(g=>g.capability===cap&&(!target||
   g.scope_kind===target.kind&&g.scope_id===target.id||
   g.inherit&&(g.scope_kind==="COMPANY"&&g.scope_id===m.org||
     g.scope_kind==="BRANCH"&&g.scope_id===target.branch_id||
     g.scope_kind==="PROPERTY"&&g.scope_id===target.property_id)));
 return grants.some(g=>!g.deny&&g.amount_limit_minor==null)&&!grants.some(g=>g.deny&&(!!target||g.scope_kind==="COMPANY"&&g.scope_id===m.org&&g.inherit));
}
export function attributes(k:Kind){
 return ["classification",...(["PROPERTY","PARCEL","DEVELOPMENT"].includes(k)?["address","city","jurisdiction","latitude","longitude"]:[]),
  ...(k==="PARCEL"?["survey_reference","cadastral_reference"]:[]),...(k==="FLOOR"?["floor_number"]:[]),
  ...(k==="ASSET"?["manufacturer","model","serial","warranty_reference","length_mm","width_mm","height_mm"]:["area_square_metres","capacity","layout"]),
  ...(["ROOM","ROOM_TYPE","UNIT"].includes(k)?["beds"]:[])];
}
