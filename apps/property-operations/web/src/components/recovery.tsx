"use client";

import { useEffect, useRef, useState } from "react";
import { z } from "zod";
import { ApiProblem, call } from "@/lib/browser-api";
import { email, id, phone, type Challenge } from "@/lib/contracts";
import { inspectEvidence, sendEvidence, signedUpload } from "@/lib/media-upload";
import { Button, CodeForm, Field, Problem } from "./ui";

const evidenceType = z.enum(["IDENTITY_DOCUMENT", "PHOTO_WITH_DOCUMENT"]);
const recoverySession = z.object({
  recovery_id:z.uuid(), remember:z.boolean(), completed:z.array(evidenceType), expires_at: z.iso.datetime({ offset: true }),
  evidence_required: z.array(evidenceType).min(1),
});
const receipt = z.object({
  media_id: id,
  upload: signedUpload,
});
type Evidence = z.infer<typeof evidenceType>;
type Review = { status: string; ready_at?: string };
const names: Record<Evidence, string> = {
  IDENTITY_DOCUMENT: "Identity document",
  PHOTO_WITH_DOCUMENT: "Photo with your identity document",
};
const reviewLabels: Record<string, string> = {
  EVIDENCE_NEEDED: "Evidence needed",
  IN_REVIEW: "Under review",
  REFUSED: "Recovery declined",
  PROVED: "Evidence can be submitted",
  SUBMITTED: "Submitted for review",
  UNDER_REVIEW: "Under review",
  APPROVED: "Approved",
  DECLINED: "Declined",
  REJECTED: "Declined",
  CANCELLED: "Cancelled",
  COMPLETED: "Completed",
  EXPIRED: "Expired",
};

function address(value: string) {
  return value.includes("@") ? { email: email.parse(value) } : { phone: phone.parse(value) };
}

