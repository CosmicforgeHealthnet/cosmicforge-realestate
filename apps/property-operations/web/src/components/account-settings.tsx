"use client";

import { useState, type FormEvent } from "react";
import { useQuery } from "@tanstack/react-query";
import { call } from "@/lib/browser-api";
import type { Challenge, Preferences } from "@/lib/contracts";
import {Privacy} from "./privacy";
import {PersonalProfile} from "./personal-profile";
import { IdentityVerification } from "./identity-verification";
import { LinkedAccounts } from "./linked-accounts";
import { PreviousIdentity } from "./previous-identity";
import { AccountSecurity, ContactStepUp } from "./account-security";
import { PushDevices } from "./push-devices";
import { DeviceSettings } from "./device-settings";
import { Button, CodeForm, Field, Problem } from "./ui";

type Profile = {
  display_name?: string | null;
  email?: string | null;
  phone?: string | null;
  email_verified?: boolean;
  phone_verified?: boolean;
};

const categories = { ACCOUNT: "Account updates", TRANSACTIONAL: "Transactions", ACTIVITY: "Activity" };
const channels = { PUSH: "Push", EMAIL: "Email", SMS: "Text message" };

export function AccountSettings({ accountId }: { accountId?: string }) {
  const [notice,setNotice] = useState("");
  const profile = useQuery({
    queryKey: ["profile", accountId],
    queryFn: ({ signal }) => call<Profile>("profile", {}, signal),
    enabled: Boolean(accountId),
  });
  const preferences = useQuery({
    queryKey: ["notification-preferences", accountId],
    queryFn: ({ signal }) => call<Preferences>("notifications", {}, signal),
    enabled: Boolean(accountId),
  });
  return (
    <div className="stack">
      <section className="panel stack">
        <h2>This device</h2>
        <DeviceSettings />
      </section>
      {accountId && <>
        <IdentityVerification accountId={accountId} />
        <AccountSecurity key={"security:"+accountId} accountId={accountId}/>
        <LinkedAccounts key={"links:"+accountId} accountId={accountId}/>
        <PreviousIdentity key={accountId} />
        <PersonalProfile key={"personal:"+accountId}/>
        <Privacy key={"privacy:"+accountId}/>
        <section className="panel stack">
          <h2>Contact information</h2>
          {profile.isPending && <p role="status">Loading contacts…</p>}
          <Problem value={profile.error} />
          {profile.data && <dl className="stack">
            {profile.data.display_name && <div><dt className="caption muted">Display name</dt><dd>{profile.data.display_name}</dd></div>}
            <div><dt className="caption muted">Email</dt><dd>{profile.data.email ?? "Unavailable"}{profile.data.email_verified ? " · Confirmed" : ""}</dd></div>
            <div><dt className="caption muted">Phone</dt><dd>{profile.data.phone ?? "Unavailable"}{profile.data.phone_verified ? " · Confirmed" : ""}</dd></div>
          </dl>}
          <ContactChange kind="email" onConfirmed={() => { void profile.refetch(); }} />
          <ContactChange kind="phone" onConfirmed={() => { void profile.refetch(); }} />
        </section>
        <section className="panel stack">
          <h2>Notification preferences</h2>
          <p className="muted">Security notifications stay on. Delivery depends on your device permissions and service availability.</p>
          <PushDevices key={accountId} accountId={accountId}/>
          {preferences.isPending && <p role="status">Loading preferences…</p>}
          <Problem value={preferences.error} />
          {preferences.error && <div><Button variant="secondary" onClick={() => preferences.refetch()}>Reload preferences</Button></div>}
          {preferences.data && <NotificationPreferences key={JSON.stringify(preferences.data)} confirmed={preferences.data}
            resetNotice={()=>setNotice("")}
            reload={async () => {
              const result=await preferences.refetch({ throwOnError: true });
              return result.data;
            }}
            saved={(matches)=>setNotice(matches?"Preferences saved.":"Settings changed during save. Check the latest preferences.")} />}
          {notice&&<p role="status">{notice}</p>}
        </section>
      </>}
    </div>
  );
}

