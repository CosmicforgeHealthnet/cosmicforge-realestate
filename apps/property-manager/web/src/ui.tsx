import {
  useEffect,
  useState,
  useRef,
  type ReactNode,
  type FormEvent,
} from "react";
import { ChevronRight } from "lucide-react";
import type { Go, Area, Me } from "./main";
import {
  call,
  Problem,
  useRead,
  label,
  date,
  message,
  type Ref,
  type Args,
} from "./api";
import type { Result } from "./models";
export function Loading({
  error,
  retry,
}: {
  error?: string;
  retry: () => void;
}) {
  return (
    <section role="status">
      {error ? (
        <>
          {error} <button onClick={retry}>Retry</button>
        </>
      ) : (
        <div className="skeleton">Loading…</div>
      )}
    </section>
  );
}
export type Context = {
  me: Me;
  manageFirm: boolean;
  capabilities: string[];
  epoch: number;
  area: Area;
  route: string;
  go: Go;
  workspace: string;
  refresh: () => void;
  logout: (all?: boolean) => void;
};
type ListProps<K extends Ref> = {
  op: K;
  args?: Args<K>;
  ctx: Context;
  title: string;
  children: (data: Result<K>) => ReactNode;
};
export function Panel<K extends Exclude<Ref, "P035">>({
  op,
  args,
  ctx,
  title,
  children,
}: ListProps<K>) {
  const read = useRead(op, args || {}, ctx.epoch);
  return (
    <section data-guide={op}>
      <h2>{title}</h2>
      {read.data ? children(read.data) : <Loading {...read} />}
    </section>
  );
}
export function CursorPanel<
  K extends "P233" | "P062" | "P253" | "P249" | "P235" | "P129" | "P149",
>({ args: base, op, ctx, title, children }: ListProps<K>) {
  const [pages, setPages] = useState<string[]>([]);
  const args: Args<K> = {
    query: { ...base?.query, limit: 20, cursor: pages.at(-1) },
  };
  return (
    <Panel key={pages.length} {...{ op, ctx, title, args }}>
      {(d) => {
        const next = d.next_cursor;
        return (
          <>
            {children(d)}
            {(pages.length > 0 || next) && (
              <div
                role="group"
                aria-label={title + " pages"}
                className="actions"
              >
                <button
                  disabled={!pages.length}
                  onClick={() => setPages(pages.slice(0, -1))}
                >
                  Newer {title.toLowerCase()}
                </button>
                <span>Page {pages.length + 1}</span>
                <button
                  disabled={!next}
                  onClick={() => next && setPages([...pages, next])}
                >
                  Older {title.toLowerCase()}
                </button>
              </div>
            )}
          </>
        );
      }}
    </Panel>
  );
}
export function Rows<T>({
  items,
  children,
  empty = "No records here yet.",
}: {
  items: T[];
  children: (item: T) => ReactNode;
  empty?: string;
}) {
  const [count, more] = useState(25);
  return items.length ? (
    <>
      {items.slice(0, count).map(children)}
      {count < items.length && (
        <button onClick={() => more(count + 25)}>Show more</button>
      )}
    </>
  ) : (
    <p>{empty}</p>
  );
}
export function Row({
  title,
  sub,
  state,
  open,
}: {
  title: string;
  sub?: string;
  state?: string;
  open?: () => void;
}) {
  const inner = (
    <>
      <div>
        <b>{title}</b>
        {sub && <span>{sub}</span>}
      </div>
      {state && <em>{label(state)}</em>}
      {open && <ChevronRight />}
    </>
  );
  return open ? (
    <button className="line" onClick={open}>
      {inner}
    </button>
  ) : (
    <div className="line">{inner}</div>
  );
}
export function Action({
  name,
  children,
  run,
  done,
  confirm = false,
}: {
  name: string;
  children?: ReactNode;
  run: (values: Record<string, string>, key: string) => Promise<unknown>;
  done: () => void;
  confirm?: boolean;
}) {
  const [busy, wait] = useState(false),
    [error, fail] = useState("");
  const intent = useRef({ data: "", key: "" });
  const dialog = useRef<HTMLDialogElement>(null);
  const [resumeAt, cool] = useState(0);
  useEffect(() => {
    if (!resumeAt) return;
    const timer = setTimeout(
      () => {
        cool(0);
        fail("");
      },
      Math.max(0, resumeAt - Date.now()),
    );
    return () => clearTimeout(timer);
  }, [resumeAt]);
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (busy || resumeAt > Date.now() || !navigator.onLine) return;
    if (
      confirm &&
      (e.nativeEvent as SubmitEvent).submitter?.getAttribute("data-confirm") !==
        "yes"
    ) {
      dialog.current?.showModal();
      return;
    }
    dialog.current?.close();
    const values = Object.fromEntries(new FormData(e.currentTarget)) as Record<
      string,
      string
    >;
    const data = JSON.stringify(values);
    if (intent.current.data !== data)
      intent.current = { data, key: crypto.randomUUID() };
    wait(true);
    fail("");
    try {
      await run(values, intent.current.key);
      done();
    } catch (e) {
      if (e instanceof Problem && e.retryAfter) {
        const until = Date.now() + 1000 * e.retryAfter;
        cool(until);
        fail(
          "Too many attempts. Try again at " +
            new Date(until).toLocaleTimeString() +
            ".",
        );
      } else fail(message(e));
    } finally {
      wait(false);
    }
  }
  return (
    <form
      onSubmit={submit}
      onInvalid={(event) => {
        const input = event.target;
        if (
          input instanceof HTMLInputElement &&
          input.type === "checkbox" &&
          input.required
        ) {
          event.preventDefault();
          input.focus();
          fail(
            "Review the terms and select the confirmation box before continuing.",
          );
        }
      }}
    >
      {children}
      {error && <span role="alert">{error}</span>}
      <button
        disabled={busy || !!resumeAt || !navigator.onLine}
        className={children ? "primary" : "secondary"}
      >
        {busy ? "Checking…" : name}
      </button>
      {confirm && (
        <dialog ref={dialog} aria-label={name}>
          <h2>{name}?</h2>
          <p>Check that the details are correct before you continue.</p>
          <div className="actions">
            <button type="button" onClick={() => dialog.current?.close()}>
              Go back
            </button>
            <button type="submit" className="primary" data-confirm="yes">
              Confirm
            </button>
          </div>
        </dialog>
      )}
    </form>
  );
}
export function StepUp() {
  const [challenge, set] = useState<Result<"P040">>(),
    [until, grant] = useState("");
  return (
    <details>
      <summary>Confirm your identity for sensitive changes</summary>
      {until && <p>Last confirmed until {date(until)}</p>}
      <Action
        name="Request a security code"
        done={() => {}}
        run={async () => set(await call("P040"))}
      />
      {challenge && (
        <Action
          name="Verify security code"
          done={() => set(undefined)}
          run={async (v) =>
            grant(
              (
                await call("P041", {
                  body: { challenge_id: challenge.challenge_id, code: v.code },
                })
              ).step_up_expires_at,
            )
          }
        >
          <label>
            Code sent to {challenge.destination_hint}
            <input
              name="code"
              required
              inputMode="numeric"
              pattern="[0-9]{6}"
              autoComplete="one-time-code"
            />
          </label>
        </Action>
      )}
    </details>
  );
}
