import { CursorPanel, Loading } from "./ui";
import { useState, useRef } from "react";
import { Action, Panel, Rows, Row, StepUp, type Context } from "./ui";
import { call, date, label, Problem, useRead } from "./api";
import type { Operations, Result } from "./models";
const code = (
  <label>
    Verification code
    <input
      required
      name="code"
      inputMode="numeric"
      pattern="[0-9]{6}"
      autoComplete="one-time-code"
      maxLength={6}
    />
  </label>
);
const contact = (s: string) =>
  s.includes("@") ? { email: s.trim() } : { phone: s.trim() };
type Proof = Operations["P027"]["body"]["evidence_type"];
function Evidence({
  kind,
  done,
  recoveryId,
}: {
  kind: Proof;
  done: () => void;
  recoveryId: string;
}) {
  const ref = useRef<HTMLInputElement>(null);
  const [pending, check] = useState(false);
  const uploaded = useRef("");
  const image = kind === "PHOTO_WITH_DOCUMENT";
  return (
    <Action
      name={pending ? "Check transfer" : "Upload " + label(kind).toLowerCase()}
      done={done}
      run={async () => {
        const file = ref.current?.files?.[0];
        if (
          !file ||
          file.size < 1 ||
          file.size > 15 * 1024 * 1024 ||
          ![
            "image/png",
            "image/jpeg",
            ...(image ? [] : ["application/pdf"]),
          ].includes(file.type)
        )
          throw new Problem(422, "INVALID_FILE");
        if (!uploaded.current) {
          const hash = await crypto.subtle.digest(
            "SHA-256",
            await file.arrayBuffer(),
          );
          const t = await call("P027", {
            recoveryId,
            body: {
              filename:
                "identity." +
                (file.type === "application/pdf"
                  ? "pdf"
                  : file.type.split("/")[1]),
              evidence_type: kind,
              mime_type: file.type,
              size_bytes: file.size,
              checksum_sha256: Array.from(new Uint8Array(hash), (n) =>
                n.toString(16).padStart(2, "0"),
              ).join(""),
            },
          });
          const sent = await fetch(t.upload.url, {
            method: "PUT",
            headers: t.upload.headers,
            body: file,
            credentials: "omit",
            redirect: "error",
            referrerPolicy: "no-referrer",
            signal: AbortSignal.timeout(90000),
          });
          if (!sent.ok || ref.current?.files?.[0] !== file)
            throw new Problem(502, "TRANSFER_FAILED");
          uploaded.current = t.media_id;
          check(true);
        }
        await call("P028", {
          recoveryId,
          body: { media_id: uploaded.current },
        });
      }}
    >
      <label>
        {label(kind)}
        <input
          type="file"
          ref={ref}
          required
          accept={
            image
              ? "image/png,image/jpeg"
              : "application/pdf,image/png,image/jpeg"
          }
          onChange={() => {
            uploaded.current = "";
            check(false);
          }}
        />
      </label>
    </Action>
  );
}
export function Recovery({ close }: { close: () => void }) {
  const [challenge, sent] = useState<Result<"P025">>(),
    [status, show] = useState<Result<"P029">>(),
    [recoveryId, setRecoveryId] = useState<string>(),
    [proofs, need] = useState<string[]>(),
    [until, setUntil] = useState(""),
    [attached, add] = useState<string[]>([]);
  const requirements: Proof[] = ["IDENTITY_DOCUMENT", "PHOTO_WITH_DOCUMENT"];
  const ended =
    !!status &&
    ["COMPLETED", "CANCELLED", "EXPIRED", "REFUSED"].includes(status.status);
  const check = async () => {
    const r = await call("P029", { recoveryId, body: {} });
    setRecoveryId(r.recovery_id);
    add(r.attached);
    if (r.status === "EVIDENCE_NEEDED") {
      need(requirements);
      show(undefined);
    } else show(r);
  };
  return (
    <>
      <h1>Identity recovery</h1>
      {status && (
        <p role="status">
          {label(status.status)}{" "}
          {status.ready_at && " · Ready after " + date(status.ready_at)}
        </p>
      )}
      {status?.status === "COMPLETED" && (
        <p>
          Sign in with your new contact. Previous sessions have been closed.
        </p>
      )}
      {status?.status === "APPROVED" && (
        <p>
          Wait for the protection period to end, then check again. You can still
          stop the change.
        </p>
      )}
      {status?.status === "IN_REVIEW" && (
        <p>
          We’re reviewing your documents. Return here on this browser to check
          the decision.
        </p>
      )}
      {ended && status?.status !== "COMPLETED" && (
        <p>
          Your sign-in details were not changed. Start another request if you
          still need access.
        </p>
      )}
      {!status && !proofs && !challenge && (
        <>
          <p>
            Use this if you cannot sign in by email or phone. We’ll verify your
            new contact and review your identity before making changes.
          </p>
          <Action
            name="Request recovery code"
            done={() => {}}
            run={async (v) =>
              sent(
                await call("P025", {
                  body: {
                    account: contact(v.account),
                    contact: contact(v.contact),
                  },
                }),
              )
            }
          >
            <label>
              Previous email or phone
              <input required name="account" autoComplete="off" />
            </label>
            <label>
              Contact you can access now
              <input required name="contact" autoComplete="off" />
            </label>
          </Action>
          <Action name="Check existing recovery" done={() => {}} run={check} />
          <details>
            <summary>Stop a recovery you didn’t request</summary>
            <Action
              name="Cancel with security notice"
              confirm
              done={close}
              run={(v) =>
                call("P026", { body: { cancel_code: v.stop.trim() } })
              }
            >
              <label>
                Cancellation code
                <input
                  name="stop"
                  required
                  autoComplete="off"
                  type="password"
                />
              </label>
            </Action>
          </details>
        </>
      )}
      {challenge && !proofs && !status && (
        <>
          <p>
            Check your new contact for a code. It expires at{" "}
            {date(challenge.expires_at)}.
          </p>
          <Action
            name="Verify contact"
            done={() => {}}
            run={async (v) => {
              const r = await call("P031", {
                body: { challenge_id: challenge.challenge_id, code: v.code },
              });
              setRecoveryId(r.recovery_id);
              need(r.evidence_required || requirements);
              setUntil(r.expires_at);
            }}
          >
            {code}
          </Action>
          <button onClick={() => sent(undefined)}>Request a new code</button>
        </>
      )}
      {!status && proofs && recoveryId && (
        <>
          <p>
            {until && "Complete these steps before " + date(until) + "."} Upload
            legible files up to 15 MB. Include your face and the document in the
            second photo.
          </p>
          {requirements
            .filter((k) => proofs.includes(k))
            .map((k) =>
              attached.includes(k) ? (
                <p key={k}>{label(k)} · Uploaded for scanning</p>
              ) : (
                <Evidence
                  recoveryId={recoveryId}
                  key={k}
                  kind={k}
                  done={() => add((prev) => [...prev, k])}
                />
              ),
            )}
          {proofs.every((k) => attached.includes(k)) && (
            <Action
              name="Submit for identity review"
              confirm
              done={() => {}}
              run={async (v) =>
                show(
                  await call("P030", {
                    recoveryId,
                    body: { full_name: v.name },
                  }),
                )
              }
            >
              <label>
                Full name on document
                <input name="name" required minLength={2} maxLength={120} />
              </label>
            </Action>
          )}
        </>
      )}
      {!ended && (status || proofs) && (
        <>
          <Action name="Refresh recovery status" done={() => {}} run={check} />
          <Action
            name="Cancel my recovery"
            confirm
            done={close}
            run={() => call("P026", { recoveryId, body: {} })}
          />
        </>
      )}
      <button onClick={close}>Back to sign in</button>
    </>
  );
}
function ChangeContact({ email }: { email: boolean }) {
  const [proof, set] = useState<Result<"P024">>();
  return (
    <details>
      <summary>Change {email ? "email" : "phone"}</summary>
      {proof ? (
        <>
          <Action
            name="Confirm change"
            confirm
            done={() => location.reload()}
            run={async (v) => {
              const body = { challenge_id: proof.challenge_id, code: v.code };
              if (email) await call("P023", { body });
              else await call("P036", { body });
            }}
          >
            <p>
              Code sent to {proof.destination_hint}. Expires at{" "}
              {date(proof.expires_at)}.
            </p>
            {code}
          </Action>
          <button onClick={() => set(undefined)}>
            Change details or request another code
          </button>
        </>
      ) : (
        <Action
          name="Verify new contact"
          done={() => {}}
          run={async (v) =>
            set(
              email
                ? await call("P024", { body: { new_email: v.contact.trim() } })
                : await call("P037", { body: { phone: v.contact.trim() } }),
            )
          }
        >
          <label>
            {email ? "New email" : "New phone with country code"}
            <input name="contact" required type={email ? "email" : "tel"} />
          </label>
        </Action>
      )}
    </details>
  );
}
export async function saveDocument(
  ticket: { url: string; expires_at: string },
  filename: string,
) {
  if (!(Date.parse(ticket.expires_at) > Date.now()))
    throw new Problem(409, "EXPIRED");
  const response = await fetch(ticket.url, {
    credentials: "omit",
    redirect: "error",
    referrerPolicy: "no-referrer",
    cache: "no-store",
    signal: AbortSignal.timeout(90000),
  });
  if (!response.ok) throw new Problem(502, "DOCUMENT_UNAVAILABLE");
  const file = await response.blob();
  const a = document.createElement("a");
  a.href = URL.createObjectURL(
    new Blob([file], { type: "application/octet-stream" }),
  );
  a.download = filename;
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 60000);
}
function PersonalForm({ ctx }: { ctx: Context }) {
  const read = useRead("P142", {}, 0);
  const me = read.data;
  if (!me) return <Loading {...read} />;
  if (me.id !== ctx.me.id)
    return <p role="alert">Sign in again to check your account.</p>;
  return (
    <Action
      name="Save personal settings"
      done={() => location.reload()}
      run={async (v, key) => {
        const body = {
          display_name: v.name.trim(),
          locale: v.locale.trim(),
          timezone: v.zone.trim(),
          version: me.version,
        };
        const saved = await call("P143", { key, body });
        if (saved.id !== me.id) throw new Problem(403, "WRONG_ACCOUNT");
        if (
          !Number.isSafeInteger(me.version) ||
          saved.version !== me.version + 1 ||
          saved.display_name !== body.display_name ||
          saved.locale !== body.locale ||
          saved.timezone !== body.timezone
        )
          throw new Problem(409, "VERSION_CONFLICT");
      }}
    >
      <label>
        Display name
        <input
          name="name"
          defaultValue={me.display_name}
          minLength={2}
          required
          maxLength={120}
        />
      </label>
      <LocaleFields locale={me.locale} timezone={me.timezone} />
    </Action>
  );
}
export function AccountSettings({ ctx }: { ctx: Context }) {
  const [editing, setEditing] = useState(false);
  return (
    <>
      <section>
        <h2>Sign-in & profile</h2>
        <StepUp />
        <details onToggle={(e) => setEditing(e.currentTarget.open)}>
          <summary>Personal settings</summary>
          {editing && <PersonalForm ctx={ctx} />}
        </details>
        <ChangeContact email />
        <ChangeContact email={false} />
      </section>
      <CursorPanel op="P062" ctx={ctx} title="Recognised devices">
        {(d) => (
          <Rows items={d.items}>
            {(x) => (
              <article key={x.id}>
                <Row
                  title={
                    x.current
                      ? "This device"
                      : (x.name ||
                          (x.platform ? label(x.platform) : "Earlier device")) +
                        " · " +
                        x.id.slice(-6)
                  }
                  sub={"Last seen " + date(x.last_seen_at)}
                  state={x.revoked_at ? "Revoked" : "Active"}
                />
                {!x.revoked_at && (
                  <Action
                    name={
                      x.current
                        ? "Remove this device and sign out"
                        : "Remove device"
                    }
                    confirm
                    done={() => (x.current ? ctx.logout() : ctx.refresh())}
                    run={(_, key) => call("P063", { key, path: { id: x.id } })}
                  />
                )}
              </article>
            )}
          </Rows>
        )}
      </CursorPanel>
      <Panel op="P169" ctx={ctx} title="Delivery preferences">
        {(d) => (
          <Action
            name="Save preferences"
            done={ctx.refresh}
            run={(v, key) =>
              call("P170", {
                key,
                body: {
                  locale: v.locale,
                  timezone: v.zone,
                  channels: ["IN_APP", "EMAIL", "SMS", "WHATSAPP"].filter(
                    (c) => v[c],
                  ),
                  accessibility: d.accessibility,
                  version: d.version,
                  quiet_hours: v.quiet
                    ? { start: v.start, end: v.end }
                    : undefined,
                },
              })
            }
          >
            <LocaleFields {...d} />
            <p>
              Choose channels for supported notices. Important security notices
              may still be sent.
            </p>
            {["IN_APP", "EMAIL", "SMS", "WHATSAPP"].map((c) => (
              <label key={c}>
                <input
                  type="checkbox"
                  name={c}
                  defaultChecked={d.channels?.includes(c)}
                />
                {label(c)}
              </label>
            ))}
            <label>
              <input
                type="checkbox"
                name="quiet"
                defaultChecked={!!d.quiet_hours}
              />
              Defer routine email during quiet hours
            </label>
            <label>
              From
              <input
                type="time"
                name="start"
                defaultValue={d.quiet_hours?.start || "22:00"}
                required
              />
            </label>
            <label>
              Until
              <input
                type="time"
                name="end"
                defaultValue={d.quiet_hours?.end || "07:00"}
                required
              />
            </label>
          </Action>
        )}
      </Panel>
      <Panel op="P180" ctx={ctx} title="Privacy requests">
        {(d) => (
          <>
            <Rows items={d.items}>
              {(x) => (
                <article key={x.id}>
                  <Row
                    title={label(x.kind)}
                    state={x.state}
                    sub={x.reason_code ? label(x.reason_code) : ""}
                  />
                  {x.document_state === "READY" && (
                    <Action
                      name="Download private copy"
                      confirm
                      done={() => {}}
                      run={async (_, key) => {
                        const t = await call("P182", {
                          key,
                          path: { request_id: x.id },
                        });
                        await saveDocument(t.download, "ownesto-data.pdf");
                      }}
                    />
                  )}
                </article>
              )}
            </Rows>
            <details>
              <summary>Make a privacy request</summary>
              <Action
                name="Send privacy request"
                confirm
                done={ctx.refresh}
                run={(v, key) =>
                  call("P181", {
                    key,
                    body: {
                      kind: v.kind as Operations["P181"]["body"]["kind"],
                      details: v.details || undefined,
                    },
                  })
                }
              >
                <label>
                  Request type
                  <select required name="kind" defaultValue="">
                    <option value="">Select request</option>
                    {[
                      "ACCESS",
                      "EXPORT",
                      "RECTIFICATION",
                      "RESTRICTION",
                      "ERASURE",
                    ].map((k) => (
                      <option key={k} value={k}>
                        {label(k)}
                      </option>
                    ))}
                  </select>
                </label>
                <label>
                  Details
                  <textarea name="details" maxLength={1000} />
                </label>
              </Action>
            </details>
          </>
        )}
      </Panel>
      <section>
        <details>
          <summary>Close manager account</summary>
          <p>
            Resolve open obligations and use “Confirm your identity” above.
            Closure ends access immediately and signs you out on all devices.
            Records remain for their legal retention period.
          </p>
          <Action
            name="Close account permanently"
            confirm
            done={() => window.dispatchEvent(new Event("expired"))}
            run={(v, key) =>
              call("P001", { key, body: { reason: v.reason || undefined } })
            }
          >
            <label>
              Reason (optional)
              <textarea name="reason" maxLength={500} />
            </label>
            <label>
              <input type="checkbox" required />I understand I will lose access.
            </label>
          </Action>
        </details>
      </section>
    </>
  );
}
function LocaleFields({
  locale,
  timezone,
}: {
  locale: string;
  timezone: string;
}) {
  return (
    <>
      <label>
        Language and region
        <input
          required
          name="locale"
          defaultValue={locale}
          placeholder="en-NG"
          pattern="[a-z]{2}(-[A-Z]{2})?"
        />
      </label>
      <label>
        Time zone
        <input
          name="zone"
          required
          defaultValue={timezone}
          placeholder="Africa/Lagos"
        />
      </label>
    </>
  );
}
