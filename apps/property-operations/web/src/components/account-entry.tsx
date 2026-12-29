"use client";

import { useEffect, useRef, useState, type ReactNode } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { ArrowLeft } from "lucide-react";
import { ApiProblem, call } from "@/lib/browser-api";
import {
  companyFactor, login, registration, type Challenge, type Factor, type Setup, type SignInResult,
} from "@/lib/contracts";
import { Button, CodeForm, Field, Problem } from "./ui";
import { Recovery } from "./recovery";

type Entry = { mode: "login"; identifier: string } |
  { mode: "register"; email: string; phone: string; display_name: string };
type FactorPrompt = { mfa_token: string; methods: Factor[] };
type Screen = "entry" | "code" | "factor" | "setup";

const factorLabels: Record<Factor, string> = {
  TOTP: "Authenticator app", RECOVERY_CODE: "Recovery code", EMAIL: "Email", SMS: "Text message",
};

export function AccountEntry({ onAuthenticated }: { onAuthenticated: () => void }) {
  const [mode, setMode] = useState<Entry["mode"]>("login");
  const [screen, setScreen] = useState<Screen>("entry");
  const [recovering, setRecovering] = useState(false);
  const [entry, setEntry] = useState<Entry>();
  const [codeTarget, setCodeTarget] = useState<Challenge>();
  const [setupState, setSetup] = useState<Setup>();
  const [security, setSecurity] = useState<FactorPrompt>();
  const [company, setCompany] = useState<FactorPrompt | "consent">();
  const [secret, setSecret] = useState<string>();
  const [recovery, setRecovery] = useState<string[]>();
  const [problem, setProblem] = useState<unknown>();
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [nextSend, setNextSend] = useState(0);
  const [clock, setClock] = useState(0);
  const submitting = useRef(false);
  const heading = useRef<HTMLHeadingElement>(null);

  const focusStep = setupState?.required[0];
  useEffect(() => {
    heading.current?.focus();
  }, [screen, focusStep, mode]);
  useEffect(() => {
    if (!nextSend) return;
    const update = () => setClock(Date.now());
    const timer = window.setInterval(update, 1000);
    return () => window.clearInterval(timer);
  }, [nextSend]);

  function throttle(seconds: number) {
    const now = Date.now();
    setClock(now);
    setNextSend(now + seconds * 1000);
  }

  async function perform(task: () => Promise<void>) {
    if (submitting.current) return;
    submitting.current = true;
    setBusy(true);
    setProblem(undefined);
    try { await task(); } catch (error) {
      setProblem(error);
      if (error instanceof ApiProblem && error.retryAfter) throttle(error.retryAfter);
    } finally {
      submitting.current = false;
      setBusy(false);
    }
  }

  function goBack() {
    setScreen("entry");
    setCodeTarget(undefined);
    setSetup(undefined);
    setSecurity(undefined);
    setCompany(undefined);
    setSecret(undefined);
    setRecovery(undefined);
    setProblem(undefined);
    setNotice("");
    setNextSend(0);
  }

  async function send(input: Entry) {
    setEntry(input);
    let response: Challenge;
    if (input.mode === "login") {
      response = await call("login", { identifier: input.identifier });
    } else {
      response = await call("register", { email: input.email, phone: input.phone, display_name: input.display_name });
    }
    setCodeTarget(response);
    throttle(response.resend_after_seconds ?? 30);
    setScreen("code");
  }

  function accept(result: SignInResult, priorToken?: string) {
    setCodeTarget(undefined);
    switch (result.status) {
      case "AUTHENTICATED":
        onAuthenticated();
        break;
      case "MFA_REQUIRED":
        setSecurity(result);
        setScreen("factor");
        break;
      case "SETUP_REQUIRED":
        if (!result.setup_token && !priorToken) {
          throw new ApiProblem(502, "INVALID_GATEWAY_RESPONSE");
        }
        setSetup({ ...result, setup_token: result.setup_token ?? priorToken });
        setScreen("setup");
        break;
      case "SIGN_IN_REQUIRED":
        goBack();
        setMode("login");
        setNotice("Setup is complete. Sign in again to continue.");
        break;
      default:
        throw new ApiProblem(502, "INVALID_GATEWAY_RESPONSE");
    }
  }

  const setupToken = setupState?.setup_token;
  async function completeSetup() {
    if (!setupToken) return;
    setSecret(undefined);
    setRecovery(undefined);
    setCompany(undefined);
    accept(await call("setup-complete", { setup_token: setupToken }), setupToken);
  }

  if (recovering) return <Recovery exit={() => setRecovering(false)} />;

  const remaining = Math.max(0, Math.ceil((nextSend - clock) / 1000));
  const expired = Boolean(clock && codeTarget && Date.parse(codeTarget.expires_at) <= clock);
  const currentStep = setupState?.required[0];
  const titles = {
    EMAIL_VERIFICATION: "Confirm your email",
    MFA_ENROLMENT: "Set up an authenticator",
    COMPANY_IDENTITY: "Review your earlier company access",
    SIGN_IN: "Finish account setup",
  };

  let title = mode === "login" ? "Sign in to Ownesto" : "Create your Ownesto account";
  let fields: ReactNode = mode === "login"
    ? <LoginForm key="login" busy={busy} initial={entry?.mode === "login" ? entry.identifier : ""} onSubmit={(value) => perform(() => send({ mode, ...value }))} />
    : <RegisterForm key="register" busy={busy} onSubmit={(value) => perform(() => send({ mode, ...value }))} />;
  if (screen === "code" && codeTarget) {
    title = "Enter your sign-in code";
    fields = <>
      <p className="muted">Check your {codeTarget.channel === "SMS" ? "phone" : "email"}{codeTarget.destination_hint ? ` (${codeTarget.destination_hint})` : ""} for a one-time code.</p>
      {expired && <p role="status">This code has expired. Request a new one.</p>}
      <CodeForm key={codeTarget.challenge_id} busy={busy || expired} submit={(code) => perform(async () => {
        accept(await call("verify", { challenge_id: codeTarget.challenge_id, code }));
      })} />
      <Button variant="secondary" disabled={busy || remaining > 0} onClick={() => entry && perform(() => send(entry))}>
        {remaining ? `Resend in ${remaining}s` : "Send a new code"}
      </Button>
    </>;
  } else if (screen === "factor" && security) {
    title = "Confirm it’s you";
    fields = <FactorForm factor={security} busy={busy} remaining={remaining} submit={(method, code) => perform(async () => {
      accept(await call("mfa-verify", { mfa_token: security.mfa_token, method, code }));
    })} send={(method) => perform(async () => {
      await call("mfa-send", { mfa_token: security.mfa_token, method });
      throttle(30);
      setNotice("Check your selected channel for the security code.");
    })} />;
  } else if (screen === "setup" && setupToken && currentStep) {
    title = recovery ? "Save your recovery codes" : titles[currentStep];
    if (recovery) {
      fields = <>
        <p className="muted">Store these codes somewhere private. Each code can be used once if you lose access to your authenticator.</p>
        <ul className="grid grid-cols-2 gap-3 panel">{recovery.map((code) => <li key={code}><code>{code}</code></li>)}</ul>
        <Button disabled={busy} onClick={() => perform(completeSetup)}>I’ve saved my codes</Button>
      </>;
    } else if (currentStep === "EMAIL_VERIFICATION") {
      fields = <>
        {codeTarget && !expired && <CodeForm key={codeTarget.challenge_id} busy={busy} submit={(code) => perform(async () => {
          await call("email-confirm", { setup_token: setupToken, challenge_id: codeTarget.challenge_id, code });
          await completeSetup();
        })} />}
        <Button variant={codeTarget ? "secondary" : "primary"} disabled={busy || Boolean(codeTarget && remaining)} onClick={() => perform(async () => {
          const sent = await call<Challenge>("email-send", { setup_token: setupToken });
          setCodeTarget(sent);
          throttle(sent.resend_after_seconds ?? 30);
        })}>{codeTarget ? remaining ? `Resend in ${remaining}s` : "Send a new code" : "Send verification code"}</Button>
      </>;
    } else if (currentStep === "MFA_ENROLMENT") {
      fields = secret ? <>
        <p className="muted">Add this setup key to your authenticator app, then enter its current code.</p>
        <code className="panel">{secret}</code>
        <CodeForm busy={busy} submit={(code) => perform(async () => {
          const result = await call<{ recovery_codes: string[] | null }>("factor-confirm", { setup_token: setupToken, code });
          setSecret(undefined);
          if (result.recovery_codes?.length) setRecovery(result.recovery_codes);
          else await completeSetup();
        })} />
      </> : <>
        <p className="muted">An authenticator app adds a second check when you sign in.</p>
        <Button disabled={busy} onClick={() => perform(async () => {
          setSecret((await call<{ secret: string }>("factor-start", { setup_token: setupToken })).secret);
        })}>Get setup key</Button>
      </>;
    } else if (currentStep === "COMPANY_IDENTITY") {
      const decide = (decision: "ATTACH" | "KEEP_SEPARATE", method?: Factor, code?: string) => perform(async () => {
        const response = await call<{ status?: string }>("company-decision", {
          setup_token: setupToken, decision, ...(company && company !== "consent" && method ? { mfa_token: company.mfa_token, method, code } : {}),
        });
        if (response.status === "MFA_REQUIRED") {
          const parsed = companyFactor.parse(response);
          if (parsed.status === "MFA_REQUIRED") setCompany(parsed);
        } else await completeSetup();
      });
      fields = <>
        <p className="muted">You can attach your previous company identity to this account or keep the existing access separate.</p>
        {!company && <Button disabled={busy} onClick={() => perform(async () => {
          const result = companyFactor.parse(await call("company-proof", { setup_token: setupToken }));
          setCompany(result.status === "CONSENT_REQUIRED" ? "consent" : result);
        })}>Review and attach</Button>}
        {company === "consent" && <Button disabled={busy} onClick={() => decide("ATTACH")}>Attach company identity</Button>}
        {company && company !== "consent" && <FactorForm factor={company} busy={busy} remaining={0} submit={(method, code) => decide("ATTACH", method, code)} />}
        <Button variant="secondary" disabled={busy} onClick={() => decide("KEEP_SEPARATE")}>Keep separate</Button>
      </>;
    } else fields = <Button disabled={busy} onClick={() => perform(completeSetup)}>Continue</Button>;
  }

  return (
    <div className="stack">
      {screen !== "entry" && (
        <div><Button variant="ghost" disabled={busy} onClick={goBack}><ArrowLeft size={17} aria-hidden /> Back to sign-in</Button></div>
      )}
      <h1 ref={heading} tabIndex={-1}>{title}</h1>
      {screen === "entry" && <p className="muted">Use one account for your personal properties and the companies you work with.</p>}
      {notice && <p role="status" className="status">{notice}</p>}
      <Problem value={problem} />
      {fields}
      {screen === "entry" && <div>
        <button className="inline-link" disabled={busy} onClick={() => {
          setProblem(undefined);
          setMode(mode === "login" ? "register" : "login");
        }}>{mode === "login" ? "Create an account" : "Already have an account? Sign in"}</button>
        {mode === "login" && <div><button className="inline-link" disabled={busy} onClick={() => {
          goBack();
          setRecovering(true);
        }}>I can’t access my email or phone</button></div>}
      </div>}
    </div>
  );
}

