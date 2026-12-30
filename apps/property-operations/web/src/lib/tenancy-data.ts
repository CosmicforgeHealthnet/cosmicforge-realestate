import { z } from "zod";
import { id } from "./contracts";
import { checked, gateway, GatewayError } from "./gateway";

import { notice,noticeTemplate,noticeKinds,deposit, obligation, tenancy, tenancyStatus, leaseCommands, accessItem, checklist, renewal, departure, type LeaseCommand } from "./tenancy-contracts";

const commands = Object.keys(leaseCommands).map(v=>"lease-"+v);
export const tenancyActions = new Set([...commands, "lease-notices","lease-templates","lease-deposit","lease-history","lease-keys","lease-checklist","lease-renewals","lease-departure","owner-tenancies", "owner-tenancy", "owner-tenancy-rent"]);

export async function tenancyData(action: string, value: unknown, bearer: string) {
  const request = z.object({
    tenancyId: id.optional(), status: tenancyStatus.optional(), cursor: z.string().max(512).optional(),
  }).parse(value);
  let path = "/api/v1/owner/tenancies";
  if (action !== "owner-tenancies") path += "/" + id.parse(request.tenancyId);
  if(action.startsWith("lease-")) return leaseAction(action,value,bearer,path);
  if (action === "owner-tenancy") {
    const record = checked(tenancy, await gateway(path, "GET", undefined, bearer));
    if (record.id !== request.tenancyId) throw new GatewayError(502, "INVALID_GATEWAY_RESPONSE");
    return record;
  }
  if (action === "owner-tenancy-rent") path += "/rent-obligations";
  const query = new URLSearchParams({ limit: "20" });
  if (request.status && action === "owner-tenancies") query.set("status", request.status);
  if (request.cursor) query.set("cursor", request.cursor);
  const envelope = checked(z.object({
    data: z.array(z.unknown()), page: z.object({ has_more: z.boolean(), next_cursor: z.string().nullable() }),
  }), await gateway(path + "?" + query, "GET", undefined, bearer, { paginated: true }));
  const items = action === "owner-tenancy-rent"
    ? checked(z.array(obligation.refine((row) => row.tenancy_id === request.tenancyId)), envelope.data)
    : checked(z.array(tenancy), envelope.data);
  return { items, cursor: envelope.page.has_more ? envelope.page.next_cursor : null };
}

const scope=z.strictObject({workspaceId:id,tenancyId:id,target:id.optional(),phase:z.enum(["MOVE_IN","MOVE_OUT"]).optional()});
const mismatch=()=>new GatewayError(502,"INVALID_GATEWAY_RESPONSE");
async function leaseAction(action:string,value:unknown,bearer:string,path:string){
  const read=(suffix:string)=>gateway(path+suffix,"GET",undefined,bearer);
  const {tenancyId,target,phase}=scope.strip().parse(value);
  const bound=(row:{tenancy_id:string})=>row.tenancy_id===tenancyId;
  const listRenewals=async()=>checked(z.array(renewal.refine(bound)),await read("/renewals"));
  const rentPath="/api/v1/owner/rent-obligations/";
  const readDue=async()=>checked(obligation.refine(v=>bound(v)&&v.id===target),await gateway(rentPath+id.parse(target),"GET",undefined,bearer));
  const inspection=()=>scope.shape.phase.unwrap().parse(phase)==="MOVE_IN"?"/move-in-checklist":"/move-out-checklist";
  const sheet=checklist.refine(v=>bound(v)&&v.phase===phase);
  switch(action){
    case "lease-notices":return checked(z.array(notice.refine(bound)),await read("/notices"));
    case "lease-templates":{
      const {country,kind}=scope.extend({country:z.string().regex(/^[A-Z]{2}$/),kind:z.enum(noticeKinds)}).parse(value);
      return checked(z.array(noticeTemplate.refine(t=>t.country===country&&t.notice_type===kind)),
        await gateway("/api/v1/owner/notice-templates?"+new URLSearchParams({country,notice_type:kind}),"GET",undefined,bearer));
    }
    case "lease-deposit":return checked(deposit,await read("/deposit"));
    case "lease-history":return readDue();
    case "lease-keys":return checked(z.array(accessItem),await read("/keys"));
    case "lease-checklist":return checked(sheet,await read(inspection()));
    case "lease-renewals":return listRenewals();
    case "lease-departure":return checked(departure.refine(bound),await read("/move-out"));
  }
  if(!commands.includes(action)) throw mismatch();
  const cmd=action.slice(6) as LeaseCommand;
  const {intent,change}=scope.extend({intent:id,change:leaseCommands[cmd]}).parse(value);
  const post=(route:string)=>gateway(route,"POST",change,bearer,{idempotencyKey:intent});
  switch(cmd){
    case "draft":return checked(notice.refine(bound),await post(path+"/notices"));
    case "issue":case "delivery":case "acknowledge":{
      const records=checked(z.array(notice.refine(bound)),await read("/notices"));
      if(!records.some(r=>r.id===target))throw new GatewayError(409,"NOTICE_NOT_FOUND");
      return checked(notice.refine(r=>bound(r)&&r.id===target),await post("/api/v1/owner/notices/"+id.parse(target)+"/"+cmd));
    }
    case "settlement":case "concede":{
      const current=checked(deposit,await read("/deposit"));
      if(current.id!==target)throw new GatewayError(409,"DEPOSIT_CHANGED");
      return checked(deposit.refine(v=>v.id===current.id&&v.currency===current.currency),await post(path+"/deposit/"+cmd));
    }
    case "move-in":case "cancel":
      return checked(tenancy.refine(v=>v.id===tenancyId&&v.status===(cmd==="cancel"?"ENDED":"ACTIVE")),await post(path+"/"+cmd));
    case "issue-key":return checked(accessItem,await post(path+"/keys"));
    case "return-key":return checked(accessItem.refine(v=>v.id===target&&!!v.returned_at),await post(path+"/keys/"+id.parse(target)+"/return"));
    case "decision":
      await readDue();
      return checked(obligation.refine(v=>bound(v)&&v.id===target),await post(rentPath+target+"/decision"));
    case "condition-items":case "condition-submit":
      return checked(sheet,await post(path+inspection()+"/"+cmd.slice(10)));
    case "renewal":return checked(renewal.refine(bound),await post(path+"/renewal"));
    case "response":
      if(!(await listRenewals()).some(r=>r.id===target))throw new GatewayError(409,"RENEWAL_NOT_FOUND");
      return checked(renewal.refine(v=>bound(v)&&v.id===target),await post("/api/v1/owner/renewals/"+id.parse(target)+"/response"));
    case "move-out":return checked(departure.refine(bound),await post(path+"/move-out"));
  }
}
