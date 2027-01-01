"use client";

import { useRef, useState } from "react";
import { Building2, ChevronRight, House, Plus, Mail } from "lucide-react";
import { useQuery } from "@tanstack/react-query";
import { call } from "@/lib/browser-api";
import type { WorkspaceSource, Workspace, Property } from "@/lib/contracts";
import {CompanyStock} from "./company-stock";
import { CompanyReview } from "./company-review";
import { Button, Field, Problem } from "./ui";

export function WorkspacePicker({ accountId, select, verify }: { accountId: string; select: (workspace: Workspace) => void; verify: () => void }) {
  const sources = useQuery({
    queryKey: ["workspace-sources", accountId],
    queryFn: ({ signal }) => call<{ items: WorkspaceSource[] }>("workspaces", {}, signal),
  });
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<unknown>();
  const [notice, setNotice] = useState("");
  const [mode, setMode] = useState<"company" | "invitation">();
  const [review, setReview] = useState<WorkspaceSource>();
  const lock = useRef(false);
  const companyIntent = useRef<{ name: string; key: string } | undefined>(undefined);

  async function perform(task: () => Promise<void>) {
    if (lock.current) return;
    lock.current = true;
    setBusy(true);
    setProblem(undefined);
    setNotice("");
    try { await task(); } catch (error) { setProblem(error); }
    finally { lock.current = false; setBusy(false); }
  }

  if (review?.organisation_id) return <CompanyReview key={accountId + review.organisation_id}
    org={review.organisation_id} name={review.name} close={() => {
      setReview(undefined);
      setNotice("");
      void sources.refetch();
    }} />;

  return (
    <div className="two-columns">
      <section className="panel stack">
        <h2>Choose where to work</h2>
        <p className="muted">Each workspace has its own property records, finances and permissions.</p>
        <Problem value={sources.error} />
        <Problem value={problem} />
        {notice && <p role="status">{notice}</p>}
        {sources.isPending && <p role="status">Checking your workspaces…</p>}
        {sources.isSuccess && !sources.data.items.length && <p className="muted">No workspaces are available for this account yet.</p>}
        <div className="account-options">
          {sources.data?.items.map((source) => {
            const Icon = source.origin === "OWNER" ? House : Building2;
            return (
              <button className="choice panel split" key={source.organisation_id ?? source.origin} disabled={busy || !source.verified}
                onClick={() => perform(async () => {
                  const existing = source.workspace_id
                    ? source.workspace_id
                    : (await call<Workspace>("import-workspace", {
                      origin: source.origin, organisation_id: source.organisation_id,
                    })).id;
                  const selected = await call<Workspace>("switch", { workspaceId: existing });
                  select(selected);
                })}>
                <span className="cluster"><Icon size={20} aria-hidden className="choice-icons" />
                  <span><strong>{source.name}</strong><br />
                    <span className="caption muted">{source.origin === "OWNER" ? "Personal" : "Company"}
                      {source.verified ? ` · ${source.role.toLowerCase()}` : " · Verification required"}</span>
                  </span>
                </span>
                {source.verified && <ChevronRight size={18} aria-hidden />}
              </button>
            );
          })}
        </div>
        {sources.data?.items.map((item) => item.origin === "BUSINESS" && item.role === "REPRESENTATIVE" && item.organisation_id &&
          <div key={item.organisation_id}><Button variant="secondary" disabled={busy || sources.isFetching}
            onClick={() => setReview(item)}>{item.verified ? "Review verification for " : "Verify company · "}{item.name}</Button></div>)}
        {sources.data?.items.some((item) => item.origin === "OWNER" && !item.verified) && (
          <div><Button onClick={verify}>Verify my identity</Button></div>
        )}
        <div><Button variant="secondary" disabled={busy || sources.isFetching} onClick={() => sources.refetch()}>Refresh workspaces</Button></div>
      </section>
      <section className="panel stack">
        <h2>Company access</h2>
        {mode ? <form className="stack" onSubmit={(event) => {
          event.preventDefault();
          const value = String(new FormData(event.currentTarget).get("value") ?? "").trim();
          void perform(async () => {
            if (mode === "company") {
              if (companyIntent.current?.name !== value) {
                companyIntent.current = { name: value, key: crypto.randomUUID() };
              }
              await call("create-company", { name: value, intent: companyIntent.current.key });
              companyIntent.current = undefined;
              setNotice("Company created. Check its verification status below your workspaces.");
            } else {
              await call("accept-invitation", { invitation_token: value });
              setNotice("Invitation accepted. You can open the company when its workspace is available.");
            }
            setMode(undefined);
            await sources.refetch();
          });
        }}>
          <Field key={mode} label={mode === "company" ? "Company name" : "Invitation code"} name="value" required
            autoComplete="off" maxLength={mode === "company" ? 160 : 2048} />
          <div className="cluster">
            <Button type="submit" disabled={busy}>{busy ? "Working…" : mode === "company" ? "Create company" : "Accept invitation"}</Button>
            <Button variant="ghost" disabled={busy} onClick={() => setMode(undefined)}>Cancel</Button>
          </div>
        </form> : <>
          <Button variant="secondary" disabled={busy} onClick={() => setMode("company")}><Plus size={18} aria-hidden /> Create a company</Button>
          <Button variant="secondary" disabled={busy} onClick={() => setMode("invitation")}><Mail size={18} aria-hidden /> Accept an invitation</Button>
        </>}
      </section>
    </div>
  );
}

