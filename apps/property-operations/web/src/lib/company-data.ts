import { z } from "zod";
import { id, workspaceSource } from "./contracts";
import { checked, gateway, GatewayError, prefix } from "./gateway";
import { identityData } from "./verification-data";

export const companyActions = new Set([
  "company-profile", "company-details", "company-case", "company-renew", "company-refresh",
  "company-submit", "company-attach", "company-upload", "company-upload-complete", "company-file",
]);

const profile = z.object({
  organisation_id: id, name: z.string(), state: z.string(), version: z.number().int().positive(),
  registered_name: z.string().nullish(), registration_number: z.string().nullish(), jurisdiction: z.string().nullish(),
});
const link = z.object({ case_id: id, provider_status: z.string(), expires_at: z.string().nullish() });
const status = z.object({ verification_id: id, status: z.string(), reason_code: z.string().nullish() });
const path = "/api/v1/business/organisation";
const review = path + "/verification";
export type CompanyProfile = z.infer<typeof profile> & { review?: z.infer<typeof link> };

type AccountCall = (path: string, method: string, body?: unknown) => Promise<unknown>;
export async function companyData(action: string, payload: unknown, account: AccountCall) {
  const { organisation_id, ...input } = z.looseObject({ organisation_id: id }).parse(payload);
  const sources = checked(z.object({ items: z.array(workspaceSource) }), await account(prefix + "/workspaces/origins", "GET"));
  if (!sources.items.some((item) => item.origin === "BUSINESS" && item.role === "REPRESENTATIVE" &&
      item.organisation_id === organisation_id)) throw new GatewayError(403, "PERMISSION_DENIED");
  const grant = checked(z.object({
    organisation_id: z.literal(organisation_id), access_token: z.string().min(1), origin: z.literal("BUSINESS"),
  }), await account(prefix + "/auth/origin-access", "POST", { origin: "BUSINESS", organisation_id }));
  const bearer = grant.access_token;
  if (action === "company-profile") {
    const data = checked(profile, await gateway(path, "GET", undefined, bearer));
    if (data.organisation_id !== organisation_id) throw new GatewayError(403, "PERMISSION_DENIED");
    try {
      return { ...data, review: checked(link, await gateway(review, "GET", undefined, bearer)) };
    } catch (e) {
      if (e instanceof GatewayError && e.status === 404 && e.code === "RESOURCE_NOT_FOUND" && data.state === "DRAFT") return data;
      throw e;
    }
  }
  if (action === "company-upload" || action === "company-upload-complete" || action === "company-file") {
    return identityData(action.replace("company-", "identity-"), input, bearer, z.literal("CAC_CERTIFICATE"));
  }
  const { intent, ...values } = z.looseObject({ intent: id }).parse(input);
  const opts = { idempotencyKey: intent };
  if (action === "company-details") {
    const update = z.strictObject({
      version: z.number().int().positive(), registered_name: z.string().trim().min(1).max(200),
      registration_number: z.string().trim().min(1).max(200), jurisdiction: z.string().regex(/^[A-Z]{2}$/),
    }).parse(values);
    const data = checked(profile, await gateway(path, "PATCH", update, bearer, opts));
    if (data.organisation_id !== organisation_id || data.version <= update.version) throw new GatewayError(502, "INVALID_GATEWAY_RESPONSE");
    return data;
  }
  if (action === "company-attach") {
    const file = z.strictObject({ media_id: id }).parse(values);
    return checked(z.object({ evidence_id: id, media_id: z.literal(file.media_id) }), await gateway(
      review + "/evidence", "POST", { ...file, evidence_type: "INCORPORATION_CERTIFICATE" }, bearer, opts,
    ));
  }
  const suffix = { "company-case": "", "company-submit": "/submit", "company-refresh": "/refresh", "company-renew": "/renew" }[action];
  if (suffix === undefined) throw new GatewayError(404, "NOT_FOUND");
  const body = suffix === "/renew" ? z.strictObject({ previous_verification_id: id }).parse(values) : z.strictObject({}).parse(values);
  return checked(status, await gateway(review + suffix, "POST", body, bearer, opts));
}
