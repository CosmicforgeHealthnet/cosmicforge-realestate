import { availability, availabilityChange, publications, prices, scenario, estimate } from "./listing-market";
import {registerData} from "./registered-records";
import {inventoryData} from "./stock";
import { supplyData, supplyActions } from "./supply-data";
import { projectData, projectActions } from "./project-data";
import { passportData, passportActions } from "./passport-data";
import { customerData,customerActions } from "./customer-data";
import {rightsActions,rightsData} from "./rights-data";
import {disputeActions,disputeData} from "./dispute-data";
import {oversightActions,managerOversight} from "./manager-oversight";
import {agreementManagerActions,managerAgreementData} from "./manager-agreements";
import {directoryActions,directoryData} from "./manager-directory";
import {managementActions,managementData} from "./management-data";
import {transferActions,transferData} from "./transfer-data";
import {offerActions,offers} from "./company-offers";
import {caseActions,companyCase} from "./company-work";
import {saleActions,saleData} from "./sale-data";
import { claimData,claimActions } from "./claim-data";
import { agreementActions, agreementData } from "./agreement-data";
import { rentalActions, rentalData } from "./rental-data";
import { visitActions, visitData } from "./visit-data";
import { slotActions, slotData } from "./viewing-data";
import { inquiryActions, inquiryData } from "./inquiry-data";
import { photoActions, photoData } from "./photo-data";
import { propertyActions, propertyData } from "./property-data";
import { governance, governanceActions } from "./governance";
import { staffActions, staffData } from "./staff-data";
import { ownershipActions, ownershipData } from "./ownership-data";
import { z } from "zod";
import { id, property, workspace } from "./contracts";
import { basePrice, listingEdit, listingDetail, listingDraft, listingPreview, pricingSchedule } from "./listing-contracts";
import { reportActions, reportData } from "./report-data";
import { operationsActions, operationsData } from "./operations-data";
import { professionalActions, professionalData } from "./professional-data";
import { chargeActions,chargeData } from "./service-charge-data";
import { utilityActions,utilityData } from "./utility-data";
import { tenancyActions, tenancyData } from "./tenancy-data";
import { checked, gateway, GatewayError, prefix } from "./gateway";
import {
  businessDashboard, dashboardPrefs, listing, listingStatus, personalDashboard, personalProperty, propertyDetail, propertyDraft, propertyStatus,
} from "./portfolio-contracts";

const scoped = z.object({ workspace, access_token: z.string().min(1) });
const businessProperty = z.object({ id, name: z.string(), kind: z.literal("PROPERTY") });
const loginProof = z.object({ access_token: z.string().min(1), organisation_id: id.optional() });
const companySource = z.object({ organisation_id: id, workspace_id: id.optional() });
const cursor = z.string().max(512).optional();
const handlers = [
  ...offerActions,...caseActions,...rightsActions,...disputeActions,...directoryActions,...agreementManagerActions,...oversightActions,...managementActions,...transferActions,...saleActions,...supplyActions,...projectActions,...passportActions,...customerActions,...governanceActions, ...claimActions, "property-register", ...agreementActions, ...rentalActions, ...visitActions, ...slotActions, ...inquiryActions, ...photoActions, ...propertyActions, ...staffActions, ...ownershipActions, ...chargeActions,...utilityActions,...tenancyActions, ...professionalActions, ...operationsActions, ...reportActions,
  "registered-records", "company-stock", "dashboard-layout", "owner-dashboard", "owner-properties", "owner-property", "owner-create-property", "owner-listings",
  "business-dashboard", "owner-listing", "owner-create-listing", "owner-edit-listing",
  "listing-pricing", "listing-set-price", "listing-preview", "listing-transition",
  "listing-availability", "listing-window", "listing-confirm", "listing-cost", "listing-prices", "listing-versions", "listing-copy",
] as string[];
export const portfolioActions = new Set(handlers);
// One action must resolve to one module, regardless of dispatch order.
if (portfolioActions.size !== handlers.length) {
  throw new Error("Duplicate workspace action " + handlers.find((name, i) => handlers.indexOf(name) !== i));
}
type CallAccount = (path: string, method: string, data?: unknown, key?:string) => Promise<unknown>;