export function Portfolio({ accountId, workspace }: { accountId: string; workspace: Workspace }) {
  const [history, setHistory] = useState<(string | undefined)[]>([undefined]);
  const [selection, setSelection] = useState<string>();
  const after = history[history.length - 1];
  const query = useQuery({
    queryKey: ["properties", accountId, workspace.id, after],
    queryFn: ({ signal }) => call<{ items: Property[]; next_cursor?: string | null }>("properties", {
      workspaceId: workspace.id, after,
    }, signal),
    enabled: !selection,
  });
  const detail = useQuery({
    queryKey: ["property", accountId, workspace.id, selection],
    queryFn: ({ signal }) => call<Property>("property", { workspaceId: workspace.id, propertyId: selection }, signal),
    enabled: Boolean(selection),
  });
  return (
    <section className="panel stack">
      <div className="split">
        <h2>{selection ? "Property details" : "Registered properties"}</h2>
        {selection && <Button variant="secondary" onClick={() => setSelection(undefined)}>Back to properties</Button>}
      </div>
      {selection ? <>
        {detail.isPending && <p role="status">Loading property…</p>}
        <Problem value={detail.error} />
        {detail.data && <dl className="property-meta">
          <div><dt className="caption muted">Property identifier</dt><dd><code>{detail.data.id}</code></dd></div>
          <div><dt className="caption muted">Record status</dt><dd>{propertyState(detail.data.state)}</dd></div>
          <div><dt className="caption muted">Record revision</dt><dd>{detail.data.version}</dd></div>
        </dl>}
        {detail.data&&!detail.isError&&workspace.kind==="BUSINESS"&&<CompanyStock key={detail.data.id} workspaceId={workspace.id} propertyId={detail.data.id}/>}
      </> : <>
        {query.isPending && <p role="status">Loading properties…</p>}
        <Problem value={query.error} />
        {query.error && <div><Button variant="secondary" onClick={() => query.refetch()}>Reload properties</Button></div>}
        {query.data?.items.length === 0 && <p className="muted">This workspace has no registered property records on this page.</p>}
        {query.data && <ul className="section-list">
          {query.data.items.map((item) => (
            <li className="split" key={item.id}>
              <span><code>{item.id}</code><br /><span className="caption muted">{propertyState(item.state)}</span></span>
              <Button variant="secondary" onClick={() => setSelection(item.id)}>Open property<span className="sr-only"> {item.id}</span></Button>
            </li>
          ))}
        </ul>}
        {(history.length > 1 || query.data?.next_cursor) && <div className="cluster" aria-label="Property pagination">
          <Button variant="secondary" disabled={history.length < 2 || query.isFetching} onClick={() => setHistory(history.slice(0, -1))}>Previous</Button>
          <Button variant="secondary" disabled={!query.data?.next_cursor || query.isFetching} onClick={() => {
            const cursor = query.data?.next_cursor;
            if (cursor && !history.includes(cursor)) setHistory([...history, cursor]);
          }}>Next</Button>
        </div>}
      </>}
    </section>
  );
}

function propertyState(value: string) {
  if (value === "VERIFIED") return "Verified property record";
  if (value === "DRAFT") return "Draft";
  return value.toLowerCase().replaceAll("_", " ");
}
