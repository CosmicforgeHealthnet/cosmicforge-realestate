import { z } from "zod";

export const email = z.email().max(254);
export const phone = z.string().regex(/^\+[1-9]\d{7,14}$/, "Enter a phone number with its country code.");
export const id = z.uuid();
export const otp = z.string().trim().regex(/^\d{6}$/, "Enter the 6-digit code.");
export const factorCode = z.string().trim().min(1, "Enter your security code.").max(100);
const proof = z.string().min(1).max(2048);
export const factor = z.enum(["TOTP", "RECOVERY_CODE", "SMS", "EMAIL"]);
export const step = z.enum(["EMAIL_VERIFICATION", "MFA_ENROLMENT", "COMPANY_IDENTITY", "SIGN_IN"]);
export const credentials = z.object({
  account_id: id,
  session_id: id,
  token_type: z.literal("Bearer"),
  access_token: proof,
  refresh_token: proof,
  access_token_expires_at: z.iso.datetime({ offset: true }),
  refresh_token_expires_at: z.iso.datetime({ offset: true }),
});
export const workspace = z.object({
  id, name: z.string().min(1), kind: z.enum(["INDIVIDUAL", "BUSINESS"]),
  role: z.enum(["OWNER", "REPRESENTATIVE", "STAFF"]), membership_version: z.number().int().positive(),
});
export const origin = z.enum(["OWNER", "BUSINESS"]);
export const workspaceSource = z.object({
  origin, organisation_id: id.optional(), workspace_id: id.optional(),
  name: z.string().min(1), role: workspace.shape.role, verified: z.boolean(),
});
export const challenge = z.object({
  challenge_id: id, channel: z.enum(["EMAIL", "SMS"]), destination_hint: z.string().optional(),
  expires_at: z.iso.datetime({ offset: true }), resend_after_seconds: z.number().nonnegative().optional(),
});
export const affiliation = z.object({
  status: z.literal("MFA_REQUIRED"), mfa_token: proof, methods: z.array(factor).min(1),
});
export const setup = z.object({
  status: z.literal("SETUP_REQUIRED"), setup_token: proof.optional(), required: z.array(step).min(1),
});
export const signInResult = z.discriminatedUnion("status", [
  z.object({ status: z.literal("AUTHENTICATED") }),
  z.object({ status: z.literal("SIGN_IN_REQUIRED") }),
  affiliation, setup,
]);
export const companyFactor = z.discriminatedUnion("status", [
  affiliation,
  z.object({ status: z.literal("CONSENT_REQUIRED") }),
]);
export const registration = z.strictObject({
  email, phone, display_name: z.string().trim().min(1, "Enter your display name.").max(120),
});
export const login = z.strictObject({
  identifier: z.string().trim().max(254).refine(
    (value) => email.safeParse(value).success || phone.safeParse(value).success,
    "Enter an email address or an international phone number.",
  ),
});
export const notificationPreference = z.object({
  category: z.enum(["ACCOUNT", "TRANSACTIONAL", "ACTIVITY"]),
  channel: z.enum(["PUSH", "EMAIL", "SMS"]),
  enabled: z.boolean(),
});
const time = z.string().regex(/^([01]\d|2[0-3]):[0-5]\d$/);
export const quietHours = z.object({ start: time, end: time, timezone: z.string().trim().min(1).max(80) }).refine(v=>v.start!==v.end&&v.timezone!=="Local");
export const preferences = z.object({
  preferences: z.array(notificationPreference).length(9).refine(rows=>new Set(rows.map(v=>v.category+"/"+v.channel)).size===9),
  quiet_hours: quietHours.nullable(),
  always_on_categories: z.array(z.literal("SECURITY")).min(1),
});
export const property = z.object({
  id, state: z.string().min(1), version: z.number().int().positive(),
});
export type Credentials = z.infer<typeof credentials>;
export type Workspace = z.infer<typeof workspace>;
export type WorkspaceSource = z.infer<typeof workspaceSource>;
export type Challenge = z.infer<typeof challenge>;
export type Factor = z.infer<typeof factor>;
export type Setup = z.infer<typeof setup>;
export type SignInResult = z.infer<typeof signInResult>;
export type Preferences = z.infer<typeof preferences>;
export type Property = z.infer<typeof property>;
