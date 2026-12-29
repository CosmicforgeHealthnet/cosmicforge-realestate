"use client";

import { useId, type ButtonHTMLAttributes, type FormEvent, type InputHTMLAttributes } from "react";
import { ApiProblem } from "@/lib/browser-api";

export function Brand() {
  return (
    <span>
      {/* eslint-disable @next/next/no-img-element */}
      <img className="logo logo-light" src="/brand/Logos/Primary.svg" alt="Ownesto" width="146" height="33" />
      <img className="logo logo-dark" src="/brand/Logos/Reverse.svg" alt="Ownesto" width="146" height="33" />
      {/* eslint-enable @next/next/no-img-element */}
    </span>
  );
}

export function Button({ variant = "primary", className = "", type = "button", ...props }:
  ButtonHTMLAttributes<HTMLButtonElement> & { variant?: "primary" | "secondary" | "ghost" }) {
  return <button type={type} className={`button ${variant} ${className}`} {...props} />;
}

export function Field({ label, error, id, ...props }:
  InputHTMLAttributes<HTMLInputElement> & { label: string; error?: string }) {
  const generated = useId();
  const fieldId = id ?? props.name ?? generated;
  return (
    <div className="field">
      <label htmlFor={fieldId}>{label}</label>
      <input id={fieldId} aria-invalid={Boolean(error)} aria-describedby={error ? fieldId + "-error" : undefined} {...props} />
      {error && <span className="error" id={fieldId + "-error"}>{error}</span>}
    </div>
  );
}

export function Problem({ value }: { value: unknown }) {
  if (!value) return null;
  const message = value instanceof ApiProblem ? value.hint : "We couldn’t complete that request. Try again.";
  return (
    <div className="alert" role="alert">
      {message}
      {value instanceof ApiProblem && value.requestId && (
        <div className="caption">Request reference <code>{value.requestId}</code></div>
      )}
    </div>
  );
}

export function CodeForm({ busy, submit, recovery = false, action = "Verify code" }:
  { busy: boolean; submit: (code: string) => void; recovery?: boolean; action?: string }) {
  return (
    <form className="stack" onSubmit={(event: FormEvent<HTMLFormElement>) => {
      event.preventDefault();
      submit(String(new FormData(event.currentTarget).get("code") ?? "").trim());
    }}>
      <Field label={recovery ? "Recovery code" : "One-time code"} name="code" autoComplete={recovery ? "off" : "one-time-code"}
        inputMode={recovery ? "text" : "numeric"} pattern={recovery ? undefined : "[0-9]{6}"} maxLength={recovery ? 100 : 6} required />
      <Button type="submit" disabled={busy}>{busy ? "Checking…" : action}</Button>
    </form>
  );
}
