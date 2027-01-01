import { recoveryCookie, readTicket, recoveryRequest, recoverySummary } from "@/lib/recovery-server";
import { NextRequest, NextResponse } from "next/server";
import { z } from "zod";
import { accountToken, createSession, removeSession } from "@/lib/browser-session";
import {
  affiliation, challenge, credentials, email, factor, factorCode, id, login, notificationPreference,
  origin, otp, phone, preferences, property, quietHours, registration, signInResult,
  workspace, workspaceSource,
} from "@/lib/contracts";
import { checked, gateway, GatewayError, prefix } from "@/lib/gateway";
import { staffActions, staffData } from "@/lib/staff-data";
import { linkActions, linkedData } from "@/lib/linked-data";
import { companyActions, companyData } from "@/lib/company-data";
import { securityActions, securityData } from "@/lib/account-security";
import { deviceActions, deviceData } from "@/lib/push-devices";
import { identityActions, identityData } from "@/lib/verification-data";
import {privacyActions,privacyData} from "@/lib/privacy-data";
import {ownerProfileActions,ownerProfileData} from "@/lib/owner-profile";
import { portfolioActions, scopedData } from "@/lib/scoped-data";

export const dynamic = "force-dynamic";
export const runtime = "nodejs";

const sessionCookie = "ownesto-session";
const token = z.string().min(1).max(2048);
const setupToken = { setup_token: token };
const companyId = { organisation_id: id.optional() };
const contact = z.union([z.strictObject({ email }), z.strictObject({ phone })]);
const recoveryId = z.uuid();
const recoveryRoutes = {
  "recovery-forget": ["",z.strictObject({recovery_id:recoveryId}),null],
  "recovery-start": ["identity-recovery", z.strictObject({ account: contact, contact }), challenge],
  "recovery-verify": ["identity-recovery/verify", z.strictObject({ challenge_id: id, code: otp, remember:z.boolean() }), null],
  "recovery-evidence": ["identity-recovery/evidence", z.strictObject({
    recovery_id: recoveryId, evidence_type: z.enum(["IDENTITY_DOCUMENT", "PHOTO_WITH_DOCUMENT"]),
    filename: z.string().min(1).max(200), mime_type: z.enum(["application/pdf", "image/jpeg", "image/png"]),
    size_bytes: z.number().int().min(1).max(15 * 1024 * 1024), checksum_sha256: z.string().regex(/^[0-9a-f]{64}$/),
  }), null],
  "recovery-uploaded": ["identity-recovery/evidence/complete", z.strictObject({ recovery_id: recoveryId, media_id: id }), null],
  "recovery-submit": ["identity-recovery/submit", z.strictObject({ recovery_id: recoveryId, full_name: z.string().trim().min(2).max(120) }), null],
  "recovery-status": ["identity-recovery/status", z.strictObject({ recovery_id: recoveryId }), null],
  "recovery-cancel": ["identity-recovery/cancel", z.union([
    z.strictObject({ recovery_id: recoveryId }), z.strictObject({ cancel_code: z.string().trim().min(1).max(60) }),
  ]), null],
} as const;
const publicActions = {
  ...recoveryRoutes,
  register: ["register", registration, challenge],
  login: ["login", login, challenge],
  verify: ["otp/verify", z.strictObject({ challenge_id: id, code: otp }), null],
  "mfa-send": ["mfa/send", z.strictObject({ mfa_token: token, method: z.enum(["SMS", "EMAIL"]) }), null],
  "mfa-verify": ["mfa/verify", z.strictObject({ mfa_token: token, method: factor, code: factorCode }), null],
  "email-send": ["setup/email/send", z.strictObject(setupToken), challenge],
  "email-confirm": ["setup/email/confirm", z.strictObject({ ...setupToken, challenge_id: id, code: otp }), null],
  "factor-start": ["setup/mfa/start", z.strictObject(setupToken), z.object({ secret: z.string().min(1) })],
  "factor-confirm": ["setup/mfa/confirm", z.strictObject({ ...setupToken, code: otp }), null],
  "company-proof": ["setup/company/start", z.strictObject(setupToken), null],
  "company-decision": ["setup/company", z.strictObject({
    ...setupToken, decision: z.enum(["ATTACH", "KEEP_SEPARATE"]),
    mfa_token: token.optional(), method: factor.optional(), code: factorCode.optional(),
  }), null],
  "setup-complete": ["setup/complete", z.strictObject(setupToken), null],
} as const;
const authAnswers = new Set(["verify", "mfa-verify", "setup-complete"]);

function reply(value: unknown, status = 200) {
  return NextResponse.json(value, { status, headers: { "Cache-Control": "no-store" } });
}

