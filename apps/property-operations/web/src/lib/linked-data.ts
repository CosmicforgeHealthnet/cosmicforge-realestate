import {z} from "zod";
import {challenge,id} from "./contracts";
import {GatewayError,checked} from "./gateway";
import {identity,identifier,proposal,association,notice,entry,available,scope,product,lists,linkCommands,type Decision} from "./linked-contracts";

type AccountCall=(path:string,method:string,body?:unknown,intent?:string)=>Promise<unknown>;
const path="/api/v1/property-operations/";
const email=z.email().max(254);
const phone=z.string().regex(/^\+[1-9]\d{6,14}$/);
const contact=z.union([z.strictObject({email}),z.strictObject({phone})]);
const challengeId=z.object({contact_challenge_id:id,expires_at:z.iso.datetime({offset:true})});
const recipient=z.union([z.strictObject({ownesto_id:identifier}),z.strictObject({email,contact_challenge_id:id}),z.strictObject({phone,contact_challenge_id:id})]);
const ask=z.strictObject({target_product:product,recipient,purpose:z.string().trim().min(3).max(200),scopes:z.array(scope).nonempty(),intent:id})
  .refine(v=>v.scopes.every(s=>available(v.target_product).includes(s)));
const decide=z.strictObject({reason:z.enum(['NOT_ME','ACCOUNT_COMPROMISED','FRAUD','UNWANTED']).optional(),recordId:id,version:z.number().int().positive(),intent:id,consent_hash:z.string().regex(/^[0-9a-f]{64}$/i).optional()});
const shapes={connected:association,requests:proposal,history:entry,notices:notice};
export const linkActions=new Set(["identity","send-code","verify-code","ask",...Object.keys(lists),...Object.keys(linkCommands)].map(a=>"links-"+a));
export async function linkedData(name:string,value:unknown,request:AccountCall){
  if(!linkActions.has(name))throw new GatewayError(404,"UNAVAILABLE");
  const action=name.slice(6);
  if(action==="identity")return checked(identity,await request(path+"me/ownesto-id","GET"));
  if(Object.hasOwn(lists,action)){
    const list=action as keyof typeof lists;
    const {before,ended}=z.strictObject({before:id.optional(),ended:z.boolean().optional()}).parse(value);
    const params=new URLSearchParams({limit:"21"});
    if(before)params.set("before",before);
    if(list==="connected"&&ended)params.set("ended","true");
    const rows=checked(z.array(shapes[list]).max(21),await request(path+lists[list]+"?"+params,"GET"));
    return {items:rows.slice(0,20),before:rows.length===21?rows[19].id:null};
  }
  if(action==="send-code")return checked(challenge,await request(path+"link-requests/contact-codes","POST",contact.parse(value)));
  if(action==="verify-code"){
    const input=z.strictObject({challenge_id:id,code:z.string().regex(/^\d{6}$/)}).parse(value);
    const proof=checked(challengeId,await request(path+"link-requests/contact-codes/verify","POST",input));
    if(proof.contact_challenge_id!==input.challenge_id)throw new GatewayError(502,"INVALID_GATEWAY_RESPONSE");
    return proof;
  }
  if(action==="ask"){
    const {intent,recipient,...fields}=ask.parse(value);
    const result=checked(proposal,await request(path+"link-requests","POST",{...recipient,...fields},intent));
    if(result.direction!=="OUTGOING"||result.product!==fields.target_product)throw new GatewayError(502,"INVALID_GATEWAY_RESPONSE");
    return result;
  }
  const decision=action as Decision;
  const {recordId,version,intent,consent_hash,reason}=decide.refine(v=>Boolean(v.consent_hash)===(decision==="approve")).parse(value);
  const existing=["flag","revoke","restore"].includes(decision);
  const url=path+(existing?"account-links/":"link-requests/")+recordId+"/"+(decision==="flag"?"report":decision);
  const result=await request(url,"POST",{version,consent_hash,reason},intent);
  if(existing||decision==="approve"){
    const {link}=checked(z.object({link:association}),result);
    if(existing&&link.id!==recordId)throw new GatewayError(502,"INVALID_GATEWAY_RESPONSE");
    return link;
  }
  const updated=checked(z.object({request:proposal}),result).request;
  if(updated.id!==recordId)throw new GatewayError(502,"INVALID_GATEWAY_RESPONSE");
  return updated;
}
