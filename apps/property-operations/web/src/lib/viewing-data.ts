import {z} from "zod";
import {id} from "./contracts";
import {checked,gateway,GatewayError} from "./gateway";
import {cancellations,slotInput,viewingSlot} from "./viewing-contracts";

export const slotActions=new Set(["viewing-slots","slot-create","slot-cancel"]);
const scope=z.strictObject({workspaceId:id,listingId:id});
const command=scope.extend({intent:id});
const path="/api/v1/owner/viewing-slots";

export async function slotData(action:string,payload:unknown,bearer:string){
  const invalid=()=>new GatewayError(502,"INVALID_GATEWAY_RESPONSE");
  if(action==="viewing-slots"){
    const input=scope.parse(payload);
    const page=checked(z.object({data:z.array(viewingSlot),page:z.object({has_more:z.literal(false)})}),
      await gateway(path+"?listing_id="+input.listingId,"GET",undefined,bearer,{paginated:true}));
    if(page.data.some(slot=>slot.listing_id!==input.listingId))throw invalid();
    return page.data;
  }
  if(action==="slot-create"){
    const {listingId,slot,intent}=command.extend({slot:slotInput}).parse(payload);
    const saved=checked(viewingSlot,await gateway(path,"POST",{...slot,listing_id:listingId},bearer,{idempotencyKey:intent}));
    if(saved.listing_id!==listingId||saved.status!=="OPEN"||saved.mode!==slot.mode||
      Date.parse(saved.starts_at)!==Date.parse(slot.starts_at)||Date.parse(saved.ends_at)!==Date.parse(slot.ends_at))throw invalid();
    return saved;
  }
  const {slotId,listingId,reason,intent}=command.extend({slotId:id,reason:cancellations}).parse(payload);
  const closed=checked(viewingSlot,await gateway(path+"/"+slotId+"/cancel","POST",{reason_code:reason},bearer,{idempotencyKey:intent}));
  if(closed.listing_id!==listingId||closed.id!==slotId||closed.status!=="CANCELLED")throw invalid();
  return closed;
}
