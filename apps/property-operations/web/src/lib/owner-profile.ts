import {z} from "zod";
import {id} from "./contracts";
import {checked,gateway,GatewayError} from "./gateway";

export const ownerProfileActions=new Set(["owner-eligibility","owner-profile","owner-profile-save","owner-contacts","owner-contact-add","owner-contact-remove"]);
const simple=(n:number)=>z.string().max(n).nullable();
const time=z.iso.datetime({offset:true}),version=z.int().nonnegative();
const fields=z.strictObject({preferred_name:simple(120),bio:simple(2000),avatar_media_id:id.nullable(),public_profile:z.boolean(),
 languages:z.array(z.string().regex(/^[a-z]{2}(-[A-Z]{2})?$/)).max(10),timezone:z.string().max(64).regex(/^[A-Za-z_]+(\/[A-Za-z0-9_+-]+){0,2}$/),
 accessibility_needs:z.array(z.enum(["SCREEN_READER","LARGE_TEXT","HIGH_CONTRAST","CAPTIONS","ASSISTED_USE","SIMPLE_LANGUAGE"])).max(10),
 preferred_channel:z.enum(["EMAIL","SMS","IN_APP","PUSH"]),marketing_opt_in:z.boolean()});
const profile=fields.extend({account_id:id,display_name:z.string(),version,updated_at:time}).strip();
const info=z.strictObject({contact_type:z.enum(["EMAIL","PHONE","EMERGENCY","TRUSTED"]),label:simple(60),name:simple(120),
 relationship:simple(60),email:z.email().nullable(),phone:z.e164().nullable()});
const record=info.extend({id,verified:z.boolean(),created_at:time,verified_at:time.nullable()}).strip();
const gate=z.object({action:z.string().min(1),allowed:z.boolean(),missing:z.array(z.string().min(1))})
 .refine(g=>g.allowed===(g.missing.length===0));
const eligibility=z.object({account_id:id,status:z.string().min(1),activation_rule:z.string().min(1),identity_verification_status:z.string().min(1),
 identity_verification_expires_at:time.nullable(),closure_effective_at:time.nullable(),policy_version:z.string().min(1),
 gates:z.array(gate).min(1).refine(items=>new Set(items.map(i=>i.action)).size===items.length)});
export type OwnerEligibility=z.infer<typeof eligibility>;
export type OwnerProfile=z.infer<typeof profile>;
export type OwnerContact=z.infer<typeof record>;

export async function ownerProfileData(action:string,value:unknown,bearer:string){
 const root="/api/v1/owner/profile",contacts=root+"/contacts";
 if(action==="owner-eligibility")return checked(eligibility,await gateway("/api/v1/owner/account/status","GET",undefined,bearer));
 if(action==="owner-profile")return checked(profile,await gateway(root,"GET",undefined,bearer));
 if(action==="owner-contacts")return checked(z.array(record),await gateway(contacts,"GET",undefined,bearer));
 if(action==="owner-profile-save"){
  const data=z.strictObject({intent:id,version,ownerId:id,input:fields}).parse(value);
  const old=checked(profile,await gateway(root,"GET",undefined,bearer));
  if(old.account_id!==data.ownerId||old.version!==data.version)throw new GatewayError(409,"VERSION_CONFLICT");
  return checked(profile.refine(p=>p.account_id===old.account_id&&p.version===old.version+1),
     await gateway(root,"PATCH",data.input,bearer,{idempotencyKey:data.intent,version:data.version}));
 }
 if(action==="owner-contact-add"){
  const {input,intent}=z.strictObject({intent:id,input:info.refine(c=>!!(c.email||c.phone)&&(c.contact_type!=="EMAIL"||c.email)&&(c.contact_type!=="PHONE"||c.phone))}).parse(value);
  return checked(record.refine(c=>c.contact_type===input.contact_type&&c.email===(input.email?.toLowerCase()??null)&&c.phone===input.phone),
    await gateway(contacts,"POST",input,bearer,{idempotencyKey:intent}));
 }
 if(action!=="owner-contact-remove")throw new GatewayError(403,"PERMISSION_DENIED");
 const {reference,intent}=z.strictObject({reference:id,intent:id}).parse(value);
 return checked(z.object({id:z.literal(reference),removed:z.literal(true)}),
   await gateway(contacts+"/"+reference,"DELETE",{},bearer,{idempotencyKey:intent}));
}
