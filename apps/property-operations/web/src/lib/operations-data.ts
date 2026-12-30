import { z } from "zod";
import {booking} from "./stay-contracts";
import {stayActions,stayData} from "./stay-data";
import {facilityActions,facilityData} from "./facility-data";
import {repairActions,repairData} from "./repair-data";
import {repair} from "./maintenance";
import { id } from "./contracts";
import { checked, gateway, GatewayError } from "./gateway";
import { maintenanceInput, maintenanceRecord, maintenanceStatuses, stayRecord, stayStatuses } from "./operations-contracts";

export const operationsActions = new Set([
  ...stayActions,...facilityActions,...repairActions, "owner-maintenance", "owner-maintenance-detail", "owner-create-maintenance", "owner-stays", "owner-stay",
]);

export async function operationsData(action: string, value: unknown, bearer: string) {
  if(stayActions.has(action))return stayData(action,value,bearer);
  if(facilityActions.has(action))return facilityData(action,value,bearer);
  if(repairActions.has(action))return repairData(action,value,bearer);
  const maintenance = action !== "owner-stays" && action !== "owner-stay";
  const path = maintenance ? "/api/v1/owner/maintenance" : "/api/v1/owner/shortlet/bookings";
  if (action === "owner-create-maintenance") {
    const input = z.object({ draft: maintenanceInput, intent: id }).parse(value);
    return checked(maintenanceRecord, await gateway(path, "POST", input.draft, bearer, { idempotencyKey: input.intent }));
  }
  if (action === "owner-maintenance-detail" || action === "owner-stay") {
    const input = z.object({ recordId: id }).parse(value);
    const raw = await gateway(path + "/" + input.recordId, "GET", undefined, bearer);
    const record = maintenance ? checked(repair, raw) : checked(booking, raw);
    if (record.id !== input.recordId) throw new GatewayError(502, "INVALID_GATEWAY_RESPONSE");
    return record;
  }
  const input = z.object({ status: z.string().optional(), cursor: z.string().max(512).optional() }).parse(value);
  const filters = new URLSearchParams({ limit: "20" });
  if (input.status) filters.set("status", (maintenance ? maintenanceStatuses : stayStatuses).parse(input.status));
  if (input.cursor) filters.set("cursor", input.cursor);
  const envelope = checked(z.object({
    data: z.array(z.unknown()), page: z.object({ has_more: z.boolean(), next_cursor: z.string().nullable() }),
  }), await gateway(path + "?" + filters, "GET", undefined, bearer, { paginated: true }));
  return {
    items: maintenance ? checked(z.array(maintenanceRecord), envelope.data) : checked(z.array(stayRecord), envelope.data),
    cursor: envelope.page.has_more ? envelope.page.next_cursor : null,
  };
}
