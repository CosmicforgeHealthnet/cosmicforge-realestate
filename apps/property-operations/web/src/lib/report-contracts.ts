import { z } from "zod";
import { id } from "./contracts";

export const reportTypes = z.enum(["PORTFOLIO", "FINANCIAL", "OCCUPANCY", "SHORTLET", "MAINTENANCE"]);
export const reportPeriod = z.object({ from: z.iso.date(), to: z.iso.date() })
  .refine((value) => value.from <= value.to);
const money = z.record(z.string().regex(/^[A-Z]{3}$/), z.number().int());
const count = z.number().int().nonnegative();
export const portfolioReport = z.object({
  from: z.iso.date(), to: z.iso.date(), properties: count, rentable_units: count, occupied_units: count,
  occupancy_bps: count, rent_due: money, rent_collected: money, arrears: money, deposits_held: money,
  maintenance_spend: money, professional_fees: money, net_income: money, sources: z.string(),
});
export const report = z.object({
  id, report_type: z.union([reportTypes,z.literal("PRIVACY_EXPORT")]), from: z.iso.date().nullish(), to: z.iso.date().nullish(),
  status: z.string(), created_at: z.iso.datetime({ offset: true }),
  failure_reason: z.string().nullish(),
});
export const reportDetail = report.extend({
  download_url: z.url().nullish(), download_expires_at: z.iso.datetime({ offset: true }).nullish(),
});
export type ReportPeriod = z.infer<typeof reportPeriod>;
export type PortfolioReport = z.infer<typeof portfolioReport>;
export type Report = z.infer<typeof report>;
export type ReportDetail = z.infer<typeof reportDetail>;