function ContactChange({ kind, onConfirmed }: { kind: "email" | "phone"; onConfirmed: () => void }) {
  const [open, setOpen] = useState(false);
  const [challenge, setChallenge] = useState<Challenge>();
  const [target, setTarget] = useState("");
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<unknown>();
  const [confirmed, setConfirmed] = useState(false);
  const [stepUp, setStepUp] = useState(false);
  async function run(task: () => Promise<void>) {
    if (busy) return;
    setBusy(true);
    setProblem(undefined);
    try { await task(); } catch (error) {
      if (error instanceof Error && error.message === "STEP_UP_REQUIRED") setStepUp(true);
      else setProblem(error);
    } finally { setBusy(false); }
  }
  async function start(value: string) {
    setChallenge(await call<Challenge>("change-" + kind, { [kind]: value }));
  }
  function toggle() {
    setOpen(!open);
    setProblem(undefined);
    setChallenge(undefined);
    setStepUp(false);
    setTarget("");
    setConfirmed(false);
  }
  const label = kind === "email" ? "email address" : "phone number";
  return (
    <div className="stack">
      <div><Button variant="secondary" disabled={busy} onClick={toggle}>{open ? "Cancel" : `Change ${label}`}</Button></div>
      {confirmed && <p role="status">Your {label} was confirmed.</p>}
      <Problem value={problem} />
      {open && (stepUp
        ? <><p className="muted">Confirm your identity before changing your contact information.</p>
          <ContactStepUp busy={busy} onConfirm={(method, code, challenge_id) => run(async () => {
            await call("step-up", { method, code, challenge_id });
            setStepUp(false);
            await start(target);
          })} /></>
        : challenge
        ? <><p>Enter the code sent to your new {label}{challenge.destination_hint ? ` (${challenge.destination_hint})` : ""}.</p>
          <CodeForm busy={busy} key={challenge.challenge_id} submit={(code) => run(async () => {
            await call("confirm-" + kind, { challenge_id: challenge.challenge_id, code });
            toggle();
            setConfirmed(true);
            onConfirmed();
          })} />
          <div><Button variant="secondary" disabled={busy} onClick={() => run(() => start(target))}>Send a new code</Button></div></>
        : <form className="stack" onSubmit={(event: FormEvent<HTMLFormElement>) => {
          event.preventDefault();
          void run(() => start(target));
        }}>
          <Field label={`New ${label}`} name={`new-${kind}`} type={kind === "email" ? "email" : "tel"}
            value={target} onChange={(event) => setTarget(event.currentTarget.value)} required />
          <div><Button type="submit" disabled={busy}>Send confirmation code</Button></div>
        </form>)}
    </div>
  );
}

function NotificationPreferences({ confirmed, reload, resetNotice, saved }: {
  confirmed: Preferences; reload: () => Promise<Preferences|undefined>; resetNotice:()=>void; saved:(matches:boolean)=>void;
}) {
  const [draft, setDraft] = useState(confirmed.preferences);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<unknown>();

  const [quiet, setQuiet] = useState(confirmed.quiet_hours);
  const invalid=quiet&&quiet.start===quiet.end?"Choose different start and end times.":
    quiet&&(!quiet.timezone.trim()||quiet.timezone.trim()==="Local")?"Enter a named time zone such as Africa/Lagos.":"";
  const changed = JSON.stringify(draft) !== JSON.stringify(confirmed.preferences) ||
    JSON.stringify(quiet) !== JSON.stringify(confirmed.quiet_hours);
  return (
    <form className="stack" onChange={resetNotice} onSubmit={async (event) => {
      event.preventDefault();
      if (busy || !changed || invalid) return;
      setBusy(true);
      resetNotice();
      setProblem(undefined);
      try {
        await call("save-notifications", { preferences: draft, quiet_hours: quiet });
        const current=await reload();
        if(current&&draft.every(v=>current.preferences.some(p=>p.category===v.category&&p.channel===v.channel&&p.enabled===v.enabled))&&
          JSON.stringify(current.quiet_hours)===JSON.stringify(quiet?{...quiet,timezone:quiet.timezone.trim()}:null)){
          saved(true);
        }else{saved(false);}
      } catch (error) { setProblem(error); }
      finally { setBusy(false); }
    }}>
      {Object.entries(categories).map(([category, label]) => (
        <fieldset key={category}>
          <legend className="font-bold">{label}</legend>
          <div className="cluster">
            {draft.map((item, index) => item.category === category && (
              <label className="check-label" key={item.channel}>
                <input type="checkbox" checked={item.enabled} disabled={busy}
                  onChange={(event) => {
                    const enabled = event.currentTarget.checked;
                    resetNotice();
                    setDraft((items) => items.map((entry, i) => i === index ? { ...entry, enabled } : entry));
                  }} />
                {channels[item.channel]}
              </label>
            ))}
          </div>
        </fieldset>
      ))}
      <label className="check-label">
        <input type="checkbox" checked={Boolean(quiet)} disabled={busy} onChange={(event) => setQuiet(
          event.currentTarget.checked ? { start: "22:00", end: "07:00", timezone: "Africa/Lagos" } : null,
        )} /> Quiet hours
      </label>
      {invalid&&<p role="alert">{invalid}</p>}
      {quiet && <p className="muted">Delay non-critical push alerts and text messages during a daily time window.</p>}
      {quiet && <div className="cluster">
        <Field type="time" label="Start" required disabled={busy} value={quiet.start} onChange={(event) => setQuiet({ ...quiet, start: event.currentTarget.value })} />
        <Field type="time" label="End" required disabled={busy} value={quiet.end} onChange={(event) => setQuiet({ ...quiet, end: event.currentTarget.value })} />
        <Field label="Time zone" required disabled={busy} value={quiet.timezone} onChange={(event) => setQuiet({ ...quiet, timezone: event.currentTarget.value })} />
      </div>}
      <Problem value={problem} />
      <div className="cluster">
        <Button type="submit" disabled={busy || !changed || !!invalid}>{busy ? "Saving…" : "Save preferences"}</Button>
        {changed && <Button variant="ghost" disabled={busy} onClick={() => {
          setDraft(confirmed.preferences);
          setQuiet(confirmed.quiet_hours);
          setProblem(undefined);
        }}>Discard changes</Button>}

      </div>
    </form>
  );
}
