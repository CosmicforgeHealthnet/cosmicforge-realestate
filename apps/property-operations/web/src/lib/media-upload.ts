import { z } from "zod";
import { ApiProblem } from "./browser-api";

export const signedUpload = z.object({
  method: z.literal("PUT"),
  url: z.url(),
  headers: z.record(z.string(), z.string()).optional(),
});

export async function inspectEvidence(file: File) {
  if (!["application/pdf", "image/jpeg", "image/png"].includes(file.type) ||
      file.size < 1 || file.size > 15 * 1024 * 1024) {
    throw new ApiProblem(400, "RECOVERY_FILE_INVALID");
  }
  const bytes = await file.arrayBuffer();
  const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", bytes));
  return {
    bytes, filename: file.name, size_bytes: file.size, mime_type: file.type,
    checksum_sha256: [...digest].map((byte) => byte.toString(16).padStart(2, "0")).join(""),
  };
}

export async function sendEvidence(target: z.infer<typeof signedUpload>, bytes: ArrayBuffer, signal: AbortSignal) {
  const url = new URL(target.url);
  const localHosts = ["127.0.0.1", "localhost", "[::1]"];
  const local = localHosts.includes(url.hostname) && localHosts.includes(window.location.hostname);
  if (url.username || url.password || url.hash || (url.protocol !== "https:" && !(local && url.protocol === "http:"))) {
    throw new ApiProblem(502, "INVALID_GATEWAY_RESPONSE");
  }
  const headers = new Headers(target.headers);
  headers.delete("Content-Length");
  const response = await fetch(url, {
    method: "PUT", headers, body: bytes, credentials: "omit", redirect: "error", referrerPolicy: "no-referrer", signal,
  });
  if (!response.ok) throw new ApiProblem(503, "UPLOAD_UNAVAILABLE");
}