function browserOrigin(request: NextRequest) {
  const configured = process.env.OWNESTO_WEB_ORIGIN;
  if (!configured && process.env.NODE_ENV === "production") throw new GatewayError(503, "ORIGIN_NOT_CONFIGURED");
  const origin = new URL(configured || request.nextUrl.origin);
  if (origin.protocol !== "https:" && !(origin.protocol === "http:" && ["localhost", "127.0.0.1", "[::1]"].includes(origin.hostname))) {
    throw new GatewayError(503, "ORIGIN_NOT_CONFIGURED");
  }
  return origin.origin;
}

function cookieOptions(request: NextRequest) {
  const url = new URL(browserOrigin(request));
  return { httpOnly: true, secure: url.protocol === "https:", sameSite: "strict", path: "/" } as const;
}

async function body(request: NextRequest): Promise<unknown> {
  if (!request.headers.get("content-type")?.startsWith("application/json")) {
    throw new GatewayError(415, "INVALID_REQUEST");
  }
  const source = await request.text();
  if (source.length > 16_384) throw new GatewayError(413, "INVALID_REQUEST");
  try { return JSON.parse(source); } catch { throw new GatewayError(400, "INVALID_REQUEST"); }
}

// Match the Flutter chooser. An origin can be offered for setup even when
// the account no longer has a usable membership. Check again on selection.
async function membership(workspaceId: string, read: (path: string, method: string) => Promise<unknown>) {
  const page = z.object({items:z.array(workspace).max(50), next_cursor:id.nullish()});
  let after: string | undefined;
  for (;;) {
    const path = prefix + "/workspaces" + (after ? "?after=" + after : "");
    const {items, next_cursor: cursor} = checked(page, await read(path, "GET"));
    let previous = after;
    for (const item of items) {
      if (previous && item.id <= previous) throw new GatewayError(502, "INVALID_GATEWAY_RESPONSE");
      previous = item.id;
    }
    if (cursor && cursor !== items.at(-1)?.id) throw new GatewayError(502, "INVALID_GATEWAY_RESPONSE");
    const result = items.find(item => item.id === workspaceId);
    if (result) return result;
    if (!cursor || cursor >= workspaceId) throw new GatewayError(403, "MEMBERSHIP_CHANGED");
    after = cursor;
  }
}

