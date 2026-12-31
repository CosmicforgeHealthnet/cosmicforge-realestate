import { z } from "zod";
import { id } from "./contracts";
import { checked, gateway, GatewayError } from "./gateway";
import { portfolioReport, report, reportDetail, reportPeriod, reportTypes } from "./report-contracts";

export const reportActions = new Set(["owner-report-portfolio", "owner-reports", "owner-report", "owner-export-report"]);

export async function reportData(action: string, value: unknown, bearer: string) {
  const path = "/api/v1/owner/reports";
  if (action === "owner-report-portfolio") {
    const period = reportPeriod.parse(value);
    const filters = new URLSearchParams(period);
    return checked(portfolioReport, await gateway(path + "/portfolio?" + filters, "GET", undefined, bearer));
  }
  if (action === "owner-export-report") {
    const input = z.object({ period: reportPeriod, type: reportTypes, intent: id }).parse(value);
    return checked(report.refine(v=>v.report_type===input.type), await gateway(path + "/export", "POST", {
      report_type: input.type, ...input.period,
    }, bearer, { idempotencyKey: input.intent }));
  }
  if (action === "owner-report") {
    const input = z.object({ reportId: id }).parse(value);
    const record = checked(reportDetail, await gateway(path + "/" + input.reportId, "GET", undefined, bearer));
    if (record.id !== input.reportId) throw new GatewayError(502, "INVALID_GATEWAY_RESPONSE");
    if (record.download_url) {
      const url = new URL(record.download_url);
      const local = ["127.0.0.1", "localhost", "[::1]"].includes(url.hostname) &&
        ["127.0.0.1", "localhost", "[::1]"].includes(new URL(process.env.PO_GATEWAY_URL!).hostname);
      if (url.username || url.password || (url.protocol !== "https:" && !(local && url.protocol === "http:"))) {
        throw new GatewayError(502, "INVALID_GATEWAY_RESPONSE");
      }
    }
    return record;
  }
  const input = z.object({ cursor: z.string().max(512).optional() }).parse(value);
  const filters = new URLSearchParams({ limit: "20" });
  if (input.cursor) filters.set("cursor", input.cursor);
  const envelope = checked(z.object({
    data: z.array(report), page: z.object({ has_more: z.boolean(), next_cursor: z.string().nullable() }),
  }), await gateway(path + "?" + filters, "GET", undefined, bearer, { paginated: true }));
  return { items: envelope.data, cursor: envelope.page.has_more ? envelope.page.next_cursor : null };
}
