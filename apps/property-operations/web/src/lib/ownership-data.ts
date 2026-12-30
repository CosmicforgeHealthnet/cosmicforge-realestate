import { z } from "zod";
import { id } from "./contracts";
import { checked, gateway, GatewayError } from "./gateway";
import { identityData } from "./verification-data";

export const ownershipActions = new Set([
  "ownership-record", "ownership-add", "ownership-submit", "ownership-history",
  "ownership-sync", "ownership-upload", "ownership-upload-complete", "ownership-file",
]);

const kind = z.enum(["CERTIFICATE_OF_OCCUPANCY", "DEED_OF_ASSIGNMENT", "SURVEY_PLAN", "POWER_OF_ATTORNEY"]);
const keys = z.object({ workspaceId: id, propertyId: id });
const record = z.object({
  property_id: id,
  primary: z.object({
    status: z.string(), claim_type: z.string(), reason_code: z.string().nullish(),
    documents: z.array(z.object({
      id, document_type: z.string(), media_status: z.string(), submitted_to_verification: z.boolean(),
    })),
  }),
  parties: z.array(z.object({ id, party_role: z.string(), display_name: z.string(), status: z.string() })),
});
const review = z.object({
  verification_id: id, verification_type: z.literal("PROPERTY_AUTHORITY"), status: z.string(),
  reason_code: z.string().nullish(), expires_at: z.iso.datetime({ offset: true }).nullish(),
});
export type OwnershipRecord = z.infer<typeof record>;
export type AuthorityCase = z.infer<typeof review>;

export async function ownershipData(action: string, value: unknown, bearer: string) {
  const { propertyId, workspaceId, ...body } = keys.loose().parse(value);
  if (!workspaceId) throw new GatewayError(403, "PERMISSION_DENIED");
  const base = "/api/v1/owner/properties/" + propertyId;
  if (action === "ownership-history") {
    const { cursor } = z.strictObject({ cursor: z.string().max(512).optional() }).parse(body);
    const query = new URLSearchParams({ limit: "20" });
    if (cursor) query.set("cursor", cursor);
    const page = checked(z.object({
      data: z.array(review), page: z.object({ has_more: z.boolean(), next_cursor: z.string().nullable() }),
    }), await gateway(base + "/verification?" + query, "GET", undefined, bearer, { paginated: true }));
    return { items: page.data, cursor: page.page.has_more ? page.page.next_cursor : null };
  }
  if (action === "ownership-sync") {
    const { caseId, intent } = z.strictObject({ caseId: id, intent: id }).parse(body);
    const result = checked(review, await gateway("/api/v1/owner/verification/" + caseId + "/sync", "POST", {}, bearer, { idempotencyKey: intent }));
    if (result.verification_id !== caseId) throw new GatewayError(502, "INVALID_GATEWAY_RESPONSE");
    return result;
  }
  if (["ownership-upload", "ownership-upload-complete", "ownership-file"].includes(action)) {
    return identityData(action.replace("ownership-", "identity-"), body, bearer, kind);
  }
  let result;
  if (action === "ownership-record") {
    result = await gateway(base + "/ownership", "GET", undefined, bearer);
  } else if (action === "ownership-add") {
    const { intent, evidence } = z.strictObject({
      intent: id, evidence: z.array(z.strictObject({ media_id: id, evidence_type: kind })).min(1).max(4),
    }).parse(body);
    result = await gateway(base + "/ownership", "POST", {
      documents: evidence.map((item) => ({ document_type: item.evidence_type, media_id: item.media_id })),
    }, bearer, { idempotencyKey: intent });
  } else {
    const { intent } = z.strictObject({ intent: id }).parse(body);
    result = await gateway(base + "/verification", "POST", {}, bearer, { idempotencyKey: intent });
  }
  const response = checked(record, result);
  if (response.property_id !== propertyId) throw new GatewayError(502, "INVALID_GATEWAY_RESPONSE");
  return response;
}
