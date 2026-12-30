import {z} from "zod";
import {id} from "./contracts";
import {gateway,checked,GatewayError} from "./gateway";

const base="/api/v1/notifications/push-endpoints";
const endpoint=z.object({
  endpoint_id:id,platform:z.enum(["WEB","IOS","ANDROID"]),
  status:z.literal("ACTIVE"),provider:z.literal("FCM"),
  last_seen_at:z.iso.datetime({offset:true}),created_at:z.iso.datetime({offset:true}),
  app_version:z.string().max(128).nullish(),
});
export type PushDevice=z.infer<typeof endpoint>;
export const deviceActions=new Set(["push-devices","push-remove"]);

export async function deviceData(action:string,value:unknown,bearer:string){
  const read=async()=>checked(z.array(endpoint),await gateway(base,"GET",undefined,bearer));
  if(action==="push-devices"){
    z.strictObject({}).parse(value);
    return read();
  }
  if(action==="push-remove"){
    const input=z.strictObject({endpointId:id,lastSeen:endpoint.shape.last_seen_at}).parse(value);
    const target=(await read()).find(v=>v.endpoint_id===input.endpointId);
    if(!target||target.last_seen_at!==input.lastSeen)throw new GatewayError(409,"DEVICE_CHANGED");
    checked(z.null(),await gateway(base+"/"+input.endpointId,"DELETE",undefined,bearer));
    return null;
  }
  throw new GatewayError(404,"NOT_FOUND");
}
