"use client";

import { useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { z } from "zod";
import { call } from "@/lib/browser-api";
import { inspectEvidence, sendEvidence, signedUpload } from "@/lib/media-upload";
import type { EvidenceFile, IdentityCase, PublicCase } from "@/lib/verification-data";
import type { AuthorityCase, OwnershipRecord } from "@/lib/ownership-data";
import { words } from "./dashboard";
import { Button, Problem } from "./ui";

const identityTypes = ["ID_DOCUMENT_FRONT", "ID_DOCUMENT_BACK", "PHOTO_WITH_DOCUMENT"] as const;
const identityLabels = ["Front of identity document", "Back of identity document", "Photo with your document"];
const propertyTypes = ["CERTIFICATE_OF_OCCUPANCY", "DEED_OF_ASSIGNMENT", "SURVEY_PLAN", "POWER_OF_ATTORNEY"] as const;
type Evidence = typeof identityTypes[number] | typeof propertyTypes[number];

export function IdentityVerification({ accountId, property }: {
  accountId: string; property?: { workspaceId: string; propertyId: string };
}) {
  const types = property ? propertyTypes : identityTypes;
  const labels = property ? ["Certificate of occupancy", "Deed of assignment", "Survey plan", "Power of attorney"] : identityLabels;
  const request = <T,>(action: string, data: object, signal?: AbortSignal) =>
    call<T>(property ? "ownership-" + action : "identity-" + action, { ...property, ...data }, signal);
  const claim = useQuery({
    queryKey: ["ownership-record", accountId, property],
    queryFn: ({ signal }) => request<OwnershipRecord>("record", {}, signal),
    enabled: Boolean(property),
  });
  const primary = claim.data?.primary;
  const claimIntent = useRef("");
  const [cursor, setCursor] = useState<string>();
  const cases = useQuery({
    queryKey: ["review-history", accountId, property, cursor],
    queryFn: ({ signal }) => request<{ items: (IdentityCase | AuthorityCase)[]; cursor: string | null }>(property ? "history" : "cases", { cursor }, signal),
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
  const pending = property ? !primary || !["DRAFT", "EVIDENCE_PENDING", "REVERIFICATION_REQUIRED", "CONFLICT"].includes(primary.status) : Boolean(!cursor && latest && ["SUBMITTED", "PROCESSING", "MANUAL_REVIEW", "VERIFIED"].includes(latest.status));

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
      <h2>{property ? "Ownership evidence" : "Identity verification"}</h2>
      <p className="muted">{property ? "Review the documents supporting this claim. Verification does not guarantee legal ownership." : "Confirm your identity to open your eligible personal workspace."}</p>
      <Problem value={problem ?? cases.error ?? claim.error} />
      {property && claim.isLoading && <p role="status">Loading ownership record…</p>}
      {(cases.error || claim.error) && <Button variant="secondary" onClick={() => { void cases.refetch(); if (property) void claim.refetch(); }}>Reload review</Button>}
      {primary && <div className="stack">
        <h3>{words(primary.claim_type)} · {words(primary.status)}</h3>
        {primary.reason_code && <p>{words(primary.reason_code)}</p>}
        {claim.data?.parties.map((person) => <p key={person.id}>{person.display_name} · {words(person.party_role)} · {words(person.status)}</p>)}
        <ul className="section-list">{primary.documents.map((doc) => <li className="split" key={doc.id}>
          <strong>{words(doc.document_type)}</strong><span>{words(doc.media_status)}{doc.submitted_to_verification && " · Submitted"}</span>
        </li>)}</ul>
        {["EVIDENCE_PENDING", "REVERIFICATION_REQUIRED"].includes(primary.status) && primary.documents.some((doc) => doc.media_status === "READY") &&
          <Button disabled={busy || Boolean(Object.keys(files).length) || Object.values(uploadReceipts).some(Boolean)} onClick={() => perform(async (signal) => {
            claimIntent.current ||= crypto.randomUUID();
            await request("submit", { intent: claimIntent.current }, signal);
            claimIntent.current = "";
            setNotice("Claim submitted for review.");
            await Promise.all([claim.refetch(), cases.refetch()]);
          })}>Submit ownership claim</Button>}
      </div>}
      {notice && <p role="status">{notice}</p>}
      {cases.isLoading ? <p role="status">Loading verification cases…</p> : null}
      {cases.data && <ul className="section-list">
        {cases.data.items.map((row) => <li className="split" key={row.verification_id}>
          <div><strong>{words(row.status)}</strong>
            {row.expires_at && <div className="caption muted">Expires {new Date(row.expires_at).toLocaleDateString("en-NG")}</div>}
            {row.reason_code && <div className="caption muted">{words(row.reason_code)}</div>}
          </div>
          <Button variant="secondary" disabled={busy} onClick={() => perform(async (signal) => {
            await request("sync", { caseId: row.verification_id, intent: crypto.randomUUID() }, signal);
            if (property) await claim.refetch();
            await cases.refetch();
          })}>Check status</Button>
        </li>)}
      </ul>}
      <div className="cluster">
        {cursor && <Button variant="ghost" disabled={busy} onClick={() => setCursor(undefined)}>Latest cases</Button>}
        {cases.data?.cursor && <Button variant="ghost" disabled={busy} onClick={() => setCursor(cases.data?.cursor ?? undefined)}>Older cases</Button>}
      </div>
      {!property && !busy && <AccountReviews key={accountId} accountId={accountId}/>}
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
                const result = await request<{ media: EvidenceFile; upload: z.infer<typeof signedUpload> }>(
                  "upload", { ...metadata, intent, evidence_type: type }, signal,
                );
                setProgress("Uploading evidence…");
                await sendEvidence(signedUpload.parse(result.upload), bytes, signal);
                const key = crypto.randomUUID();
                setUploadReceipts((previous) => ({ ...previous, [type]: { mediaId: result.media.media_id, key } }));
                const completed = await request<EvidenceFile>("upload-complete", {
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
            const completed = await request<EvidenceFile>("upload-complete", {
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
              [type, await request<EvidenceFile>("file", { mediaId: item.media_id }, signal)]));
            setFiles(Object.fromEntries(updated));
          })}>Check file status</Button>}
          <Button disabled={busy || (property ? !Object.keys(files).length : !files.ID_DOCUMENT_FRONT) || Object.values(uploadReceipts).some(Boolean) || Object.values(files).some((item) => item.status !== "READY")} onClick={() => perform(async (signal) => {
            submitIntent.current ||= crypto.randomUUID();
            await request(property ? "add" : "submit", {
              intent: submitIntent.current,
              evidence: Object.entries(files).map(([evidence_type, item]) => ({ evidence_type, media_id: item.media_id })),
            }, signal);
            setFiles({});
            setUploadReceipts({});
            submitIntent.current = "";
            setNotice(property ? "Evidence attached. Review the documents before submitting the claim." : "Evidence submitted for identity review.");
            if (property) await claim.refetch();
            await cases.refetch();
          })}>{property ? "Attach ownership documents" : "Submit evidence for review"}</Button>
        </div>
      </>}
    </section>
  );
}

