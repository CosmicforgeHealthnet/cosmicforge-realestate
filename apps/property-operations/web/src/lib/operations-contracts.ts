import { z } from "zod";
import { id } from "./contracts";

export const maintenanceStatuses = z.enum([
  "OPEN", "TRIAGED", "QUOTING", "APPROVAL_PENDING", "APPROVED", "ASSIGNED", "IN_PROGRESS",
  "COMPLETION_REVIEW", "COMPLETED", "REWORK", "CANCELLED", "DISPUTED",
]);
export const stayStatuses = z.enum([
  "HOLD", "PENDING_APPROVAL", "PENDING_PAYMENT", "CONFIRMED", "CHECKED_IN", "CHECKED_OUT",
  "COMPLETED", "CANCELLED", "NO_SHOW", "DISPUTED",
]);
export const maintenancePriorities = z.enum(["LOW", "NORMAL", "HIGH", "EMERGENCY"]);
export const maintenanceInput = z.strictObject({
  property_id: id, title: z.string().trim().min(1).max(120), description: z.string().trim().min(1).max(4000),
  category: z.string().regex(/^[A-Z][A-Z0-9_]{1,39}$/), priority: maintenancePriorities,
});
const record = z.object({ id, property_id: id, status: z.string() });
export const maintenanceRecord = record.extend({
  title: z.string(), description: z.string(), priority: z.string(), category: z.string(),
  responsibility: z.string(), created_at: z.iso.datetime({ offset: true }),
});
export const stayRecord = record.extend({
  listing_id: id, check_in: z.iso.date(), check_out: z.iso.date(), guests: z.number().int().nonnegative(),
  checked_in_at: z.iso.datetime({ offset: true }).nullish(), checked_out_at: z.iso.datetime({ offset: true }).nullish(),
});
export type MaintenanceRecord = z.infer<typeof maintenanceRecord>;
export type StayRecord = z.infer<typeof stayRecord>;
