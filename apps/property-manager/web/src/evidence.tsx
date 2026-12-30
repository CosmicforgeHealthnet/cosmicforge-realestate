import { useState, useRef } from "react";
import { call, label, Problem, message } from "./api";
import type { Result } from "./models";
import { z } from "zod";
const init = z.object({
  id: z.uuid(),
  url: z.url(),
  headers: z.record(z.string(), z.string()),
});
const scan = z.object({
  media_id: z.uuid(),
  status: z.string(),
  scan_status: z.string(),
});
async function media(ref: string, args: unknown) {
  const r = await fetch("/session/" + ref, {
    method: "POST",
    headers: { "X-Ownesto": "manager", "Content-Type": "application/json" },
    body: JSON.stringify(args),
  });
  const payload = await r.json();
  if (!r.ok) {
    if (r.status === 401) window.dispatchEvent(new Event("expired"));
    throw new Problem(r.status, payload.error?.code);
  }
  return payload.data;
}
const kinds: Record<string, string[]> = {
  IDENTITY: ["ID_DOCUMENT_FRONT", "ID_DOCUMENT_BACK", "PHOTO_WITH_DOCUMENT"],
  BUSINESS: ["INCORPORATION_CERTIFICATE"],
  PROFESSIONAL_CREDENTIAL: ["PROFESSIONAL_CERTIFICATE"],
  INSURANCE_COVER: ["INSURANCE_POLICY"],
};
type Props =
  | { record: Result<"P264">; task?: never; incident?: never; done?: never }
  | { task: string; incident?: never; record?: never; done: () => void }
  | { incident: string; task?: never; record?: never; done: () => void };
export function Evidence({ record, task, incident, done }: Props) {
  const ref = useRef<HTMLInputElement>(null);
  const [busy, wait] = useState(false),
    [status, tell] = useState(""),
    [error, fail] = useState("");
  const [key, pick] = useState(() => crypto.randomUUID());
  const known = useRef<{ media: string; finished: boolean } | null>(null);
  const options = record
    ? kinds[record.verification_type] || []
    : ["WORK_EVIDENCE"];
  function reset() {
    known.current = null;
    pick(crypto.randomUUID());
    tell("");
    fail("");
  }
  if (!options.length) return null;
  return (
    <form
      onSubmit={async (e) => {
        e.preventDefault();
        if (busy) return;
        const file = ref.current?.files?.[0];
        if (
          !file ||
          file.size < 1 ||
          file.size > 15 * 1024 * 1024 ||
          !["image/jpeg", "image/png", "application/pdf"].includes(file.type)
        ) {
          fail("Select a PDF, PNG or JPEG up to 15 MB.");
          return;
        }
        const values = new FormData(e.currentTarget);
        const kind = record ? String(values.get("kind")) : "WORK_EVIDENCE";
        const captured = String(values.get("captured"));
        if (
          task &&
          (!Number.isFinite(Date.parse(captured)) ||
            Date.parse(captured) > Date.now())
        ) {
          fail("Enter the actual capture date and time.");
          return;
        }
        wait(true);
        fail("");
        try {
          if (!known.current) {
            tell("Preparing your document…");
            const sum = await crypto.subtle.digest(
              "SHA-256",
              await file.arrayBuffer(),
            );
            const ext =
              file.type === "application/pdf"
                ? "pdf"
                : file.type === "image/jpeg"
                  ? "jpg"
                  : "png";
            const ticket = init.parse(
              await media("mediaStart", {
                key,
                body: {
                  filename: "evidence." + ext,
                  mime_type: file.type,
                  document_type:
                    kind === "INCORPORATION_CERTIFICATE"
                      ? "CAC_CERTIFICATE"
                      : kind,
                  size_bytes: file.size,
                  checksum_sha256: Array.from(new Uint8Array(sum), (v) =>
                    v.toString(16).padStart(2, "0"),
                  ).join(""),
                },
              }),
            );
            tell("Uploading securely…");
            const put = await fetch(ticket.url, {
              method: "PUT",
              body: file,
              headers: ticket.headers,
              credentials: "omit",
              redirect: "error",
              referrerPolicy: "no-referrer",
              signal: AbortSignal.timeout(90000),
            });
            if (!put.ok) throw new Problem(502, "UPLOAD_FAILED");
            known.current = { media: ticket.id, finished: false };
          }
          const id = known.current.media;
          if (!known.current.finished) {
            await media("mediaFinish", { path: { id }, key: key + "-finish" });
            known.current.finished = true;
          }
          tell("Waiting for the document security scan…");
          for (let i = 0; i < 30; i++) {
            const result = scan.parse(
              await media("mediaStatus", { path: { id } }),
            );
            if (result.media_id !== id)
              throw new Problem(502, "WRONG_DOCUMENT");
            if (result.status === "READY") {
              if (result.scan_status !== "CLEAN")
                throw new Problem(409, "EVIDENCE_NOT_READY");
              if (task || incident) {
                const attach = key + "-attach";
                if (task)
                  await call("P080", {
                    key: attach,
                    path: { task_id: task },
                    body: {
                      media_id: id,
                      kind:
                        file.type === "application/pdf" ? "DOCUMENT" : "PHOTO",
                      captured_at: new Date(captured).toISOString(),
                    },
                  });
                if (incident)
                  await call("P119", {
                    key: attach,
                    path: { incident_id: incident },
                    body: { evidence_media: [id] },
                  });
                reset();
                done?.();
                return;
              }
              if (!record) throw new Problem(400, "INVALID_DOCUMENT");

              await call("P265", {
                path: { id: record.id },
                body: { media_id: id, evidence_type: kind },
                key: key + "-attach",
              });
              if (ref.current) ref.current.value = "";
              reset();
              tell("Evidence attached. Check the case before submitting.");
              return;
            }
            if (
              ["REJECTED", "DELETED", "QUARANTINED", "FAILED"].includes(
                result.status,
              )
            ) {
              fail("This document cannot be used. Choose another file.");
              tell("");
              return;
            }
            await new Promise((resolve) => setTimeout(resolve, 1500));
          }
          tell(
            "Scan pending. Select Attach evidence again to check the same file.",
          );
        } catch (e) {
          tell("");
          fail(message(e));
        } finally {
          wait(false);
        }
      }}
    >
      {record && (
        <label>
          Evidence type
          <select disabled={busy} name="kind" onChange={reset}>
            {options.map((k) => (
              <option key={k} value={k}>
                {label(k)}
              </option>
            ))}
          </select>
        </label>
      )}
      {task && (
        <label>
          When was this captured? (local time)
          <input
            type="datetime-local"
            name="captured"
            disabled={busy}
            required
          />
        </label>
      )}
      <label>
        {record ? "Verification document" : "Supporting file"}
        <input
          ref={ref}
          required
          disabled={busy}
          type="file"
          accept="image/png,image/jpeg,application/pdf"
          onChange={reset}
        />
      </label>
      <p>
        PDF, JPEG or PNG up to 15 MB.{" "}
        {record
          ? "This file is used for verification only."
          : "Only attach evidence you are authorised to share."}
      </p>
      {status && <p role="status">{status}</p>}
      {error && <p role="alert">{error}</p>}
      <button type="submit" className="primary" disabled={busy}>
        Attach evidence
      </button>
    </form>
  );
}