export async function scopedData(action: string, payload: unknown, accountCall: CallAccount, token:()=>Promise<string>) {
  const request = z.object({ workspaceId: id }).parse(payload);
  const scope = checked(scoped, await accountCall(prefix + `/workspaces/${request.workspaceId}/switch`, "POST"));
  if (scope.workspace.id !== request.workspaceId) throw new GatewayError(502, "INVALID_GATEWAY_RESPONSE");
  if(action==="registered-records")return registerData(payload,scope);
  if(action==="company-stock")return inventoryData(payload,scope);
  if(offerActions.has(action))return offers(action,payload,scope,accountCall);
  if(caseActions.has(action))return companyCase(action,payload,scope,accountCall);
  if(saleActions.has(action)){
    if(scope.workspace.kind!=="INDIVIDUAL"||scope.workspace.role!=="OWNER")throw new GatewayError(403,"PERMISSION_DENIED");
    return saleData(action,payload,scope.access_token,async()=>checked(loginProof,await accountCall(prefix+"/auth/origin-access","POST",{origin:"OWNER"})).access_token);
  }
  if(supplyActions.has(action))return supplyData(action,payload,scope,accountCall);
  if(projectActions.has(action))return projectData(action,payload,scope,accountCall);
  if(passportActions.has(action))return passportData(action,payload,scope,accountCall);
  if(customerActions.has(action))return customerData(action,payload,scope,accountCall);
  if(claimActions.has(action))return claimData(action,payload,scope.workspace,accountCall,token);
  if (action === "property-register") {
    const { propertyId } = z.strictObject({ workspaceId: id, propertyId: id }).parse(payload);
    if (scope.workspace.kind !== "INDIVIDUAL" || scope.workspace.role !== "OWNER") throw new GatewayError(403, "PERMISSION_DENIED");
    const result = checked(property, await gateway(prefix + `/workspaces/${scope.workspace.id}/properties/import-origin`,
      "POST", { origin: "OWNER", source_property_id: propertyId }, scope.access_token));
    if (result.state !== "VERIFIED") throw new GatewayError(409, "VERIFICATION_REQUIRED");
    // Only the canonical reference returned by the service may be used for a scoped read.
    const source = checked(propertyDetail, await gateway(prefix + `/personal/properties/${result.id}`, "GET", undefined, scope.access_token));
    if (source.id !== propertyId) throw new GatewayError(502, "INVALID_GATEWAY_RESPONSE");
    return { ...result, title: source.title };
  }
  if (governanceActions.has(action)) return governance(action, payload, scope, accountCall);
  if (staffActions.has(action)) {
    if (scope.workspace.kind !== "BUSINESS" || scope.workspace.role !== "REPRESENTATIVE") {
      throw new GatewayError(403, "PERMISSION_DENIED");
    }
    return staffData(action, payload, request.workspaceId, accountCall);
  }
  if (professionalActions.has(action)) return professionalData(action, payload, scope);
  if (action === "business-dashboard") {
    if (scope.workspace.kind !== "BUSINESS") throw new GatewayError(403, "PERMISSION_DENIED");
    const filters = z.strictObject({
      workspaceId: id, propertyId: id, from: z.iso.date(), to: z.iso.date(),
    }).refine((value) => value.from <= value.to).parse(payload);
    const mapped = checked(businessProperty, await gateway(
      prefix + `/business/properties/${filters.propertyId}`, "GET", undefined, scope.access_token,
    ));
    const sources = checked(z.object({
      items: z.array(z.object({
        origin: z.enum(["OWNER", "BUSINESS"]),
        organisation_id: id.optional(), workspace_id: id.optional(), verified: z.boolean(),
      })),
    }), await accountCall(prefix + "/workspaces/origins", "GET"));
    const company = sources.items.find((item) =>
      item.origin === "BUSINESS" && item.workspace_id === scope.workspace.id && item.verified);
    if (!company) throw new GatewayError(403, "PERMISSION_DENIED");
    const source = checked(companySource, company);
    const grant = checked(loginProof, await accountCall(prefix + "/auth/origin-access", "POST", {
      origin: "BUSINESS", organisation_id: source.organisation_id,
    }));
    if (grant.organisation_id !== source.organisation_id) throw new GatewayError(403, "PERMISSION_DENIED");
    const query = new URLSearchParams({ property_id: mapped.id, date_from: filters.from, date_to: filters.to });
    const data = checked(businessDashboard, await gateway(
      `/api/v1/business/dashboards?${query}`, "GET", undefined, grant.access_token,
    ));
    if (data.property_id !== mapped.id || data.date_from !== filters.from || data.date_to !== filters.to) throw new GatewayError(502, "INVALID_GATEWAY_RESPONSE");
    return { ...data, property_id: filters.propertyId, property_name: mapped.name };
  }

  if (scope.workspace.kind !== "INDIVIDUAL") throw new GatewayError(403, "PERMISSION_DENIED");
  const { access_token } = checked(loginProof, await accountCall(prefix + "/auth/origin-access", "POST", { origin: "OWNER" }));
  const owner = "/api/v1/owner";
  if(rightsActions.has(action)){
    if(scope.workspace.role!=="OWNER")throw new GatewayError(403,"PERMISSION_DENIED");
    return rightsData(action,payload,access_token);
  }
  if(disputeActions.has(action)){
    if(scope.workspace.role!=="OWNER")throw new GatewayError(403,"PERMISSION_DENIED");
    return disputeData(action,payload,access_token);
  }
  if(directoryActions.has(action)||agreementManagerActions.has(action)||oversightActions.has(action)){
    if(scope.workspace.role!=="OWNER")throw new GatewayError(403,"PERMISSION_DENIED");
    if(oversightActions.has(action))return managerOversight(action,payload,access_token);
    if(agreementManagerActions.has(action))return managerAgreementData(action,payload,access_token);
    return directoryData(action,payload,access_token);
  }
  if(managementActions.has(action)){
    if(scope.workspace.role!=="OWNER")throw new GatewayError(403,"PERMISSION_DENIED");
    return managementData(action,payload,access_token);
  }
  if(transferActions.has(action)){
    if(scope.workspace.role!=="OWNER")throw new GatewayError(403,"PERMISSION_DENIED");
    return transferData(action,payload,access_token);
  }
  if (agreementActions.has(action)) return agreementData(action, payload, access_token);
  if (rentalActions.has(action)) return rentalData(action, payload, access_token);
  if (visitActions.has(action)) return visitData(action, payload, access_token);
  if (slotActions.has(action)) return slotData(action, payload, access_token);
  if (inquiryActions.has(action)) return inquiryData(action, payload, access_token);
  if (photoActions.has(action)) return photoData(action, payload, access_token);
  if (propertyActions.has(action)) return propertyData(action, payload, access_token);
  if (ownershipActions.has(action)) return ownershipData(action, payload, access_token);
  if (reportActions.has(action)) return reportData(action, payload, access_token);
  if (operationsActions.has(action)) return operationsData(action, payload, access_token);
  if (chargeActions.has(action)) return chargeData(action,payload,access_token);
  if (utilityActions.has(action)) return utilityData(action,payload,access_token);
  if (tenancyActions.has(action)) return tenancyData(action, payload, access_token);
  if (action === "dashboard-layout") {
    const { intent, preferences } = z.strictObject({
      workspaceId: id, intent: id, preferences: dashboardPrefs,
    }).parse(payload);
    if (new Set(preferences.widgets).size !== preferences.widgets.length) throw new GatewayError(400, "INVALID_LAYOUT");
    return checked(dashboardPrefs, await gateway(owner + "/dashboard/preferences", "PUT", preferences, access_token,
      { idempotencyKey: intent }));
  }
  if (action === "owner-dashboard") {
    return checked(personalDashboard, await gateway(owner + "/dashboard", "GET", undefined, access_token));
  }
  if (action === "owner-create-property") {
    const input = z.strictObject({ workspaceId: id, intent: id, property: propertyDraft }).parse(payload);
    return checked(propertyDetail, await gateway(owner + "/properties", "POST", input.property, access_token, {
      idempotencyKey: input.intent,
    }));
  }
  if (action === "owner-property") {
    const input = z.strictObject({ workspaceId: id, propertyId: id }).parse(payload);
    const record = checked(propertyDetail, await gateway(owner + `/properties/${input.propertyId}`, "GET", undefined, access_token));
    if (record.id !== input.propertyId) throw new GatewayError(502, "INVALID_GATEWAY_RESPONSE");
    return record;
  }
  if (action === "owner-create-listing") {
    const input = z.strictObject({ workspaceId: id, intent: id, draft: listingDraft }).parse(payload);
    return checked(listingDetail, await gateway(owner + "/listings", "POST", input.draft, access_token, {
      idempotencyKey: input.intent,
    }));
  }
  if (action === "owner-listing" || action === "owner-edit-listing" || action.startsWith("listing-")) {
    const input = z.object({ listingId: id }).parse(payload);
    const path = owner + `/listings/${input.listingId}`;
    if (action === "listing-availability") return checked(availability, await gateway(path + "/availability", "GET", undefined, access_token));
    if (action === "listing-window") {
      const { version, change } = z.object({ version: z.number().int().positive(), change: availabilityChange }).parse(payload);
      return checked(availability, await gateway(path + "/availability", "PUT", change, access_token, { version }));
    }
    if (action === "listing-confirm" || action === "listing-copy") {
      const { intent } = z.object({ intent: id }).parse(payload);
      const copy = action === "listing-copy";
      const result = checked(listingDetail.extend({ copy_of_listing_id: id.nullish() }),
        await gateway(path + (copy ? "/copy" : "/confirm-availability"), "POST", {}, access_token, { idempotencyKey: intent }));
      if (copy ? result.status !== "DRAFT" || result.copy_of_listing_id !== input.listingId || result.id === input.listingId :
        result.id !== input.listingId) throw new GatewayError(502, "INVALID_GATEWAY_RESPONSE");
      return result;
    }
    if (action === "listing-cost") {
      const options = z.object({ scenario }).parse(payload);
      const result = checked(estimate, await gateway(path + "/cost-preview", "POST", options.scenario, access_token));
      if (result.listing_id !== input.listingId) throw new GatewayError(502, "INVALID_GATEWAY_RESPONSE");
      return result;
    }
    if (action === "listing-versions") return checked(publications, {items:await gateway(path + "/versions", "GET", undefined, access_token)});
    if (action === "listing-prices") return checked(prices, {items:await gateway(path + "/price-history", "GET", undefined, access_token)});
    if (action === "listing-pricing") {
      return checked(pricingSchedule, await gateway(path + "/pricing", "GET", undefined, access_token));
    }
    if (action === "listing-set-price") {
      const price = z.object({ version: z.number().int().nonnegative(), price: basePrice }).parse(payload);
      return checked(pricingSchedule, await gateway(path + "/pricing", "PUT", price.price, access_token, { version: price.version }));
    }
    if (action === "listing-preview") {
      return checked(listingPreview, await gateway(path + "/preview", "POST", {}, access_token));
    }
    if (action === "listing-transition") {
      const change = z.object({ intent: id, transition: z.enum(["publish", "pause", "withdraw", "archive"]) }).parse(payload);
      return checked(listingDetail, await gateway(path + "/" + change.transition, "POST", {}, access_token, { idempotencyKey: change.intent }));
    }
    if (action === "owner-edit-listing") {
      const edit = z.object({ version: z.number().int().positive(), draft: listingEdit }).parse(payload);
      return checked(listingDetail, await gateway(path, "PATCH", edit.draft, access_token, { version: edit.version }));
    }
    return checked(listingDetail, await gateway(path, "GET", undefined, access_token));
  }
  if (action === "owner-properties" || action === "owner-listings") {
    const properties = action === "owner-properties";
    const input = z.strictObject({
      workspaceId: id, status: z.string().optional(), cursor,
    }).parse(payload);
    const query = new URLSearchParams({ limit: "20" });
    if (input.status) query.set("status", (properties ? propertyStatus : listingStatus).parse(input.status));
    if (input.cursor) query.set("cursor", input.cursor);
    const path = owner + (properties ? "/properties" : "/listings") + `?${query}`;
    const envelope = await gateway(path, "GET", undefined, access_token, { paginated: true });
    const result = checked(z.object({
      data: z.array(z.unknown()), page: z.object({ next_cursor: z.string().nullable(), has_more: z.boolean() }),
    }), envelope);
    return {
      items: properties ? checked(z.array(personalProperty), result.data) : checked(z.array(listing), result.data),
      next_cursor: result.page.has_more ? result.page.next_cursor : null,
    };
  }
  throw new GatewayError(404, "NOT_FOUND");
}
