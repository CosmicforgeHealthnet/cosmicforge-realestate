import {z} from "zod";
import {id} from "./contracts";

export const products={
  marketplace:"Marketplace","property-manager":"Property Manager",
  "professional-services":"Professional Services",artisan:"Artisan",
};
export const product=z.enum(["marketplace","property-manager","professional-services","artisan"]);
export const scopes={
  "profile.basic":"Basic profile","identity.status":"Identity status",
  "acquisitions.read":"Read acquisitions","properties.read":"Read properties",
  "projects.read":"Read projects","records.read":"Read records","engagements.read":"Read engagements",
};
export const scope=z.enum(Object.keys(scopes) as (keyof typeof scopes)[]);
export function available(app:keyof typeof products){
  return scope.options.filter(s=>s==="acquisitions.read"?app==="marketplace":
    s==="engagements.read"?["professional-services","artisan"].includes(app):true);
}
export const identifier=z.string().trim().toUpperCase().regex(/^(?=.*[2-9])(?=.*[A-Z])[A-HJ-NP-Z2-9]{10}$/);
export const identity=z.object({product:z.literal("property-operations"),ownesto_id:z.union([identifier,z.literal("")]),can_link:z.boolean(),
  status:z.enum(["ASSIGNED","PENDING"])}).refine(v=>v.status!=="ASSIGNED"||!!v.ownesto_id);
const time=z.iso.datetime({offset:true});
const summary={id,product,scopes:z.array(scope).nonempty(),version:z.number().int().positive()};
export const association=z.object({...summary,state:z.enum(["ACTIVE","SUSPENDED","REVOKED"]),sharing:z.enum(["OPEN","HELD"]),
  masked_name:z.string(),ownesto_id:identifier,approved_at:time,can_restore:z.boolean(),reason:z.string().optional(),revoked_at:time.nullish()});
export const proposal=z.object({...summary,state:z.enum(["PENDING","APPROVED","REJECTED","CANCELLED","EXPIRED","REVIEW"]),
  direction:z.enum(["INCOMING","OUTGOING"]),purpose:z.string(),consent_hash:z.string().max(64),created_at:time,expires_at:time,
  lookup_kind:z.enum(["EMAIL","PHONE","OWNESTO_ID"]),masked_name:z.string().optional(),ownesto_id:identifier.optional()});
const event={id,action:z.string(),product,ownesto_id:z.string().nullish(),occurred_at:time};
export const entry=z.object({...event,by:z.string(),scopes:z.array(scope).nullable(),reason:z.string().nullish()});
export const notice=z.object({...event,message:z.string()});
export type Association=z.infer<typeof association>;
export type Proposal=z.infer<typeof proposal>;
export type Identity=z.infer<typeof identity>;
export type ConsentEvent=z.infer<typeof entry>|z.infer<typeof notice>;
export type RecordRow=Association|Proposal|ConsentEvent;
export const lists={"connected":"account-links","requests":"link-requests","history":"account-links/history","notices":"account-links/notices"};
export const linkCommands={approve:"Approve request",reject:"Decline request",cancel:"Withdraw request",report:"Report request",
  revoke:"End link",flag:"Report link",restore:"Restore sharing"};
export type Decision=keyof typeof linkCommands;
export function decisions(item:Association|Proposal):Decision[]{
  if("direction" in item){
    if(item.state!=="PENDING"||Date.parse(item.expires_at)<=Date.now())return [];
    return item.direction==="OUTGOING"?["cancel"]:["approve","reject","report"];
  }
  if(item.state==="REVOKED")return [];
  if(item.state==="ACTIVE")return ["revoke","flag"];
  return item.can_restore?["revoke","restore"]:["revoke"];
}
