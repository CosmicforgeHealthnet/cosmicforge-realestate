import { z } from "zod";
import { email, id, workspaceSource } from "./contracts";
import { checked, gateway, GatewayError, prefix } from "./gateway";

export const staffActions = new Set(["team-staff", "team-roles", "team-invitations", "team-invite", "team-revoke"]);
const list = z.strictObject({ workspaceId: id, offset: z.number().int().min(0).max(1_000_000) });
const role = z.object({
  role_id: id, name: z.string(), version: z.number().int(), active: z.boolean(), capabilities: z.array(z.string()),
});
const member = z.object({
  staff_id: id, display_name: z.string(), email: z.string(), role_name: z.string(), scope_kind: z.string(),
  status: z.string(), grants: z.array(z.object({ capability: z.string(), scope_kind: z.string(), deny: z.boolean() })),
});
const invitation = z.object({
  invitation_id: id, email: z.string(), status: z.string(), expires_at: z.string().nullish(),
});
export type StaffRole = z.infer<typeof role>;
export type Employee = z.infer<typeof member>;
export type Invitation = z.infer<typeof invitation>;
export type TeamPage<T> = { items: T[]; offset: number; next: number | null };
const reason = z.string().trim().min(3).max(2000);
const common = { workspaceId: id, intent: id, reason };
const base = "/api/v1/business";

export async function staffData(action: string, value: unknown, workspaceId: string | undefined,
  account: (path: string, method: string, data?: unknown) => Promise<unknown>) {
  const sources = checked(z.object({ items: z.array(workspaceSource) }), await account(prefix + "/workspaces/origins", "GET"));
  // A representative can configure the initial team during company onboarding.
  // An unverified company is never imported as an active workspace.
  const setup = workspaceId ? undefined : z.looseObject({ organisation_id: id }).parse(value);
  const company = sources.items.find((s) => s.origin === "BUSINESS" && (workspaceId
    ? s.verified && s.workspace_id === workspaceId : !s.verified && s.organisation_id === setup?.organisation_id));
  if (!company?.organisation_id || company.role !== "REPRESENTATIVE") throw new GatewayError(403, "PERMISSION_DENIED");
  const org = company.organisation_id;
  const grant = checked(z.object({
    origin: z.literal("BUSINESS"), organisation_id: z.literal(org), access_token: z.string().min(1),
  }), await account(prefix + "/auth/origin-access", "POST", { origin: "BUSINESS", organisation_id: org }));
  const bearer = grant.access_token;
  if (setup) {
    const current = checked(z.object({ organisation_id: z.literal(org), state: z.string() }),
      await gateway(base + "/organisation", "GET", undefined, bearer));
    if (!["DRAFT", "KYB_PENDING"].includes(current.state)) throw new GatewayError(403, "PERMISSION_DENIED");
    const { organisation_id, ...input } = setup;
    value = { ...input, workspaceId: organisation_id };
  }
  if (action === "team-revoke") {
    const input = z.strictObject({ ...common, invitation: id }).parse(value);
    return checked(z.object({ revoked: z.literal(true) }), await gateway(
      base + "/staff/invitations/" + input.invitation + "/revoke", "POST", { reason: input.reason }, bearer, { idempotencyKey: input.intent },
    ));
  }
  if (action === "team-invite") {
    const input = z.strictObject({
      ...common, email, role: id, capabilities: z.array(z.string().min(1)).min(1).max(100),
      inherit: z.boolean(), approval: id.optional(),
    }).parse(value);
    const current = checked(role, await gateway(base + "/roles/" + input.role, "GET", undefined, bearer));
    if (current.role_id !== input.role || !current.active || new Set(input.capabilities).size !== input.capabilities.length ||
        input.capabilities.some((v) => !current.capabilities.includes(v))) throw new GatewayError(409, "ROLE_CHANGED");
    return checked(z.object({ invitation_id: id, status: z.literal("INVITED"), notification_status: z.string() }),
      await gateway(base + "/staff", "POST", {
        email: input.email, role_id: current.role_id, reason: input.reason, approval_id: input.approval,
        grants: input.capabilities.map((capability) => ({ capability, scope_kind: "COMPANY", scope_id: org, inherit: input.inherit })),
      }, bearer, { idempotencyKey: input.intent }));
  }
  const { offset } = list.parse(value);
  const limit = 20;
  const path = action === "team-roles" ? "/roles" : action === "team-invitations" ? "/staff/invitations" : "/staff";
  const result = await gateway(base + path + "?limit=20&offset=" + offset, "GET", undefined, bearer);
  const schema = action === "team-roles" ? role : action === "team-invitations" ? invitation : member;
  const page = checked(z.object({
    offset: z.literal(offset), limit: z.literal(limit), items: z.array(schema).max(limit), next_offset: z.number().int().optional(),
  }), result);
  const scanned = page.next_offset ?? offset + page.items.length;
  return { items: page.items, offset, next: scanned === offset + limit ? scanned : null };
}