export function Recovery({ exit }: { exit: () => void }) {
  const [challenge, setChallenge] = useState<Challenge>();
  const [session, setSession] = useState<z.infer<typeof recoverySession>>();
  const [review, setReview] = useState<Review>();
  const [files, setFiles] = useState<Partial<Record<Evidence, boolean>>>({});
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<unknown>();
  const [progress, setProgress] = useState("");
  const [remember,setRemember]=useState(false);
  const [saved,setSaved]=useState<z.infer<typeof recoverySession>>();
  const [checking,setChecking]=useState(true);
  useEffect(()=>{
    const controller=new AbortController();
    void call("recovery-saved",{},controller.signal).then(result=>{
      if(!controller.signal.aborted && result)setSaved(recoverySession.parse(result));
    }).catch(error=>{if(!controller.signal.aborted)setProblem(error);})
      .finally(()=>{if(!controller.signal.aborted)setChecking(false);});
    return ()=>controller.abort();
  },[]);
  const [cancelMode, setCancelMode] = useState(false);
  const [confirmCancel, setConfirmCancel] = useState(false);
  const [cancelled, setCancelled] = useState(false);
  const upload = useRef<AbortController | null>(null);
  const engaged = useRef(false);
  useEffect(() => () => upload.current?.abort(), []);

  async function perform(task: () => Promise<void>) {
    if (engaged.current) return;
    engaged.current = true;
    setBusy(true);
    setProblem(undefined);
    try { await task(); } catch (error) {
      if (!(error instanceof DOMException && error.name === "AbortError")) setProblem(error);
    } finally {
      engaged.current = false;
      setProgress("");
      setBusy(false);
    }
  }

  async function sendFile(kind: Evidence, file: File) {
    if (!session) return;
    setFiles(previous=>({...previous,[kind]:undefined}));
    const controller = new AbortController();
    upload.current = controller;
    setProgress("Preparing upload…");
    const { bytes, ...metadata } = await inspectEvidence(file);
    const result = receipt.parse(await call("recovery-evidence", {
      recovery_id: session.recovery_id, evidence_type: kind, ...metadata,
    }, controller.signal));
    setProgress("Uploading evidence…");
    await sendEvidence(result.upload, bytes, controller.signal);
    setProgress("Registering the uploaded file…");
    await call("recovery-uploaded", {
      recovery_id: session.recovery_id, media_id: result.media_id,
    }, controller.signal);
    setFiles((previous) => ({ ...previous, [kind]: true }));
    upload.current = null;
  }

  return (
    <section className="stack">
      <div><Button variant="ghost" disabled={busy} onClick={()=>{
        if(!session || session.remember || (review && !["IN_REVIEW","APPROVED"].includes(review.status)))exit();
        else void perform(async()=>{await call("recovery-forget",{recovery_id:session.recovery_id});exit();});
      }}>Back to sign-in</Button></div>
      <h1>Recover your account</h1>
      <Problem value={problem} />
      {progress && <p role="status">{progress}</p>}
      {busy && progress && <div><Button variant="secondary" onClick={() => upload.current?.abort()}>Cancel upload</Button></div>}
      {checking ? <p role="status">Checking this browser…</p> : saved ? <>
        <p>This browser has a saved recovery request. You can resume until {new Date(saved.expires_at).toLocaleString("en-NG")}.</p>
        <Button disabled={busy} onClick={()=>perform(async()=>{
          const latest=await call<Review>("recovery-status",{recovery_id:saved.recovery_id});
          setSession(saved);
          setFiles(Object.fromEntries(saved.completed.map(k=>[k,true])));
          if(latest.status!=="EVIDENCE_NEEDED")setReview(latest);
          setSaved(undefined);
        })}>Resume recovery</Button>
        <p className="muted">Removing access from this browser keeps any submitted request open.</p>
        <Button variant="ghost" disabled={busy} onClick={()=>perform(async()=>{
          await call("recovery-forget",{recovery_id:saved.recovery_id});
          setSaved(undefined);
        })}>Forget on this browser</Button>
      </> : cancelled ? <p role="status">Recovery cancellation confirmed.</p> : cancelMode ?
        <form className="stack" onSubmit={(event) => {
          event.preventDefault();
          const fields = new FormData(event.currentTarget);
          void perform(async () => {
            await call("recovery-cancel", { cancel_code: fields.get("cancel") });
            setCancelled(true);
          });
        }}>
          <Field label="Cancellation code from the notice" name="cancel" autoComplete="off" required maxLength={60} />
          <Button type="submit" disabled={busy}>Cancel this recovery</Button>
        </form> : review && session ?
          <>
            <p role="status">{reviewLabels[review.status] ?? review.status}</p>
            {session.remember && ["IN_REVIEW","APPROVED"].includes(review.status) && <p className="muted">
              To check progress later, open account recovery in this browser and choose Resume recovery.
            </p>}
            {review.ready_at && <p>Scheduled for {new Date(review.ready_at).toLocaleString("en-NG")}</p>}
            {["IN_REVIEW","APPROVED"].includes(review.status) && <Button variant="secondary" disabled={busy} onClick={() => perform(async () => {
              setReview(await call<Review>("recovery-status", { recovery_id: session.recovery_id }));
            })}>Check status</Button>}
            {["IN_REVIEW", "APPROVED"].includes(review.status) && (confirmCancel ? <div className="panel stack">
              <p>Stop this request? You’ll need to start again to recover access.</p>
              <Button variant="secondary" disabled={busy} onClick={() => setConfirmCancel(false)}>Keep request</Button>
              <Button variant="ghost" disabled={busy} onClick={() => perform(async () => {
              await call("recovery-cancel", { recovery_id: session.recovery_id });
              setCancelled(true);
              setSession(undefined);
            })}>Confirm cancellation</Button>
            </div> : <Button variant="ghost" disabled={busy} onClick={() => setConfirmCancel(true)}>Cancel recovery request</Button>)}
          </> : session ?
            <>
              <p className="muted">Upload the requested evidence for a private identity review. {session.remember?"You can resume from sign-in on this browser.":"Keep this page open until you finish."}</p>
              {session.evidence_required.map((kind) => <section key={kind} className="panel stack">
                <label className="field">{names[kind]}
                  <input type="file" accept="application/pdf,image/jpeg,image/png" disabled={busy} onChange={(event) => {
                    const file = event.currentTarget.files?.[0];
                    event.currentTarget.value = "";
                    if (file) void perform(() => sendFile(kind, file));
                  }} />
                </label>
                {files[kind] && <p className="caption muted">Uploaded for scanning</p>}
              </section>)}
              <form className="stack" onSubmit={(event) => {
                event.preventDefault();
                const fields = new FormData(event.currentTarget);
                void perform(async () => {
                  setReview(await call("recovery-submit", { recovery_id: session.recovery_id, full_name: fields.get("name") }));
                });
              }}>
                <Field label="Full name on your identity document" name="name" autoComplete="name" required minLength={2} maxLength={120} />
                <Button type="submit" disabled={busy || session.evidence_required.some((kind) => !files[kind])}>Submit for review</Button>
              </form>
            </> : challenge ?
              <>
                <p className="muted">Check the new contact for a one-time verification code.</p>
                <label className="cluster"><input type="checkbox" checked={remember} disabled={busy}
                  onChange={event=>setRemember(event.target.checked)}/> Allow recovery to resume on this private device</label>
                <p className="muted">Anyone using this browser could resume or cancel the request until it expires. Leave this off on a shared device.</p>
                <CodeForm busy={busy} submit={(code) => perform(async () => {
                  setSession(recoverySession.parse(await call("recovery-verify", { challenge_id: challenge.challenge_id, code, remember })));
                })} />
                <Button variant="ghost" disabled={busy} onClick={() => { setChallenge(undefined); setProblem(undefined); }}>Start again</Button>
              </> :
              <>
                <p className="muted">Verify a contact you can access, then provide evidence for an identity review.</p>
                <form className="stack" onSubmit={(event) => {
                  event.preventDefault();
                  const fields = new FormData(event.currentTarget);
                  void perform(async () => {
                    try {
                      setChallenge(await call("recovery-start", {
                        account: address(String(fields.get("account")).trim()),
                        contact: address(String(fields.get("contact")).trim()),
                      }));
                    } catch (error) {
                      if (error instanceof z.ZodError) throw new ApiProblem(400, "INVALID_REQUEST");
                      throw error;
                    }
                  });
                }}>
                  <Field label="Previous email or phone number" name="account" required />
                  <Field label="Email or phone you can access" name="contact" required />
                  <Button type="submit" disabled={busy}>Send verification code</Button>
                </form>
                <Button variant="ghost" disabled={busy} onClick={() => setCancelMode(true)}>I have a cancellation code</Button>
              </>}
    </section>
  );
}
