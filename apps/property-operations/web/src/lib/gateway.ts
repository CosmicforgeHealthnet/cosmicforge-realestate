import type { z } from "zod";

export const prefix = "/api/v1/property-operations";

export class GatewayError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    readonly requestId?: string,
    readonly retryAfter?: string,
  ) { super(code); }
}

export function checked<T>(schema: z.ZodType<T>, value: unknown): T {
  const validated = schema.safeParse(value);
  if (!validated.success) throw new GatewayError(502, "INVALID_GATEWAY_RESPONSE");
  return validated.data;
}

export async function gateway(
  path: string, method: string, body?: unknown, bearer?: string,
  options: { canonicalProperty?: string; idempotencyKey?: string; paginated?: boolean; version?: number } = {},
): Promise<unknown> {
  const configuration = process.env.PO_GATEWAY_URL;
  let url: URL;
  try {
    url = new URL(configuration ?? "");
  } catch {
    throw new GatewayError(503, "GATEWAY_NOT_CONFIGURED");
  }
  const loopback = ["127.0.0.1", "localhost", "[::1]"].includes(url.hostname);
  if (url.pathname !== "/" || url.hash || url.search || url.username || url.password ||
      (url.protocol !== "https:" && !(loopback && url.protocol === "http:"))) {
    throw new GatewayError(503, "GATEWAY_NOT_CONFIGURED");
  }
  let response: Response;
  try {
    response = await fetch(url.origin + path, {
      method,
      cache: "no-store",
      redirect: "error",
      signal: AbortSignal.timeout(15_000),
      headers: {
        Accept: "application/json",
        ...(options.version !== undefined ? { "If-Match": `"${options.version}"` } : {}),
        ...(options.idempotencyKey ? { "Idempotency-Key": options.idempotencyKey } : {}),
        ...(body !== undefined ? { "Content-Type": "application/json" } : {}),
        ...(bearer ? { Authorization: `Bearer ${bearer}` } : {}),
      },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch {
    throw new GatewayError(503, "GATEWAY_UNAVAILABLE");
  }
  if (response.status === 204) return null;
  const envelope = await response.json().catch(() => null);
  if (!response.ok) {
    const code = envelope?.error?.code;
    const requestId = envelope?.request_id ?? envelope?.error?.request_id ?? response.headers.get("x-request-id");
    const retryAfter = response.headers.get("retry-after");
    throw new GatewayError(
      response.status,
      typeof code === "string" && /^[A-Z0-9_]{1,70}$/.test(code) ? code : "GATEWAY_ERROR",
      typeof requestId === "string" && /^[A-Za-z0-9:_-]{1,100}$/.test(requestId) ? requestId : undefined,
      retryAfter && /^\d{1,8}$/.test(retryAfter) ? retryAfter : undefined,
    );
  }
  if (options.canonicalProperty && response.headers.get("x-canonical-property-id") !== options.canonicalProperty) {
    throw new GatewayError(502, "INVALID_GATEWAY_RESPONSE");
  }
  if (!envelope || !Object.hasOwn(envelope, "data")) throw new GatewayError(502, "INVALID_GATEWAY_RESPONSE");
  return options.paginated ? envelope : envelope.data;
}
