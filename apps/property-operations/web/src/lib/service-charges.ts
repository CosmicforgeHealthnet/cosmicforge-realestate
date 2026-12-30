import {z} from "zod";
import {id} from "./contracts";

const amount=z.number().int();
const category=z.string().regex(/^[A-Z][A-Z0-9_]{1,63}$/);
const line=z.strictObject({category,expected_minor:amount.nonnegative()});
const period={period_start:z.iso.date(),period_end:z.iso.date(),currency:z.string().regex(/^[A-Z]{3}$/)};
const status=z.enum(["DRAFT","APPROVED","CLOSED"]);
export const draft=z.strictObject({...period,categories:z.array(line).min(1).max(50)})
 .refine(v=>v.period_end>v.period_start&&new Set(v.categories.map(l=>l.category)).size===v.categories.length&&
  Number.isSafeInteger(v.categories.reduce((a,b)=>a+b.expected_minor,0)));
export const budget=z.object({...period,id,property_id:id,status,total_expected_minor:amount.nonnegative(),version:amount.positive(),
 approved_at:z.iso.datetime({offset:true}).nullish(),closed_at:z.iso.datetime({offset:true}).nullish(),
 lines:z.array(line.extend({actual_minor:amount,billed_minor:amount,paid_minor:amount,adjusted_minor:amount}))})
 .refine(v=>v.lines.reduce((a,b)=>a+b.expected_minor,0)===v.total_expected_minor);
export const kinds=["BILLED","ACTUAL","PAID","ADJUSTMENT"] as const;
const entry={category,item_type:z.enum(kinds),amount_minor:amount,description:z.string().trim().min(1).max(500),incurred_on:z.iso.date()};
export const record=z.strictObject({...entry,evidence_media_ids:z.array(id).max(10),adjusts_id:id.optional()})
 .refine(v=>(v.item_type==="ADJUSTMENT")===!!v.adjusts_id&&(v.item_type==="ADJUSTMENT"?v.amount_minor!==0:v.amount_minor>0)&&
 (!["PAID","ACTUAL"].includes(v.item_type)||v.evidence_media_ids.length>0));
export const item=z.object({...entry,id,adjusts_id:id.nullish(),evidence_media_ids:z.array(id),created_at:z.iso.datetime({offset:true})});
export type Budget=z.infer<typeof budget>;
export type ChargeItem=z.infer<typeof item>;
export function toMinor(value:string,currency:string){
 if(!/^[A-Z]{3}$/.test(currency)||!/^[-]?\d+(\.\d+)?$/.test(value))return NaN;
 const places=new Intl.NumberFormat("en-NG",{style:"currency",currency}).resolvedOptions().maximumFractionDigits!;
 const [whole,fraction=""]=value.split(".");
 return fraction.length>places?NaN:Number(whole+fraction.padEnd(places,"0"));
}
