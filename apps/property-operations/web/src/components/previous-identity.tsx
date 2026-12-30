"use client";

import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { call } from "@/lib/browser-api";
import type { Challenge, Factor } from "@/lib/contracts";
import { Button, CodeForm, Field, Problem } from "./ui";

type ChallengeFactor = { status: "MFA_REQUIRED"; mfa_token: string; methods: Factor[] };
const names = { TOTP: "Authenticator app", EMAIL: "Email", SMS: "Text message", RECOVERY_CODE: "Recovery code" };

export function PreviousIdentity() {
  const cache = useQueryClient();
  const [stage, setStage] = useState<"closed" | "account" | "email" | "verify" | "factor" | "linked">("closed");
  const [email, setEmail] = useState("");
  const [challenge, setChallenge] = useState<Challenge>();
  const [factor, setFactor] = useState<ChallengeFactor>();
  const [method, setMethod] = useState<Factor>("TOTP");
  const [consent, setConsent] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();

  function clear() {
    setMethod("TOTP");
    setEmail("");
    setFactor(undefined);
    setChallenge(undefined);
    setConsent(false);
    setError(undefined);
  }
  async function run(task: () => Promise<void>) {
    if (busy) return;
    setBusy(true);
    setError(undefined);
    try { await task(); }
    catch (e) { setError(e); }
    finally { setBusy(false); }
  }
  function send() {
    void run(async () => {
      const next = await call<Challenge>("identity-link-start", { email: email.trim() });
      setConsent(false);
      setChallenge(next);
      setStage("verify");
    });
  }
  function verify(code: string) {
    if (!consent || (!factor && !challenge)) return;
    void run(async () => {
      const proof = factor ? { mfa_token: factor.mfa_token, method } : { challenge_id: challenge!.challenge_id };
      const result = await call<ChallengeFactor | { status: "LINKED" }>("identity-link-confirm", { ...proof, consent, code });
      if (result.status === "LINKED") {
        clear();
        setStage("linked");
        void cache.invalidateQueries({ queryKey: ["workspace-sources"] });
      } else {
        setFactor(result);
        setChallenge(undefined);
        setMethod(result.methods[0]);
        setStage("factor");
      }
    });
  }

  return <section className="panel stack">
    <h2>Previous company identity</h2>
    {stage === "closed" && <>
      <p>Already worked with a company using a different email? Bring those memberships into this account.</p>
      <div><Button variant="secondary" onClick={() => setStage("account")}>Link previous identity</Button></div>
    </>}
    {stage === "linked" && <p role="status">Identity linked. Open the workspace selector to see your memberships.</p>}
    <Problem value={error} />
    {stage === "email" && <form className="stack" onSubmit={(event) => { event.preventDefault(); send(); }}>
      <Field name="previous-email" type="email" label="Previous company email" value={email} required maxLength={254}
        disabled={busy} onChange={(event) => setEmail(event.currentTarget.value)} />
      <Button type="submit" disabled={busy}>Send verification code</Button>
    </form>}
    {stage === "verify" && <>
      <p>If the address is eligible, look for a code in the company inbox.</p>
      <label className="check-label"><input type="checkbox" checked={consent} disabled={busy}
        onChange={(event) => setConsent(event.currentTarget.checked)} />
        I authorise Ownesto to link the identity for {email} to this account.</label>
      {consent && <CodeForm key={challenge?.challenge_id} busy={busy} submit={verify} action="Confirm and link" />}
      <Button variant="secondary" disabled={busy} onClick={send}>Send a new code</Button>
    </>}
    {(stage === "account" || stage === "factor") && <>
      <p>{stage === "factor" ? "Confirm the security code for your previous company identity." : "First confirm your current Ownesto account."}</p>
      <label className="field">Security method
        <select value={method} disabled={busy} onChange={(event) => setMethod(event.currentTarget.value as Factor)}>
          {(factor?.methods ?? (["TOTP", "RECOVERY_CODE"] as Factor[])).map((item) =>
            <option key={item} value={item}>{names[item]}</option>)}
        </select>
      </label>
      <CodeForm key={stage + method} busy={busy} recovery={method === "RECOVERY_CODE"}
        submit={stage === "factor" ? verify : (code) => void run(async () => {
          await call("step-up", { method, code });
          setStage("email");
        })} action={stage === "factor" ? "Finish linking" : "Confirm current account"} />
    </>}
    {stage !== "closed" && stage !== "linked" &&
      <Button variant="ghost" disabled={busy} onClick={() => { clear(); setStage("closed"); }}>Cancel linking</Button>}
  </section>;
}
