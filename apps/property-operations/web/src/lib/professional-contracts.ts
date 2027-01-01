import { z } from "zod";
import { id } from "./contracts";

const jurisdiction = z.string().regex(/^[A-Z]{2}(-[A-Z0-9]{1,3})?$/);
export const professionalOffering = z.object({
  id, provider_name: z.string(), verified_firm: z.boolean(), service: z.string(), title: z.string(),
  description: z.string(), jurisdictions: z.array(jurisdiction), consultation_modes: z.array(z.string()),
  practitioners:z.array(z.object({account_id:id,name:z.string(),profession:z.string(),issuing_body:z.string(),region:z.string(),valid_until:z.iso.datetime({offset:true})})).nullish().transform(items=>items??[]),
  accepting: z.boolean(), turnaround_days: z.number().int().nullable(), notice: z.string(),
});
export const professionalRequestDraft = z.strictObject({
  offering_id: id, service: z.string().regex(/^[A-Z][A-Z0-9_]{1,59}$/), jurisdiction,
  property_ref: id, requester_name: z.string().trim().min(2).max(150),
  purpose: z.string().trim().min(5).max(300), scope: z.string().trim().min(10).max(5000),
});
export const professionalRequest = z.object({
  id, state: z.string(), purpose: z.string(), scope: z.string(),
  service: z.string(), jurisdiction, currency: z.string(),
});
export type ProfessionalOffering = z.infer<typeof professionalOffering>;
export type ProfessionalRequest = z.infer<typeof professionalRequest>;