function AccountReviews({accountId}:{accountId:string}){
 const [active,show]=useState(false);
 const [type,filter]=useState("");
 const [cursor,page]=useState<string>();
 const [record,open]=useState<string>();
 const rows=useQuery({queryKey:["account-reviews",accountId,type,cursor],gcTime:0,enabled:active&&!record,
 queryFn:({signal})=>call<{items:PublicCase[];cursor:string|null}>("identity-records",{type:type||undefined,cursor},signal)});
 const item=useQuery({queryKey:["account-review",accountId,record],gcTime:0,enabled:active&&!!record,
 queryFn:({signal})=>call<PublicCase>("identity-record",{caseId:record},signal)});
 const source={DOCUMENT_REVIEW:"Documents reviewed",PROVIDER_CHECK:"Provider check",AUTHORITATIVE_SOURCE:"Authoritative source consulted",TEST_ADAPTER:"Test environment only"};
 const day=(v:string)=>new Date(v).toLocaleString("en-NG");
 const detail=item.data;
 if(!active)return <Button variant="secondary" onClick={()=>show(true)}>Account verification history</Button>;
 return <div className="proposal-brief stack">
  <div className="split"><h3>Account verification history</h3><Button variant="ghost" onClick={()=>{show(false);open(undefined);}}>Close history</Button></div>
  <p>These checks relate to your personal account. A document review does not certify ownership or guarantee legal title.</p>
  {record?<>
   <Button variant="ghost" onClick={()=>open(undefined)}>All checks</Button>
   {item.isFetching&&<p role="status">Reading check…</p>}
   {item.isError?<><Problem value={item.error}/><Button onClick={()=>item.refetch()}>Retry</Button></>:detail&&<>
    <strong>{words(detail.verification_type)} · {words(detail.status)}</strong>
    <p>{detail.decision_basis?source[detail.decision_basis]:"Decision basis unavailable"}</p>
    <dl>{(["created_at","submitted_at","decided_at","updated_at","expires_at"] as const).map(k=>detail[k]&&<div className="split" key={k}><dt>{words(k)}</dt><dd>{day(detail[k])}</dd></div>)}</dl>
    <p className="caption muted">Verification · <bdi style={{overflowWrap:"anywhere"}}>{detail.verification_id}</bdi></p>
   </>}
  </>:<>
   <label className="field">Type of check<select value={type} onChange={e=>{filter(e.target.value);page(undefined);}}>
    <option value="">All checks</option>{["IDENTITY","BUSINESS","PROPERTY_AUTHORITY","PROFESSIONAL_CREDENTIAL","OPERATING_CAPACITY","INSURANCE_COVER"].map(t=><option key={t} value={t}>{words(t)}</option>)}
   </select></label>
   {rows.isFetching&&<p role="status">Checking history…</p>}
   {rows.isError?<><Problem value={rows.error}/><Button onClick={()=>rows.refetch()}>Retry</Button></>:rows.data&&<>
    {!rows.data.items.length&&<p>No personal checks on this page.</p>}
    {rows.data.items.map(v=><div className="split" key={v.verification_id}>
     <div><strong>{words(v.verification_type)} · {words(v.status)}</strong><p>{day(v.created_at)}</p></div>
     <Button variant="secondary" onClick={()=>open(v.verification_id)}>Review check</Button>
    </div>)}
    {cursor&&<Button variant="ghost" onClick={()=>page(undefined)}>First page</Button>}
    {rows.data.cursor&&<Button onClick={()=>page(rows.data!.cursor!)}>Next page</Button>}
   </>}
  </>}
 </div>;
}
