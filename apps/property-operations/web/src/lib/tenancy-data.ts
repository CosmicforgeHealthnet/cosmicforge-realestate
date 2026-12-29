import { z } from "zod";
import { id } from "./contracts";
import { checked, gateway, GatewayError } from "./gateway";

import { obligation, tenancy, tenancyStatus } from "./tenancy-contracts";

export const tenancyActions = new Set(["owner-tenancies", "owner-tenancy", "owner-tenancy-rent"]);

export async function tenancyData(action: string, value: unknown, bearer: string) {
  const request = z.object({
    tenancyId: id.optional(), status: tenancyStatus.optional(), cursor: z.string().max(512).optional(),
  }).parse(value);
  let path = "/api/v1/owner/tenancies";
  if (action !== "owner-tenancies") path += "/" + id.parse(request.tenancyId);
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
