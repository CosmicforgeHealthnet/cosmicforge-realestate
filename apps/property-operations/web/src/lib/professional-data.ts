import {adviceActions,adviceData} from "./property-advice";
import {calendarActions,calendarData} from "./practice-calendar";
import {qualityActions,qualityData} from "./professional-quality";
import {handOver} from "./handover";
import {documentActions,roomData} from "./room-data";
import {deliveredActions,deliveredData} from "./delivered-reports";
import {billingActions,billingData} from "./professional-billing";
import {deskActions,deskData} from "./mandate-register";
import {mandateActions,mandateData} from "./mandate-data";
import {reviewActions,reviewData} from "./proposal-data";
import { z } from "zod";
import { id, type Workspace } from "./contracts";
import { checked, gateway, GatewayError, prefix } from "./gateway";
import { professionalOffering, professionalRequest, professionalRequestDraft } from "./professional-contracts";

export const professionalActions = new Set([
  ...adviceActions,...calendarActions,...qualityActions,"mandate-handover",...documentActions,...deliveredActions,...billingActions,...deskActions,...mandateActions, ...reviewActions, "professional-directory", "professional-offering", "professional-requests", "professional-request",
]);

export async function professionalData(
  action: string, value: unknown, scoped: { workspace: Workspace; access_token: string },
) {
  if(adviceActions.has(action))return adviceData(action,value,scoped.workspace,scoped.access_token);
  const personal = scoped.workspace.kind === "INDIVIDUAL";
  const path = prefix + `/${personal ? "personal" : "business"}/professional-services`;
  if(calendarActions.has(action))return calendarData(action,value,path,scoped.access_token);
  if(qualityActions.has(action))return qualityData(action,value,path,scoped.access_token);
  if(action==="mandate-handover")return handOver(value,path,scoped.access_token);
  if(documentActions.has(action))return roomData(action,value,path,scoped.access_token);
  if(deliveredActions.has(action))return deliveredData(action,value,path,scoped.access_token);
  if(billingActions.has(action))return billingData(action,value,path,scoped.access_token);
  if(deskActions.has(action))return deskData(action,value,path,scoped.access_token);
  if(mandateActions.has(action))return mandateData(action,value,path,scoped.access_token);
  if(reviewActions.has(action))return reviewData(action,value,path,scoped.access_token);
  if (action === "professional-offering") {
    const input = z.object({ offeringId: id }).parse(value);
    const card = checked(professionalOffering, await gateway(path + `/offerings/${input.offeringId}`, "GET", undefined, scoped.access_token));
    if (card.id !== input.offeringId) throw new GatewayError(502, "INVALID_GATEWAY_RESPONSE");
    return card;
  }
  if (action === "professional-request") {
    const input = z.object({ draft: professionalRequestDraft, intent: z.uuidv7() }).parse(value);
    const receipt = await gateway(path + "/requests", "POST", {
      ...input.draft,
      origin_type: "PROPERTY_ENQUIRY",
      origin_id: input.intent,
      party_role: "OWNER",
      currency: "NGN",
      confidential: true,
    }, scoped.access_token, { idempotencyKey: input.intent });
    return checked(professionalRequest, receipt);
  }
  const input = z.object({
    jurisdiction: z.string().regex(/^[A-Z]{2}(-[A-Z0-9]{1,3})?$/).optional(), cursor: z.string().max(512).optional(),
  }).parse(value);
  const filters = new URLSearchParams({ limit: "20" });
  if (input.cursor) filters.set("cursor", input.cursor);
  if (action === "professional-directory") {
    if (input.jurisdiction) filters.set("jurisdiction", input.jurisdiction);
    return checked(z.object({
      items: z.array(professionalOffering), next_cursor: z.string().nullable(),
    }), await gateway(path + "/offerings?" + filters, "GET", undefined, scoped.access_token));
  }
  return checked(z.object({
    items: z.array(professionalRequest), next_cursor: z.string().nullable(),
  }), await gateway(path + "/requests?" + filters, "GET", undefined, scoped.access_token));
}
