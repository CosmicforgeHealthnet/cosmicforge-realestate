"use client";

import { useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { z } from "zod";
import { call } from "@/lib/browser-api";
import { inspectEvidence, sendEvidence, signedUpload } from "@/lib/media-upload";
import type { EvidenceFile, IdentityCase } from "@/lib/verification-data";
import { words } from "./dashboard";
import { Button, Problem } from "./ui";

const types = ["ID_DOCUMENT_FRONT", "ID_DOCUMENT_BACK", "PHOTO_WITH_DOCUMENT"] as const;
const labels = ["Front of identity document", "Back of identity document", "Photo with your document"];
type Evidence = typeof types[number];

export function IdentityVerification({ accountId }: { accountId: string }) {
  const [cursor, setCursor] = useState<string>();
  const cases = useQuery({
    queryKey: ["identity-cases", accountId, cursor],
    queryFn: ({ signal }) => call<{ items: IdentityCase[]; cursor: string | null }>("identity-cases", { cursor }, signal),
  });
  const [files, setFiles] = useState<Partial<Record<Evidence, EvidenceFile>>>({});
  const [busy, setBusy] = useState(false);
  const [progress, setProgress] = useState("");
  const [problem, setProblem] = useState<unknown>();
  const [notice, setNotice] = useState("");
  const active = useRef<AbortController | null>(null);
  const submitIntent = useRef("");
  const fileIntents = useRef(new Map<string, string>());
  const [uploadReceipts, setUploadReceipts] = useState<Partial<Record<Evidence, { mediaId: string; key: string }>>>({});
  const latest = cases.data?.items[0];
  const pending = Boolean(!cursor && latest && ["SUBMITTED", "PROCESSING", "MANUAL_REVIEW", "VERIFIED"].includes(latest.status));

  useEffect(() => () => active.current?.abort(), []);

  async function perform(task: (signal: AbortSignal) => Promise<void>) {
    if (active.current) return;
    const controller = new AbortController();
    active.current = controller;
    setBusy(true);
    setProblem(undefined);
    setNotice("");
    try { await task(controller.signal); }
    catch (error) { if (!controller.signal.aborted) setProblem(error); }
    finally {
      active.current = null;
      setProgress("");
      setBusy(false);
    }
  }

  return (
    <section className="panel stack">
      <h2>Identity verification</h2>
      <p className="muted">Confirm your identity to open your eligible personal workspace.</p>
      <Problem value={problem ?? cases.error} />
      {notice && <p role="status">{notice}</p>}
      {cases.isLoading ? <p role="status">Loading verification cases…</p> : null}
      {cases.data && <ul className="section-list">
        {cases.data.items.map((row) => <li className="split" key={row.verification_id}>
          <div><strong>{words(row.status)}</strong>
            {row.expires_at && <div className="caption muted">Expires {new Date(row.expires_at).toLocaleDateString("en-NG")}</div>}
            {row.reason_code && <div className="caption muted">{words(row.reason_code)}</div>}
          </div>
          <Button variant="secondary" disabled={busy} onClick={() => perform(async (signal) => {
            await call("identity-sync", { caseId: row.verification_id, intent: crypto.randomUUID() }, signal);
            await cases.refetch();
          })}>Check status</Button>
        </li>)}
      </ul>}
      <div className="cluster">
        {cursor && <Button variant="ghost" disabled={busy} onClick={() => setCursor(undefined)}>Latest cases</Button>}
        {cases.data?.cursor && <Button variant="ghost" disabled={busy} onClick={() => setCursor(cases.data?.cursor ?? undefined)}>Older cases</Button>}
      </div>
      {!pending && !cursor && cases.isSuccess && <>
        <h3 className="font-bold">Provide evidence</h3>
        <p className="muted">Choose a PDF, JPEG or PNG up to 15 MB. Files must pass scanning before you submit them for review.</p>
        {types.map((type, index) => <div key={type} className="stack">
          <label className="field">{labels[index]}
            <input type="file" accept="application/pdf,image/jpeg,image/png" disabled={busy} onChange={(event) => {
              const file = event.currentTarget.files?.[0];
              event.currentTarget.value = "";
              if (!file) return;
              void perform(async (signal) => {
                setProgress("Preparing evidence…");
                const { bytes, ...metadata } = await inspectEvidence(file);
                const reference = `${type}:${metadata.checksum_sha256}:${metadata.filename}`;
                const intent = fileIntents.current.get(reference) ?? crypto.randomUUID();
                fileIntents.current.set(reference, intent);
                const result = await call<{ media: EvidenceFile; upload: z.infer<typeof signedUpload> }>(
                  "identity-upload", { ...metadata, intent, evidence_type: type }, signal,
                );
                setProgress("Uploading evidence…");
                await sendEvidence(signedUpload.parse(result.upload), bytes, signal);
                const key = crypto.randomUUID();
                setUploadReceipts((previous) => ({ ...previous, [type]: { mediaId: result.media.media_id, key } }));
                const completed = await call<EvidenceFile>("identity-upload-complete", {
                  mediaId: result.media.media_id, intent: key,
                }, signal);
                setUploadReceipts((previous) => ({ ...previous, [type]: undefined }));
                setFiles((previous) => ({ ...previous, [type]: completed }));
                submitIntent.current = "";
              });
            }} />
          </label>
          {uploadReceipts[type] && !busy && <Button variant="ghost" onClick={() => perform(async (signal) => {
            const receipt = uploadReceipts[type];
            if (!receipt) return;
            const completed = await call<EvidenceFile>("identity-upload-complete", {
              mediaId: receipt.mediaId, intent: receipt.key,
            }, signal);
            setUploadReceipts((previous) => ({ ...previous, [type]: undefined }));
            setFiles((previous) => ({ ...previous, [type]: completed }));
            submitIntent.current = "";
          })}>Retry upload confirmation for {labels[index].toLowerCase()}</Button>}
          {files[type] && <p className="caption muted">{words(files[type]!.status)}</p>}
        </div>)}
        {progress && <p role="status">{progress}</p>}
        <div className="cluster">
          {progress && <Button variant="ghost" onClick={() => active.current?.abort()}>Cancel upload</Button>}
          {Object.keys(files).length > 0 && <Button variant="secondary" disabled={busy} onClick={() => perform(async (signal) => {
            const updated = await Promise.all(Object.entries(files).map(async ([type, item]) =>
              [type, await call<EvidenceFile>("identity-file", { mediaId: item.media_id }, signal)]));
            setFiles(Object.fromEntries(updated));
          })}>Check file status</Button>}
          <Button disabled={busy || !files.ID_DOCUMENT_FRONT || Object.values(files).some((item) => item.status !== "READY")} onClick={() => perform(async (signal) => {
            submitIntent.current ||= crypto.randomUUID();
            await call("identity-submit", {
              intent: submitIntent.current,
              evidence: Object.entries(files).map(([evidence_type, item]) => ({ evidence_type, media_id: item.media_id })),
            }, signal);
            setFiles({});
            setUploadReceipts({});
            submitIntent.current = "";
            setNotice("Evidence submitted for identity review.");
            await cases.refetch();
          })}>Submit evidence for review</Button>
        </div>
      </>}
    </section>
  );
}
