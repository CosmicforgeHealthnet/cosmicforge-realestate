import { z } from "zod";
import { id } from "./contracts";
import { checked, gateway, GatewayError } from "./gateway";
import { identityData } from "./verification-data";

export const photoActions = new Set(["photo-upload","photo-complete","photo-scan","photo-attach","photo-remove","property-photos","listing-photos"]);
const photo = z.object({
  id, media_id: id, purpose: z.string(), position: z.number().int(), caption: z.string().nullish(), media_status: z.string(),
});
export type Photo = z.infer<typeof photo>;
const target = { workspaceId: id, propertyId: id };
const file = z.object({ media_id: id, status: z.string(), scan_status: z.string() });

export async function photoData(action: string, value: unknown, bearer: string) {
  const { propertyId, workspaceId, ...body } = z.looseObject(target).parse(value);
  if (!workspaceId) throw new GatewayError(403, "PERMISSION_DENIED");
  const path = "/api/v1/owner/properties/" + propertyId + "/media";
  if (action === "photo-upload") {
    const { intent, ...metadata } = z.strictObject({
      intent: id, filename: z.string().min(1).max(255), mime_type: z.enum(["image/jpeg","image/png"]),
      size_bytes: z.number().int().min(1).max(15 * 1024 * 1024), checksum_sha256: z.string().regex(/^[0-9a-f]{64}$/),
    }).parse(body);
    return checked(z.object({
      media: file, upload: z.object({ method: z.literal("PUT"), url: z.url(), headers: z.record(z.string(), z.string()).optional() }),
    }), await gateway("/api/v1/media/uploads", "POST", { ...metadata, media_class: "IMAGE" }, bearer, { idempotencyKey: intent }));
  }
  if (action === "photo-complete" || action === "photo-scan") {
    const result = await identityData(action === "photo-complete" ? "identity-upload-complete" : "identity-file", body, bearer);
    return checked(file.refine((v) => v.media_id === body.mediaId), result);
  }
  if (action === "photo-attach") {
    const input = z.strictObject({ intent: id, mediaId: id, caption: z.string().trim().min(1).max(200) }).parse(body);
    return checked(photo.refine((v) => v.media_id === input.mediaId && v.purpose === "PHOTO"),
      await gateway(path, "POST", { media_id: input.mediaId, purpose: "PHOTO", caption: input.caption }, bearer, { idempotencyKey: input.intent }));
  }
  if (action === "photo-remove") {
    const input = z.strictObject({ intent: id, link: id }).parse(body);
    return checked(z.object({ id: z.literal(input.link), removed: z.literal(true) }),
      await gateway(path + "/" + input.link, "DELETE", {}, bearer, { idempotencyKey: input.intent }));
  }
  const photos = checked(z.object({ data: z.array(photo), page: z.object({ has_more: z.literal(false) }) }),
    await gateway(path, "GET", undefined, bearer, { paginated: true })).data
    .filter((item) => ["PHOTO", "FLOOR_PLAN", "VIDEO", "VIRTUAL_TOUR"].includes(item.purpose));
  if (action === "property-photos") return photos;
  const input = z.strictObject({ listingId: id, version: z.number().int().positive(), selection: z.array(id).max(50) }).parse(body);
  const ready = new Set(photos.filter((item) => item.media_status === "READY").map((item) => item.media_id));
  if (new Set(input.selection).size !== input.selection.length || input.selection.some((item) => !ready.has(item))) {
    throw new GatewayError(409, "MEDIA_CHANGED");
  }
  const media = input.selection.map((media_id, position) => ({ media_id, position, is_cover: position === 0 }));
  const result = await gateway("/api/v1/owner/listings/" + input.listingId, "PATCH", { media }, bearer, { version: input.version });
  return checked(z.object({ id: z.literal(input.listingId), property_id: z.literal(propertyId), version: z.number().int().gt(input.version) }), result);
}
