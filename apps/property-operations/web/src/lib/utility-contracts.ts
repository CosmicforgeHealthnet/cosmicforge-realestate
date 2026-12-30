import {z} from "zod";
import {id} from "./contracts";

export const types=["ELECTRICITY","WATER","GAS","INTERNET","WASTE","SECURITY","DIESEL_GENERATOR","OTHER"] as const;
export const meters=["PREPAID","POSTPAID","SHARED","NONE"] as const;
export const parties=["OWNER","TENANT","SHARED"] as const;
export const methods=["EQUAL","PERCENTAGE","FIXED","SUB_METER"] as const;
const state=z.enum(["ACTIVE","CLOSED"]);
const count=z.number().int().nonnegative();
export const accountDraft=z.strictObject({
  unit_id:id.optional(),utility_type:z.enum(types),provider_name:z.string().trim().min(1).max(120),
  account_ref_last4:z.string().regex(/^[A-Za-z0-9]{1,4}$/).optional(),meter_number:z.string().trim().min(1).max(64).optional(),
  meter_type:z.enum(meters),responsibility:z.enum(parties)
});
export const utilityAccount=accountDraft.extend({
  id,property_id:id,unit_id:id.nullish(),account_ref_last4:accountDraft.shape.account_ref_last4.nullable(),
  meter_number:accountDraft.shape.meter_number.nullable(),status:state,version:count.positive(),allocation_rule_version:count,
}).strip();
export type UtilityAccount=z.infer<typeof utilityAccount>;
export const accountEdit=accountDraft.omit({unit_id:true}).extend({status:state});
export const shares=z.strictObject({
  method:z.enum(methods),
  shares:z.array(z.strictObject({party:z.string().trim().min(1).max(64),value:count})).min(1).max(50)
}).refine(v=>{
 const total=v.shares.reduce((sum,row)=>sum+row.value,0);
 return Number.isSafeInteger(total)&&new Set(v.shares.map(r=>r.party.toLowerCase())).size===v.shares.length&&
  (v.method==="PERCENTAGE"?total===10000:v.method==="SUB_METER"?total>0:v.method!=="EQUAL"||total===0);
});
export const rule=shares.safeExtend({version_no:count.positive(),created_at:z.iso.datetime({offset:true})});

export const readingTypes=["PERIODIC","MOVE_IN","MOVE_OUT","CORRECTION"] as const;
export const measureUnits=["KWH","M3","LITRE","UNIT","OTHER"] as const;
const meterFields={
 utility_account_id:id,reading_type:z.enum(readingTypes),value:z.number().nonnegative(),unit:z.enum(measureUnits)
};
const at=z.iso.datetime({offset:true});
export const readingInput=z.strictObject({...meterFields,tenancy_id:id.optional(),media_id:id.optional(),read_at:at.optional(),corrects_id:id.optional()})
 .refine(v=>(v.reading_type==="CORRECTION")===!!v.corrects_id&&(!v.reading_type.startsWith("MOVE_")||!!v.media_id));
export const reading=z.object({...meterFields,id,read_at:at,recorded_by_party:z.string(),tenancy_id:id.nullish(),media_id:id.nullish(),corrects_id:id.nullish()});
const period={utility_account_id:id,period_start:z.iso.date(),period_end:z.iso.date(),amount_minor:count,currency:z.string().regex(/^[A-Z]{3}$/)};
export const billInput=z.strictObject({...period,bill_media_id:id.optional()}).refine(v=>v.period_end>=v.period_start);
const breakdown=z.array(z.object({party:z.string(),amount_minor:count})).nullish();
export const bill=z.object({...period,id,version:count.positive(),bill_media_id:id.nullish(),status:z.enum(["RECORDED","ALLOCATED","DISPUTED","RESOLVED"]),
 allocation:breakdown,original_allocation:breakdown,allocation_rule_version:count.positive().nullish(),dispute_reason:z.string().nullish()});
export const transitions={RECORDED:"ALLOCATE",ALLOCATED:"DISPUTE",DISPUTED:"RESOLVE"} as const;
export const billAction=z.strictObject({action:z.enum(["ALLOCATE","DISPUTE","RESOLVE"]),reason:z.string().trim().min(1).max(1000).optional()})
 .refine(v=>v.action!=="DISPUTE"||!!v.reason);
export type MeterReading=z.infer<typeof reading>;
export type UtilityBill=z.infer<typeof bill>;
