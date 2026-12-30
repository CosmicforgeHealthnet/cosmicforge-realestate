import { z } from "zod";
import { id } from "./contracts";
import { checked, gateway, GatewayError } from "./gateway";
import { propertyDetail, unitKind } from "./portfolio-contracts";

export const propertyActions = new Set(["property-update", "property-archive", "property-history", "unit-list", "unit-add", "unit-edit"]);
const target = { workspaceId: id, propertyId: id };
const version = z.number().int().positive();
const label = z.string().trim().min(1).max(80);
const number = (low: number, high: number) => z.number().int().min(low).max(high);
const sizes = {
  bedrooms: number(0, 100), bathrooms: number(0, 100), floor_number: number(-10, 300),
  floor_area_sqm: number(1, 10000000),
};
const edit = z.strictObject({
  title: z.string().trim().min(3).max(160), description: z.string().trim().max(10000),
  bedrooms: number(0, 500).optional(), bathrooms: number(0, 500).optional(),
  floor_area_sqm: number(1, 100000000).optional(), year_built: number(1600, 2200).optional(),
});

const state = z.enum(["ACTIVE", "ARCHIVED"]);
const measurements = z.strictObject(sizes).partial();
const create = measurements.extend({ parent_unit_id: id.optional(), unit_type: unitKind, label });
const change = measurements.extend({ label, status: state.optional() });
const unit = z.object({
  id, property_id: id, parent_unit_id: id.nullish(), unit_type: unitKind, label, version, status: state,
  bedrooms: sizes.bedrooms.nullish(), bathrooms: sizes.bathrooms.nullish(),
  floor_number: sizes.floor_number.nullish(), floor_area_sqm: sizes.floor_area_sqm.nullish(),
});
const history = z.object({ id, event_type: z.string(), summary: z.string(), occurred_at: z.iso.datetime({ offset: true }) });
export type Unit = z.infer<typeof unit>;
export type PropertyEvent = z.infer<typeof history>;

export async function propertyData(action: string, value: unknown, bearer: string) {
  const { propertyId } = z.object(target).parse(value);
  const base = "/api/v1/owner/properties/" + propertyId;
  const path = base + "/units";
  const record = propertyDetail.refine((r) => r.id === propertyId);
  const child = unit.refine((r) => r.property_id === propertyId);
  if (action === "property-update") {
    const input = z.strictObject({ ...target, version, draft: edit }).parse(value);
    return checked(record.refine((r) => r.version > input.version), await gateway(base, "PATCH", input.draft, bearer, { version: input.version }));
  }
  if (action === "property-archive") {
    const input = z.strictObject({ ...target, intent: id, reason: z.string().trim().min(3).max(500) }).parse(value);
    return checked(record.refine((r) => r.status === "ARCHIVED"), await gateway(base + "/archive", "POST", { reason: input.reason }, bearer, { idempotencyKey: input.intent }));
  }
  if (action === "unit-add") {
    const input = z.strictObject({ ...target, intent: id, draft: create }).parse(value);
    return checked(child, await gateway(path, "POST", input.draft, bearer, { idempotencyKey: input.intent }));
  }
  if (action === "unit-edit") {
    const input = z.strictObject({ ...target, unitId: id, version, draft: change }).parse(value);
    return checked(child.refine((r) => r.id === input.unitId && r.version > input.version),
      await gateway(path + "/" + input.unitId, "PATCH", input.draft, bearer, { version: input.version }));
  }
  if (action === "unit-list") {
    const input = z.strictObject({ ...target, archived: z.boolean() }).parse(value);
    return checked(z.object({ data: z.array(child), page: z.object({ has_more: z.literal(false) }) }),
      await gateway(path + "?include_archived=" + input.archived, "GET", undefined, bearer, { paginated: true })).data;
  }
  if (action !== "property-history") throw new GatewayError(404, "NOT_FOUND");
  const input = z.strictObject({ ...target, cursor: z.string().min(1).max(512).optional() }).parse(value);
  const params = new URLSearchParams({ limit: "20" });
  if (input.cursor) params.set("cursor", input.cursor);
  const result = checked(z.object({ data: z.array(history).max(20), page: z.object({ has_more: z.boolean(), next_cursor: z.string().nullable() }) }),
    await gateway(base + "/history?" + params, "GET", undefined, bearer, { paginated: true }));
  if (result.page.has_more && (!result.page.next_cursor || result.page.next_cursor === input.cursor)) throw new GatewayError(502, "INVALID_GATEWAY_RESPONSE");
  return { items: result.data, next: result.page.has_more ? result.page.next_cursor : null };
}
