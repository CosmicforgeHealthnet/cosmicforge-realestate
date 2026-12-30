import { z } from "zod";
import { id } from "./contracts";
import { checked, gateway } from "./gateway";

export const identityActions = new Set([
  "identity-cases", "identity-submit", "identity-sync",
  "identity-upload", "identity-upload-complete", "identity-file",
]);
const evidenceType = z.enum(["ID_DOCUMENT_FRONT", "ID_DOCUMENT_BACK", "PHOTO_WITH_DOCUMENT"]);
const review = z.object({
  verification_id: id, verification_type: z.literal("IDENTITY"), status: z.string(),
  reason_code: z.string().nullish(), expires_at: z.iso.datetime({ offset: true }).nullish(),
});
const media = z.object({ media_id: id, status: z.string(), scan_status: z.string() });
const verification = "/api/v1/owner/verification";
export type IdentityCase = z.infer<typeof review>;
export type EvidenceFile = z.infer<typeof media>;

export async function identityData(action: string, value: unknown, bearer: string, uploadKind: z.ZodType<string> = evidenceType, mediaClass: "IMAGE"|"DOCUMENT"|"VERIFICATION_DOCUMENT"="VERIFICATION_DOCUMENT") {
  if (action === "identity-cases") {
    const input = z.strictObject({ cursor: z.string().max(512).optional() }).parse(value);
    const query = new URLSearchParams({ limit: "20" });
    if (input.cursor) query.set("cursor", input.cursor);
    const envelope = checked(z.object({
      data: z.array(review), page: z.object({ has_more: z.boolean(), next_cursor: z.string().nullable() }),
    }), await gateway(verification + "?" + query, "GET", undefined, bearer, { paginated: true }));
    return { items: envelope.data, cursor: envelope.page.has_more ? envelope.page.next_cursor : null };
  }
  if (action === "identity-submit") {
    const input = z.strictObject({
      intent: id, evidence: z.array(z.strictObject({ media_id: id, evidence_type: evidenceType })).min(1).max(3),
    }).parse(value);
    return checked(review, await gateway(verification, "POST", { evidence: input.evidence }, bearer, { idempotencyKey: input.intent }));
  }
  if (action === "identity-sync") {
    const input = z.strictObject({ intent: id, caseId: id }).parse(value);
    return checked(review, await gateway(verification + `/${input.caseId}/sync`, "POST", {}, bearer, { idempotencyKey: input.intent }));
  }
  if (action === "identity-upload") {
    const { intent, evidence_type, ...metadata } = z.strictObject({
      intent: id, evidence_type: uploadKind, filename: z.string().min(1).max(255),
      mime_type: mediaClass==="IMAGE"?z.enum(["image/jpeg","image/png"]):z.enum(["application/pdf", "image/jpeg", "image/png"]),
      size_bytes: z.number().int().min(1).max(15 * 1024 * 1024), checksum_sha256: z.string().regex(/^[0-9a-f]{64}$/),
    }).parse(value);
    return checked(z.object({
      media, upload: z.object({
        url: z.url(), method: z.literal("PUT"), headers: z.record(z.string(), z.string()).optional(),
      }),
    }), await gateway("/api/v1/media/uploads", "POST", {
      ...metadata, media_class: mediaClass, document_type: evidence_type,
      access_classification: "DOMAIN_RESTRICTED",
    }, bearer, { idempotencyKey: intent }));
  }
  if (action === "identity-upload-complete") {
    const input = z.strictObject({ mediaId: id, intent: id }).parse(value);
    return checked(media, await gateway(`/api/v1/media/${input.mediaId}/complete`, "POST", {}, bearer, {
      idempotencyKey: input.intent,
    }));
  }
  const input = z.strictObject({ mediaId: id }).parse(value);
  return checked(media, await gateway(`/api/v1/media/${input.mediaId}`, "GET", undefined, bearer));
}
