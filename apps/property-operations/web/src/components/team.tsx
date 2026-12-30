"use client";

import { useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { call } from "@/lib/browser-api";
import type { Employee, StaffRole, Invitation, TeamPage } from "@/lib/staff-data";
import type { Workspace } from "@/lib/contracts";
import { Button, CodeForm, Field, Problem } from "./ui";

type Section = "staff" | "roles" | "invitations";
const sections = { staff: "Employees", roles: "Roles and access", invitations: "Invitations" };
type RecordItem = Employee | StaffRole | Invitation;

type TeamContext = { close: () => void } & (
  { workspace: Workspace; setup?: never } | { workspace?: never; setup: { id: string; name: string } }
);
export function Team({ workspace, setup, close }: TeamContext) {
  const [section, setSection] = useState<Section>("staff");
  const [offset, setOffset] = useState(0);
  const [role, setRole] = useState<StaffRole>();
  const [revoke, setRevoke] = useState<Invitation>();
  const [search, setSearch] = useState("");
  const [grants, setGrants] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [problem, setProblem] = useState<unknown>();
  const [security, setSecurity] = useState(false);
  const [backup, setBackup] = useState(false);
  const key = useRef<{ body: string; id: string } | undefined>(undefined);
  const context = workspace ? { workspaceId: workspace.id } : { organisation_id: setup.id };
  const path = setup ? "setup-team-" : "team-";
  const records = useQuery({
    queryKey: [path, context, section, offset],
    queryFn: ({ signal }) => call<TeamPage<RecordItem>>(path + section, { ...context, offset }, signal),
    gcTime: 0,
    staleTime: 0,
  });

  function reset() {
    setRole(undefined);
    setRevoke(undefined);
    setSearch("");
    setGrants([]);
    setProblem(undefined);
    setNotice("");
    setSecurity(false);
    key.current = undefined;
  }
  function navigate(next: Section, start = 0) {
    reset();
    setSection(next);
    setOffset(start);
  }
  async function perform(task: () => Promise<void>) {
    if (busy) return;
    setBusy(true);
    setProblem(undefined);
    setNotice("");
    try { await task(); } catch (e) { setProblem(e); }
    finally { setBusy(false); }
  }
  async function confirm(fields: FormData) {
    const body = {
      ...context, reason: fields.get("reason"),
      ...(role ? {
        email: String(fields.get("email")).trim(), role: role.role_id, capabilities: grants, inherit: fields.has("inherit"),
        approval: String(fields.get("approval")).trim() || undefined,
      } : { invitation: revoke!.invitation_id }),
    };
    const fingerprint = JSON.stringify(body);
    if (key.current?.body !== fingerprint) key.current = { body: fingerprint, id: crypto.randomUUID() };
    const result = await call<{ notification_status?: string }>(path + (role ? "invite" : "revoke"), {
      ...body, intent: key.current.id,
    });
    if (section === "invitations" && offset === 0) void records.refetch();
    navigate("invitations");
    setNotice(role ? "Invitation created. Notification · " + result.notification_status : "Invitation revoked.");
  }

  return <section className="panel stack">
    <div><Button variant="ghost" onClick={close} disabled={busy}>{setup ? "Back to verification" : "Back to overview"}</Button></div>
    <h2>Team and access</h2>
    <p>{(workspace ?? setup).name}</p>
    <div className="cluster">
      {(Object.keys(sections) as Section[]).map((next) =>
        <Button key={next} variant={section === next ? "primary" : "secondary"} disabled={busy}
          aria-pressed={section === next} onClick={() => navigate(next)}>{sections[next]}</Button>)}
    </div>
    <Problem value={problem ?? records.error} />
    {notice && <p role="status">{notice}</p>}
    {role || revoke ? <>
      <form className="stack" onSubmit={(event) => {
        event.preventDefault();
        const fields = new FormData(event.currentTarget);
        void perform(() => confirm(fields));
      }}>
        {role ? <>
          <h3>Invite an employee · {role.name}</h3>
          <Field label="Employee email" type="email" name="email" required maxLength={254} />
          <p>Access applies to {(workspace ?? setup).name}. Select only the permissions this employee needs.</p>
          <Field label="Filter permissions" value={search} onChange={(event) => setSearch(event.currentTarget.value)} />
          <fieldset className="stack">
            <legend>Company permissions · {grants.length} selected</legend>
            {role.capabilities.filter((v) => v.toLowerCase().includes(search.toLowerCase())).map((v) =>
              <label className="check-label" key={v}><input type="checkbox" checked={grants.includes(v)}
                disabled={busy || (grants.length >= 100 && !grants.includes(v))}
                onChange={(e) => setGrants(e.currentTarget.checked ? [...grants, v] : grants.filter((x) => x !== v))} />
                {v.replaceAll("_", " ").replace(":", " · ")}</label>)}
          </fieldset>
          <label className="check-label"><input name="inherit" type="checkbox" />Extend these permissions to subordinate scopes</label>
          {!setup && <p>Active companies require a completed independent approval for this exact invitation.</p>}
          <Field label="Approval reference (if required)" name="approval" autoComplete="off" />
        </> : <h3>Revoke the invitation for {revoke?.email}?</h3>}
        <Field label="Reason for this access decision" name="reason" minLength={3} maxLength={2000} required />
        <p>{role ? "Selected permissions · " + (grants.join(", ") || "None") : "The employee will no longer be able to join using this invitation."}</p>
        <div className="cluster">
          <Button type="submit" disabled={busy || Boolean(role && grants.length === 0)}>{role ? "Send staff invitation" : "Confirm revocation"}</Button>
          <Button type="button" disabled={busy} variant="ghost" onClick={reset}>Cancel</Button>
        </div>
      </form>
      {security ? <>
        <label className="check-label"><input type="checkbox" checked={backup} onChange={(e) => setBackup(e.currentTarget.checked)} />Use a recovery code</label>
        <CodeForm key={String(backup)} busy={busy} recovery={backup} submit={(code) => perform(async () => {
          await call("step-up", { method: backup ? "RECOVERY_CODE" : "TOTP", code });
          setSecurity(false);
          setNotice("Security check confirmed. Review the details before submitting.");
        })} />
      </> : <Button disabled={busy} variant="secondary" onClick={() => setSecurity(true)}>Confirm recent sign-in</Button>}
    </> : <>
      {section === "staff" && <div><Button onClick={() => navigate("roles")}>Choose a role to invite staff</Button></div>}
      {records.isPending && <p role="status">Loading {sections[section].toLowerCase()}…</p>}
      {records.error && <div><Button onClick={() => records.refetch()}>Reload records</Button></div>}
      {records.data?.items.length === 0 && <p>No visible records on this page.</p>}
      <ul className="section-list">{records.data?.items.map((row) => {
        if ("invitation_id" in row) return <li className="split" key={row.invitation_id}>
          <div><strong>{row.email}</strong><p>{row.status}{row.expires_at ? " · Expires " + new Date(row.expires_at).toLocaleDateString("en-NG") : ""}</p></div>
          {row.status === "PENDING" && <Button variant="secondary" onClick={() => { reset(); setRevoke(row); }}>Revoke invitation</Button>}
        </li>;
        if ("capabilities" in row) return <li className="split" key={row.role_id}>
          <div><strong>{row.name}</strong> · {row.active ? "Active" : "Inactive"} · Version {row.version}
            <details><summary>{row.capabilities.length} permissions</summary>{row.capabilities.join(", ")}</details></div>
          {row.active && row.capabilities.length > 0 && <Button variant="secondary" onClick={() => { reset(); setRole(row); }}>Invite as {row.name}</Button>}
        </li>;
        return <li key={row.staff_id}><strong>{row.display_name}</strong> · {row.email}
          <p>{row.role_name} · {row.status} · {row.scope_kind}</p>
          <details><summary>View access rules</summary>
            {row.grants.map((grant, index) => <p key={index}>{grant.deny ? "Deny" : "Grant"} · {grant.capability} · {grant.scope_kind}</p>)}
          </details>
        </li>;
      })}</ul>
      <div className="cluster">
        <Button variant="secondary" disabled={!offset} onClick={() => navigate(section, offset - 20)}>Previous</Button>
        <Button variant="secondary" disabled={!records.data?.next} onClick={() => navigate(section, records.data!.next!)}>Next</Button>
      </div>
    </>}
  </section>;
}
