"use client";

import { useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { call } from "@/lib/browser-api";
import type { CompanyProfile } from "@/lib/company-data";
import type { EvidenceFile } from "@/lib/verification-data";
import { inspectEvidence, sendEvidence, signedUpload } from "@/lib/media-upload";
import { Team } from "./team";
import { Button, CodeForm, Field, Problem } from "./ui";

export function CompanyReview({ org, name, close }: { org: string; name: string; close: () => void }) {
  const [team, setTeam] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<unknown>();
  const [notice, setNotice] = useState("");
  const [file, setFile] = useState<EvidenceFile>();
  const [attached, setAttached] = useState<string>();
  const [receipt, setReceipt] = useState<string>();
  const [proof, setProof] = useState(false);
  const [recovery, setRecovery] = useState(false);
  const controller = useRef<AbortController | null>(null);
  const intents = useRef(new Map<string, string>());
  useEffect(() => () => controller.current?.abort(), []);
  const profile = useQuery({
    queryKey: ["company-review", org],
    queryFn: ({ signal }) => call<CompanyProfile>("company-profile", { organisation_id: org }, signal),
    gcTime: 0,
    refetchOnWindowFocus: false,
  });
  const data = profile.data;
  const review = data?.review;
  const state = review?.provider_status;
  const editable = data?.state === "DRAFT" && !review;
  const ready = Boolean(data?.registered_name && data.registration_number && data.jurisdiction);

  async function perform(task: () => Promise<void>) {
    if (controller.current) return;
    controller.current = new AbortController();
    setBusy(true);
    setProblem(undefined);
    setNotice("");
    try { await task(); }
    catch (e) { if (!controller.current.signal.aborted) setProblem(e); }
    finally { controller.current = null; setBusy(false); }
  }
  function change<T>(action: string, values: Record<string, unknown> = {}) {
    const key = JSON.stringify([review?.case_id, action, values]);
    if (!intents.current.has(key)) intents.current.set(key, crypto.randomUUID());
    return call<T>("company-" + action, {
      organisation_id: org, ...values, intent: intents.current.get(key),
    }, controller.current?.signal).then((result) => {
      intents.current.delete(key);
      return result;
    });
  }
  function update(action: string, body?: Record<string, unknown>) {
    void perform(async () => {
      await change(action, body);
      await profile.refetch({ throwOnError: true });
    });
  }
  async function complete(mediaId: string) {
    const record = await change<EvidenceFile>("upload-complete", { mediaId });
    if (record.media_id !== mediaId) throw new Error("File mismatch");
    setReceipt(undefined);
    setFile(record);
  }
  async function upload(selected: File) {
    const { bytes, ...metadata } = await inspectEvidence(selected);
    const signal = controller.current!.signal;
    const target = await change<{ media: EvidenceFile; upload: unknown }>("upload", {
      ...metadata, evidence_type: "CAC_CERTIFICATE",
    });
    await sendEvidence(signedUpload.parse(target.upload), bytes, signal);
    setReceipt(target.media.media_id);
    setFile(undefined);
    await complete(target.media.media_id);
  }

  if (team) return <Team setup={{ id: org, name }} close={() => {
    setTeam(false);
    void profile.refetch();
  }} />;
  return <section className="panel stack">
    <div><Button variant="ghost" disabled={busy} onClick={close}>Back to workspaces</Button></div>
    <h1>Company verification</h1>
    <p>{name}</p>
    <Problem value={problem ?? profile.error} />
    {notice && <p role="status">{notice}</p>}
    {profile.isPending && <p role="status">Checking company details…</p>}
    {data && <>
      <p className="caption">Company · {data.state.replaceAll("_", " ")} / Review · {state?.replaceAll("_", " ") ?? "Not started"}</p>
      {review?.expires_at && <p>Review expires {new Date(review.expires_at).toLocaleDateString("en-NG")}</p>}
      {editable && <form className="stack" key={data.version} onSubmit={(event) => {
        event.preventDefault();
        const fields = new FormData(event.currentTarget);
        update("details", {
          version: data.version, registered_name: fields.get("registered"), registration_number: fields.get("number"),
          jurisdiction: String(fields.get("country")).trim().toUpperCase(),
        });
      }}>
        <h2>Registration details</h2>
        <Field label="Registered company name" name="registered" required maxLength={200} defaultValue={data.registered_name || ""} />
        <Field label="Registration number" name="number" required maxLength={200} defaultValue={data.registration_number || ""} />
        <Field label="Registration country code" name="country" required maxLength={2} pattern="[a-zA-Z]{2}" placeholder="NG" defaultValue={data.jurisdiction || ""} />
        <Button type="submit" disabled={busy}>Save company details</Button>
      </form>}
      {ready && <p>Registered as {data.registered_name} · {data.registration_number} · {data.jurisdiction}</p>}
      {["DRAFT", "KYB_PENDING"].includes(data.state) && <div>
        <p>Set up staff access for independent reviews. Once active, changes require company approval.</p>
        <Button variant="secondary" disabled={busy} onClick={() => setTeam(true)}>Set up initial team</Button>
      </div>}
      {ready && !review && <Button disabled={busy} onClick={() => update("case")}>Open verification case</Button>}
      {state === "DRAFT" && <>
        <h2>Evidence of incorporation</h2>
        <p>Choose a PDF, JPEG or PNG up to 15 MB. The document is private to this company review.</p>
        <label className="field">Certificate of incorporation
          <input type="file" accept="application/pdf,image/jpeg,image/png" disabled={busy} onChange={(event) => {
            const selected = event.currentTarget.files?.[0];
            event.currentTarget.value = "";
            if (selected) void perform(() => upload(selected));
          }} />
        </label>
        {receipt && <Button disabled={busy} onClick={() => perform(() => complete(receipt))}>Retry upload confirmation</Button>}
        {file && <>
          <p role="status">File · {file.status} / Scan · {file.scan_status}</p>
          <Button variant="secondary" disabled={busy} onClick={() => perform(async () => {
            const current = await call<EvidenceFile>("company-file", { organisation_id: org, mediaId: file.media_id });
            if (current.media_id !== file.media_id) throw new Error("File mismatch");
            setFile(current);
          })}>Check certificate status</Button>
          {file.media_id !== attached && <Button disabled={busy || file.status !== "READY"} onClick={() => perform(async () => {
            await change("attach", { media_id: file.media_id });
            setAttached(file.media_id);
            setNotice("Certificate attached. Submit the case when your evidence is complete.");
          })}>Attach certificate</Button>}
        </>}
        <Button disabled={busy || Boolean(receipt) || (file && file.media_id !== attached)} onClick={() => update("submit")}>Submit company for review</Button>
      </>}
      {review && <Button variant="secondary" disabled={busy} onClick={() => update("refresh")}>Refresh company decision</Button>}
      {review && ["REJECTED", "EXPIRED"].includes(review.provider_status) &&
        <Button disabled={busy} onClick={() => update("renew", { previous_verification_id: review.case_id })}>Request a new review</Button>}
      {state === "VERIFIED" && data.state === "ACTIVE" && <p role="status">Company verified. Return to your workspaces to check access.</p>}
      {proof ? <>
        <label className="check-label"><input type="checkbox" checked={recovery} onChange={(e) => setRecovery(e.currentTarget.checked)} />Use a recovery code</label>
        <CodeForm key={String(recovery)} busy={busy} recovery={recovery} action="Confirm security code" submit={(code) => perform(async () => {
          await call("step-up", { method: recovery ? "RECOVERY_CODE" : "TOTP", code });
          setProof(false);
          setNotice("Security check confirmed. Retry your previous action.");
        })} />
      </> : <Button variant="ghost" disabled={busy} onClick={() => setProof(true)}>Confirm recent sign-in</Button>}
    </>}
    <Button variant="secondary" disabled={busy || profile.isFetching} onClick={() => profile.refetch()}>Reload company</Button>
  </section>;
}