type Login = { identifier: string };
type Registration = { email: string; phone: string; display_name: string };

function LoginForm({ busy, initial, onSubmit }: { busy: boolean; initial: string; onSubmit: (data: Login) => void }) {
  const form = useForm<Login>({ resolver: zodResolver(login), defaultValues: { identifier: initial } });
  return (
    <form className="stack" onSubmit={form.handleSubmit(onSubmit)} noValidate>
      <Field label="Email or phone number" autoComplete="username" placeholder="name@example.com or +234…" error={form.formState.errors.identifier?.message} {...form.register("identifier")} />
      <Button type="submit" disabled={busy}>{busy ? "Sending…" : "Send sign-in code"}</Button>
    </form>
  );
}

function RegisterForm({ busy, onSubmit }: { busy: boolean; onSubmit: (data: Registration) => void }) {
  const form = useForm<Registration>({ resolver: zodResolver(registration) });
  const errors = form.formState.errors;
  return (
    <form className="stack" onSubmit={form.handleSubmit(onSubmit)} noValidate>
      <Field label="Display name" autoComplete="name" error={errors.display_name?.message} {...form.register("display_name")} />
      <Field label="Email address" type="email" autoComplete="email" error={errors.email?.message} {...form.register("email")} />
      <Field label="Phone number" type="tel" autoComplete="tel" placeholder="+234…" error={errors.phone?.message} {...form.register("phone")} />
      <Button type="submit" disabled={busy}>{busy ? "Sending…" : "Continue with verification"}</Button>
    </form>
  );
}

function FactorForm({ factor, busy, remaining, submit, send }: {
  factor: FactorPrompt; busy: boolean; remaining: number; submit: (method: Factor, code: string) => void;
  send?: (method: "SMS" | "EMAIL") => void;
}) {
  const [method, setMethod] = useState(factor.methods[0]);
  return (
    <>
      <div className="field">
        <label htmlFor="factor-method">Security method</label>
        <select id="factor-method" value={method} onChange={(event) => setMethod(event.currentTarget.value as Factor)}>
          {factor.methods.map((item) => <option key={item} value={item}>{factorLabels[item]}</option>)}
        </select>
      </div>
      {send && (method === "EMAIL" || method === "SMS") && <Button variant="secondary" disabled={busy || remaining > 0} onClick={() => send(method)}>Send security code</Button>}
      <CodeForm key={method} busy={busy} recovery={method === "RECOVERY_CODE"} submit={(code) => submit(method, code)} />
    </>
  );
}