async function dispatch(request: NextRequest, action: string) {
  const sessionKey = request.cookies.get(sessionCookie)?.value;
  const secure = cookieOptions(request);
  const expectedAccount = request.headers.get("x-ownesto-account");
  if (expectedAccount && action !== "logout" && !Object.hasOwn(publicActions, action)) {
    if ((await accountToken(sessionKey)).account_id !== expectedAccount) {
      throw new GatewayError(401, "SESSION_CHANGED");
    }
  }
  const recovery = request.cookies.get(recoveryCookie)?.value;
  if (action === "recovery-saved") {
    const saved=readTicket(recovery);
    return reply({data:saved?.remember ? recoverySummary(saved) : null});
  }
  if (Object.hasOwn(publicActions, action)) {
    const [path, schema, output] = publicActions[action as keyof typeof publicActions];
    const payload = schema.parse(await body(request));
    if (action.startsWith("recovery-") && action !== "recovery-start") {
      const result = await recoveryRequest(action,path,payload,recovery);
      const response=reply({data:result.data});
      if (result.cookie!==undefined) response.cookies.set(recoveryCookie,result.cookie,{
        ...secure,expires:result.expires,...(!result.cookie ? {maxAge:0} : {}),
      });
      return response;
    }
    const input = "identifier" in payload
      ? (payload.identifier.includes("@") ? { email: payload.identifier } : { phone: payload.identifier })
      : payload;
    const result = await gateway(prefix + "/auth/" + path, "POST", input);
    if (!authAnswers.has(action)) return reply({ data: output ? checked<unknown>(output, result) : result });
    const parsed = checked(signInResult, result);
    if (parsed.status !== "AUTHENTICATED") return reply({ data: parsed });
    const authenticated = checked(z.object({ tokens: credentials }), result).tokens;
    const key = await createSession(authenticated, sessionKey);
    const response = reply({ data: { status: "AUTHENTICATED" } });
    response.cookies.set(recoveryCookie,"",{...secure,maxAge:0});
    response.cookies.set(sessionCookie, key, {
      ...secure, expires: new Date(authenticated.refresh_token_expires_at),
    });
    return response;
  }

  if (action === "logout") {
    let confirmed = !sessionKey;
    try {
      const active = await accountToken(sessionKey);
      if (expectedAccount && active.account_id !== expectedAccount) throw new GatewayError(401, "SESSION_CHANGED");
      await removeSession(sessionKey);
      await gateway(prefix + "/auth/logout", "POST", undefined, active.access_token);
      confirmed = true;
    } catch (error) {
      if (error instanceof GatewayError && error.code === "SESSION_CHANGED") throw error;
      // Expire the client cookie even if the session store is unreachable.
      await removeSession(sessionKey).catch(() => undefined);
    }
    const response = reply({ data: { confirmed } });
    response.cookies.set(recoveryCookie,"",{...secure,maxAge:0});
    response.cookies.set(sessionCookie, "", { ...secure, maxAge: 0 });
    return response;
  }

  const accountCall = async (path: string, method: string, input?: unknown, idempotencyKey?: string) => {
    const active = await accountToken(sessionKey);
    try {
      return await gateway(path, method, input, active.access_token, { idempotencyKey });
    } catch (error) {
      if (!(error instanceof GatewayError) || error.status !== 401 || method !== "GET") throw error;
      const renewed = await accountToken(sessionKey, active.access_token);
      return gateway(path, method, input, renewed.access_token);
    }
  };
  if (action.startsWith("setup-") && staffActions.has(action.slice(6))) {
    return reply({ data: await staffData(action.slice(6), await body(request), undefined, accountCall) });
  }
  if (linkActions.has(action)) {
    return reply({ data: await linkedData(action, await body(request), accountCall) });
  }
  if (companyActions.has(action)) {
    return reply({ data: await companyData(action, await body(request), accountCall) });
  }
  if (action === "account") {
    const result = await accountCall(prefix + "/account", "GET");
    return reply({ data: checked(z.object({ id, state: z.string(), origins: z.array(origin) }), result) });
  }
  if (action === "workspaces") {
    const result = await accountCall(prefix + "/workspaces/origins", "GET");
    return reply({ data: checked(z.object({ items: z.array(workspaceSource) }), result) });
  }
  if (action === "import-workspace") {
    const input = z.strictObject({ origin, ...companyId }).parse(await body(request));
    const result = await accountCall(prefix + "/workspaces/import-origin", "POST", input);
    return reply({ data: checked(workspace, result) });
  }
  if (action === "create-company") {
    const { name, intent } = z.strictObject({ name: z.string().trim().min(1).max(160), intent: id }).parse(await body(request));
    const result = await accountCall(prefix + "/companies", "POST", { name }, intent);
    return reply({ data: checked(z.object({ organisation_id: id, organisation_state: z.string() }), result) });
  }
  if (action === "accept-invitation") {
    const input = z.strictObject({ invitation_token: token }).parse(await body(request));
    await accountCall(prefix + "/auth/invitations/accept", "POST", input);
    return reply({ data: null });
  }
  if (action === "step-up-challenge") {
    const input = z.strictObject({method:z.enum(["EMAIL","SMS"])}).parse(await body(request));
    const ticket=checked(challenge.refine(v=>v.channel===input.method&&Date.parse(v.expires_at)>Date.now()),
      await accountCall(prefix+"/auth/step-up/challenge","POST",input));
    return reply({data:ticket});
  }
  if (action === "step-up") {
    const input = z.union([
      z.strictObject({method:z.enum(["TOTP","RECOVERY_CODE"]),code:factorCode}),
      z.strictObject({method:z.enum(["EMAIL","SMS"]),code:otp,challenge_id:id}),
    ]).parse(await body(request));
    checked(z.object({ verified: z.literal(true) }), await accountCall(prefix + "/auth/step-up", "POST", input));
    return reply({ data: null });
  }
  if (action === "identity-link-start") {
    const input = z.strictObject({ email }).parse(await body(request));
    const result = await accountCall(prefix + "/auth/identities/login", "POST", input);
    return reply({ data: checked(challenge, result) });
  }
  if (action === "identity-link-confirm") {
    const consent = z.literal(true);
    const input = z.union([
      z.strictObject({ challenge_id: id, code: otp, consent }),
      z.strictObject({ mfa_token: token, method: factor, code: factorCode, consent }),
    ]).parse(await body(request));
    const result = await accountCall(prefix + "/auth/identities/verify", "POST", input);
    return reply({ data: checked(z.union([affiliation, z.object({ status: z.literal("LINKED") })]), result) });
  }
  if (action === "change-email" || action === "change-phone") {
    const kind = action === "change-email" ? "email" : "phone";
    const schema = kind === "email" ? z.strictObject({ email }) : z.strictObject({ phone });
    const input = schema.parse(await body(request));
    const result = await accountCall(prefix + "/auth/" + kind + "/start", "POST", input);
    return reply({ data: checked(challenge, result) });
  }
  if (action === "confirm-email" || action === "confirm-phone") {
    const kind = action === "confirm-email" ? "email" : "phone";
    const input = z.strictObject({ challenge_id: id, code: otp }).parse(await body(request));
    await accountCall(prefix + "/auth/" + kind + "/confirm", "POST", input);
    return reply({ data: null });
  }
  if (privacyActions.has(action) || ownerProfileActions.has(action) || securityActions.has(action) || deviceActions.has(action) || identityActions.has(action) || action === "notifications" || action === "save-notifications" || action === "profile") {
    const proof = await accountCall(prefix + "/auth/origin-access", "POST", { origin: "OWNER" });
    const { access_token } = checked(z.object({ access_token: token }), proof);
    if(privacyActions.has(action))return reply({data:await privacyData(action,await body(request),access_token)});
    if(ownerProfileActions.has(action))return reply({data:await ownerProfileData(action,await body(request),access_token)});
    if (securityActions.has(action)) {
      return reply({ data: await securityData(action, await body(request), access_token) });
    }
    if (deviceActions.has(action)) {
      return reply({ data: await deviceData(action, await body(request), access_token) });
    }
    if (identityActions.has(action)) {
      return reply({ data: await identityData(action, await body(request), access_token) });
    }
    if (action === "profile") {
      const profile = await gateway("/api/v1/owner/me", "GET", undefined, access_token);
      return reply({ data: checked(z.object({
        email: z.string().nullable().optional(),
        phone: z.string().nullable().optional(),
        display_name: z.string().nullable().optional(),
        email_verified: z.boolean().optional(),
        phone_verified: z.boolean().optional(),
      }), profile) });
    }
    const editing = action === "save-notifications";
    const input = editing ? z.strictObject({
      preferences: z.array(notificationPreference).max(12), quiet_hours: quietHours.nullable(),
    }).parse(await body(request)) : undefined;
    const result = await gateway("/api/v1/notifications/preferences", editing ? "PUT" : "GET", input, access_token);
    return reply({ data: checked(preferences, result) });
  }

  if (portfolioActions.has(action)) {
    return reply({ data: await scopedData(action, await body(request), accountCall,async()=>(await accountToken(sessionKey)).access_token) });
  }
  if (action === "switch" || action === "properties" || action === "property") {
    const input = z.strictObject({ workspaceId: id, after: id.optional(), propertyId: id.optional() }).parse(await body(request));
    const listed = action === "switch" ? await membership(input.workspaceId, accountCall) : undefined;
    const scope = checked(z.object({ workspace, access_token: token }), await accountCall(
      prefix + "/workspaces/" + input.workspaceId + "/switch", "POST",
    ));
    if (scope.workspace.id !== input.workspaceId) throw new GatewayError(502, "INVALID_GATEWAY_RESPONSE");
    if (listed) {
      if (listed.role !== scope.workspace.role || listed.kind !== scope.workspace.kind ||
          listed.membership_version !== scope.workspace.membership_version) {
        throw new GatewayError(403, "MEMBERSHIP_CHANGED");
      }
      return reply({ data: scope.workspace });
    }
    const path = prefix + "/workspaces/" + input.workspaceId + "/properties";
    if (action === "properties") {
      const query = input.after ? `?after=${input.after}` : "";
      const result = await gateway(path + query, "GET", undefined, scope.access_token);
      return reply({ data: checked(z.object({ items: z.array(property), next_cursor: id.nullable().optional() }), result) });
    }
    const result = await gateway(prefix + "/properties/" + id.parse(input.propertyId), "GET", undefined, scope.access_token);
    const record = checked(property, result);
    if (record.id !== input.propertyId) throw new GatewayError(502, "INVALID_GATEWAY_RESPONSE");
    return reply({ data: record });
  }
  throw new GatewayError(404, "NOT_FOUND");
}

export async function POST(request: NextRequest, { params }: { params: Promise<{ action: string }> }) {
  try {
    if (request.headers.get("origin") !== browserOrigin(request) ||
        request.headers.get("x-ownesto-request") !== "1" ||
        request.headers.get("sec-fetch-site") === "cross-site") {
      throw new GatewayError(403, "ORIGIN_DENIED");
    }
    return await dispatch(request, (await params).action);
  } catch (error) {
    if (error instanceof GatewayError) {
      const response = reply({ error: { code: error.code, requestId: error.requestId } }, error.status);
      if (error.retryAfter) response.headers.set("Retry-After", error.retryAfter);
      return response;
    }
    if (error instanceof z.ZodError) return reply({ error: { code: "INVALID_REQUEST" } }, 400);
    return reply({ error: { code: "REQUEST_UNAVAILABLE" } }, 503);
  }
}
