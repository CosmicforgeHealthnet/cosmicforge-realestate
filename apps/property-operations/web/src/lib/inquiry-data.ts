import {z} from "zod";
import {checked,gateway,GatewayError} from "./gateway";
import {id} from "./contracts";
import {leadStages,inquiry,qualify,note,close} from "./inquiry-contracts";

export const inquiryActions = new Set(["inquiries","inquiry","inquiry-note","inquiry-acknowledge","inquiry-qualify","inquiry-close"]);
const base="/api/v1/owner/inquiries";
const record = z.strictObject({workspaceId:id,inquiryId:id});
const command = record.extend({intent:id});
export async function inquiryData(action:string,payload:unknown,bearer:string) {
  if(action==="inquiries"){
    const input=z.strictObject({workspaceId:id,status:leadStages.optional(),listingId:id.optional(),cursor:z.string().min(1).max(512).optional()}).parse(payload);
    const query=new URLSearchParams({limit:"20"});
    if(input.status)query.set("status",input.status);
    if(input.cursor)query.set("cursor",input.cursor);
    if(input.listingId)query.set("listing_id",input.listingId);
    const result=checked(z.object({data:z.array(inquiry).max(20),page:z.object({has_more:z.boolean(),next_cursor:z.string().nullish()})}),
      await gateway(base+"?"+query,"GET",undefined,bearer,{paginated:true}));
    if((result.page.has_more && (!result.page.next_cursor||result.page.next_cursor===input.cursor)) ||
      result.data.some(r=>input.status && r.status!==input.status || input.listingId && r.listing_id!==input.listingId)){
      throw new GatewayError(502,"INVALID_GATEWAY_RESPONSE");
    }
    return {items:result.data,cursor:result.page.has_more?result.page.next_cursor:null};
  }
  const {inquiryId}=record.strip().parse(payload);
  const path=base+"/"+inquiryId;
  let result;
  if(action==="inquiry"){
    record.parse(payload);
    result=await gateway(path,"GET",undefined,bearer);
  } else if(action==="inquiry-note"){
    const {change,version}=record.extend({change:note,version:z.number().int().positive()}).parse(payload);
    result=await gateway(path,"PATCH",change,bearer,{version});
  } else {
    const endpoint=action==="inquiry-acknowledge"?"acknowledge":action==="inquiry-close"?"close":"qualify";
    const schema=endpoint==="close"?close:endpoint==="qualify"?qualify:z.strictObject({});
    const {change,intent}=command.extend({change:schema}).parse(payload);
    result=await gateway(path+"/"+endpoint,"POST",change,bearer,{idempotencyKey:intent});
  }
  const saved=checked(inquiry,result);
  if(saved.id!==inquiryId) throw new GatewayError(502,"INVALID_GATEWAY_RESPONSE");
  return saved;
}
