import { createRoot } from "react-dom/client";
import {
  useEffect,
  useState,
  useRef,
  Component,
  type ReactNode,
  type FormEvent,
} from "react";
import {
  House,
  Building2,
  CalendarDays,
  ClipboardList,
  Inbox,
  Settings,
  Users,
  Wallet,
  Files,
  Menu,
  Sun,
  Moon,
  RefreshCw,
  CircleHelp,
  LogOut,
  ArrowRight,
  ChevronRight,
  ShieldCheck,
  Clock3,
  TriangleAlert,
  BriefcaseBusiness,
  PanelLeft,
} from "lucide-react";
import { call, useRead, label, message, date, money, Problem } from "./api";
import type { Operations, Result } from "./models";
import { Desk } from "./desk";
import "./styles.css";
const root = createRoot(document.getElementById("root")!);
export type Me = Result<"P142">;
const nav = {
  home: ["Home", House],
  portfolio: ["Portfolio", Building2],
  work: ["Work", ClipboardList],
  inbox: ["Inbox", Inbox],
  contracts: ["Appointments", CalendarDays],
  reports: ["Reports", Files],
  finance: ["Finance", Wallet],
  team: ["Team", Users],
  setup: ["Practice", BriefcaseBusiness],
  account: ["Settings", Settings],
  more: ["More", Menu],
} as const;
export type Area = keyof typeof nav;
export type Go = (route: string) => void;
const current = () =>
  (location.pathname.split("/").slice(2).join("/") || "home") + location.search;
class Boundary extends Component<{ children: ReactNode }, { error: boolean }> {
  state = { error: false };
  static getDerivedStateFromError() {
    return { error: true };
  }
  render() {
    return this.state.error ? (
      <section role="alert">
        This view could not be loaded. <a href="/manager/home">Return home</a>
      </section>
    ) : (
      this.props.children
    );
  }
}
function App() {
  const [theme, change] = useState(
    localStorage.getItem("theme") ||
      (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light"),
  );
  const [me, save] = useState<Me | null>(),
    [error, fail] = useState(""),
    [offline, off] = useState(!navigator.onLine);
  const counter = useRef(0);
  const restore = async () => {
    const id = ++counter.current;
    fail("");
    try {
      const user = await call("P142");
      if (id === counter.current) {
        if (user.status !== "ACTIVE") throw new Error();
        save(user);
      }
    } catch (e) {
      if (id === counter.current) {
        if (e instanceof Problem && e.status === 401) save(null);
        else fail(message(e));
      }
    }
  };
  useEffect(() => {
    const expired = () => {
      counter.current++;
      save(null);
      history.replaceState(null, "", "/manager/home");
    };
    const sync = () => off(!navigator.onLine);
    window.addEventListener("expired", expired);
    window.addEventListener("online", sync);
    window.addEventListener("offline", sync);
    void restore();
    return () => {
      window.removeEventListener("expired", expired);
      window.removeEventListener("online", sync);
      window.removeEventListener("offline", sync);
    };
  }, []);
  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    localStorage.setItem("theme", theme);
  }, [theme]);
  const toggle = (
    <button
      className="icon"
      aria-label="Switch colour theme"
      onClick={() => change(theme === "dark" ? "light" : "dark")}
    >
      {theme === "dark" ? <Sun /> : <Moon />}
    </button>
  );
  const logout = async (all = false) => {
    try {
      await call(all ? "P033" : "P032");
    } catch (e) {
      if (all) {
        fail(message(e));
        return;
      }
    }
    window.dispatchEvent(new Event("expired"));
  };
  return (
    <>
      {offline && (
        <div className="warning" role="status">
          Offline · Live records and submissions require a connection.
        </div>
      )}
      {error ? (
        <div className="entry">
          <section role="alert">
            {error}
            <button onClick={restore}>Retry</button>
          </section>
        </div>
      ) : me === undefined ? (
        <div className="entry" role="status">
          Opening your workspace…
        </div>
      ) : me ? (
        <Workspace key={me.id} {...{ me, toggle, logout }} />
      ) : (
        <Entry ready={restore} toggle={toggle} />
      )}
    </>
  );
}
function Entry({ ready, toggle }: { ready: () => void; toggle: ReactNode }) {
  const [register, mode] = useState(false),
    [type, choose] = useState<Operations["P039"]["body"]["account_type"]>(
      "INDEPENDENT_MANAGER",
    );
  const [challenge, sent] = useState<Result<"P034">>(),
    [error, fail] = useState(""),
    [busy, wait] = useState(false),
    [left, count] = useState(0);
  const resend = useRef<() => Promise<Result<"P034">>>(null);
  useEffect(() => {
    if (left > 0) {
      const t = setTimeout(() => count(left - 1), 1000);
      return () => clearTimeout(t);
    }
  }, [left]);
  async function perform(fn: () => Promise<void>) {
    if (busy) return;
    wait(true);
    fail("");
    try {
      await fn();
    } catch (e) {
      fail(
        challenge
          ? "The code could not be verified. Check it or request a new one."
          : message(e),
      );
    } finally {
      wait(false);
    }
  }
  async function send() {
    const c = await resend.current!();
    sent(c);
    count(c.resend_after_seconds);
  }
  function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const f = new FormData(e.currentTarget),
      v = (k: string) => String(f.get(k) || "").trim();
    void perform(async () => {
      if (challenge) {
        await call("P035", {
          body: { challenge_id: challenge.challenge_id, code: v("code") },
        });
        resend.current = null;
        ready();
        return;
      }
      const contact = v("contact");
      resend.current = register
        ? () =>
            call("P039", {
              body: {
                display_name: v("name"),
                email: v("email"),
                phone: v("phone"),
                account_type: type,
                invitation_token: v("invite") || undefined,
              },
            })
        : () =>
            call("P034", {
              body: contact.includes("@")
                ? { email: contact }
                : { phone: contact },
            });
      await send();
    });
  }
  return (
    <main className="entry">
      <div className="cover">
        <Brand />
        <div>
          <small>Ownesto for managers</small>
          <h1>
            Every property.
            <br />
            One workday.
          </h1>
          <p>Plan visits, review appointments and keep owners up to date.</p>
        </div>
        <div className="arches" aria-hidden="true">
          <i />
          <i />
          <i />
        </div>
      </div>
      <section className="login">
        <div className="end">{toggle}</div>
        <img className="mark" src="/mark.png" alt="Ownesto" />
        <h1>
          {challenge
            ? "Check your messages"
            : register
              ? "Create your account"
              : "Welcome back"}
        </h1>
        <p>
          {challenge
            ? "If eligible, you’ll receive a six-digit code by " +
              label(challenge.channel) +
              ". It expires at " +
              date(challenge.expires_at) +
              "."
            : register
              ? "Start with your own contact details."
              : "Sign in to Property Manager with a one-time code."}
        </p>
        <form
          onSubmit={submit}
          key={String(register) + challenge?.challenge_id}
        >
          {challenge ? (
            <label>
              Verification code
              <input
                required
                autoFocus
                name="code"
                inputMode="numeric"
                pattern="[0-9]{6}"
                autoComplete="one-time-code"
                maxLength={6}
              />
            </label>
          ) : register ? (
            <>
              <label>
                How will you work?
                <select
                  value={type}
                  onChange={(e) => choose(e.target.value as typeof type)}
                >
                  <option value="INDEPENDENT_MANAGER">
                    Independent manager
                  </option>
                  <option value="COMPANY_REPRESENTATIVE">
                    Company representative
                  </option>
                  <option value="STAFF">Invited employee</option>
                </select>
              </label>
              {type === "STAFF" && (
                <label>
                  Invitation token
                  <input name="invite" required autoComplete="off" />
                </label>
              )}
              <label>
                Full name
                <input
                  name="name"
                  autoComplete="name"
                  required
                  minLength={2}
                  maxLength={120}
                />
              </label>
              <label>
                Email
                <input
                  name="email"
                  type="email"
                  required
                  autoComplete="email"
                />
              </label>
              <label>
                Phone with country code
                <input
                  name="phone"
                  type="tel"
                  placeholder="+2348012345678"
                  required
                  pattern="[+][1-9][0-9]{7,14}"
                  autoComplete="tel"
                />
              </label>
            </>
          ) : (
            <label>
              Email or verified phone
              <input
                name="contact"
                autoComplete="username"
                required
                placeholder="you@example.com"
              />
            </label>
          )}
          {error && <span role="alert">{error}</span>}
          <button className="primary" disabled={busy}>
            {busy ? "Please wait…" : challenge ? "Verify code" : "Send code"}
            <ArrowRight />
          </button>
        </form>
        {challenge && (
          <button disabled={left > 0 || busy} onClick={() => perform(send)}>
            Resend code {left > 0 ? "in " + left + "s" : ""}
          </button>
        )}
        <button
          disabled={busy}
          onClick={() => {
            fail("");
            if (challenge) {
              sent(undefined);
              resend.current = null;
            } else mode(!register);
          }}
        >
          {challenge
            ? "Change details"
            : register
              ? "Already registered? Sign in"
              : "Create a manager account"}
        </button>
      </section>
    </main>
  );
}
function Brand() {
  return (
    <div className="brand">
      <img alt="Ownesto" src="/wordmark.png" />
      <span>Property Manager</span>
    </div>
  );
}
function Workspace({
  me,
  toggle,
  logout,
}: {
  me: Me;
  toggle: ReactNode;
  logout: (all?: boolean) => void;
}) {
  const [route, set] = useState(current),
    [epoch, bump] = useState(0),
    [compact, collapse] = useState(false),
    [guide, show] = useState(false),
    [workspace, select] = useState("");
  const refresh = () => bump((e) => e + 1);
  const go: Go = (path) => {
    history.pushState(null, "", "/manager/" + path);
    set(path);
    window.scrollTo(0, 0);
    document.getElementById("content")?.focus();
  };
  useEffect(() => {
    const pop = () => set(current());
    const foreground = () => {
      if (!document.hidden) refresh();
    };
    window.addEventListener("popstate", pop);
    window.addEventListener("online", refresh);
    document.addEventListener("visibilitychange", foreground);
    return () => {
      window.removeEventListener("popstate", pop);
      window.removeEventListener("online", refresh);
      document.removeEventListener("visibilitychange", foreground);
    };
  }, []);
  const members = useRead("P144", {}, epoch),
    firms = useRead("P089", {}, epoch);
  const active =
    members.data?.items.filter(
      (m) =>
        m.state === "ACTIVE" &&
        Date.parse(m.effective_from) <= Date.now() &&
        (!m.effective_to || Date.parse(m.effective_to) > Date.now()),
    ) || [];
  const member = active.find((m) => m.firm_id === workspace);
  const roles = useRead(
    "P098",
    { path: { firm_id: workspace } },
    epoch,
    !!member,
  );
  const caps =
    roles.data?.items.find((r) => r.id === member?.role_id)?.capabilities || [];
  const staff = me.account_type === "STAFF",
    personal = !workspace && !staff;
  const can = (cap: string) => personal || caps.includes(cap);
  const allowed = (Object.keys(nav) as Area[]).filter(
    (a) =>
      ({
        home: true,
        portfolio: true,
        work: true,
        inbox: true,
        contracts: can("mandate.respond"),
        reports: can("report.submit"),
        finance: can("finance.view"),
        team:
          (!!workspace && can("staff.manage")) ||
          (me.account_type === "COMPANY_REPRESENTATIVE" && !workspace),
        setup: can("catalogue.publish"),
        account: true,
        more: true,
      })[a],
  );
  const area = route.split(/[/?]/)[0] as Area;
  const link = (a: Area) => {
    const [name, Icon] = nav[a];
    return (
      <button
        key={a}
        data-area={a}
        aria-current={a === area ? "page" : undefined}
        title={name}
        onClick={() => go(a)}
      >
        <Icon />
        <span>{name}</span>
      </button>
    );
  };
  const change = (v: string) => {
    select(v);
    go("home");
    show(false);
  };
  return (
    <div className={"shell " + (compact ? "compact" : "")}>
      <a className="skip" href="#content">
        Skip to content
      </a>
      <aside>
        <Brand />
        <nav>{allowed.filter((a) => a !== "more").map(link)}</nav>
        <button title="Sign out" onClick={() => logout()}>
          <LogOut />
          <span>Sign out</span>
        </button>
      </aside>
      <div className="surface">
        <header>
          <button
            className="icon rail"
            aria-label="Toggle navigation"
            onClick={() => collapse(!compact)}
          >
            <PanelLeft />
          </button>
          <select
            aria-label="Workspace"
            value={workspace}
            onChange={(e) => change(e.target.value)}
          >
            <option value="">{staff ? "My work" : "Personal"}</option>
            {active.map((m) => (
              <option key={m.id} value={m.firm_id}>
                {firms.data?.items.find((f) => f.id === m.firm_id)
                  ?.legal_name || label(m.role_key)}
              </option>
            ))}
          </select>
          <div className="end">
            <button
              className="icon"
              title="Refresh"
              aria-label="Refresh"
              onClick={refresh}
            >
              <RefreshCw />
            </button>
            <button
              className="icon"
              title="Interactive guide"
              aria-label="Interactive guide"
              onClick={() => show(!guide)}
            >
              <CircleHelp />
            </button>
            {toggle}
            <button
              aria-label="Account"
              className="avatar"
              onClick={() => go("account")}
            >
              {me.display_name.charAt(0)}
            </button>
          </div>
        </header>
        <main id="content" tabIndex={-1} key={workspace}>
          {!members.data ? (
            <Loading {...members} />
          ) : workspace && !member ? (
            <section>
              Access to this firm is no longer available.
              <button onClick={() => change("")}>Return home</button>
            </section>
          ) : workspace && !roles.data ? (
            <Loading {...roles} />
          ) : (
            <>
              <Guide
                {...{ guide, show, me, workspace, epoch, go, area, staff }}
              />
              <Boundary key={route + epoch}>
                {!allowed.includes(area) ? (
                  <section>
                    This page is unavailable in your workspace.
                    <button onClick={() => go("home")}>Home</button>
                  </section>
                ) : area === "home" ? (
                  <Home
                    {...{ epoch, go, me, workspace }}
                    finance={can("finance.view")}
                  />
                ) : area === "more" ? (
                  <section>
                    <h1>More</h1>
                    <nav>
                      {allowed.slice(4, -1).map(link)}
                      <button onClick={() => logout()}>
                        <LogOut />
                        Sign out
                      </button>
                    </nav>
                  </section>
                ) : (
                  <Desk
                    {...{
                      me,
                      epoch,
                      route,
                      area,
                      go,
                      workspace,
                      refresh,
                      logout,
                    }}
                  />
                )}
              </Boundary>
            </>
          )}
        </main>
      </div>
      <nav className="bottom">
        {(["home", "portfolio", "work", "inbox", "more"] as Area[]).map(link)}
      </nav>
    </div>
  );
}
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
function Guide({
  guide,
  show,
  me,
  workspace,
  epoch,
  go,
  area,
  staff,
}: {
  guide: boolean;
  show: (v: boolean) => void;
  me: Me;
  workspace: string;
  epoch: number;
  go: Go;
  area: Area;
  staff: boolean;
}) {
  const query = { firm_id: workspace || undefined };
  const state = useRead("P269", { query: { ...query, version: 1 } }, epoch);
  const [saved, save] = useState<Result<"P269">>(),
    [error, fail] = useState(""),
    [busy, wait] = useState(false),
    [closed, close] = useState(false);
  const g =
    saved && saved.revision > (state.data?.revision ?? 0) ? saved : state.data;
  const steps = [
    [
      "welcome",
      "home",
      "Welcome, " + me.display_name.split(" ")[0],
      "Choose your workspace above. Home shows current work across your authorised assignments.",
    ],
    ...(!staff
      ? [
          [
            "verification",
            "setup",
            "Confirm your details",
            "Review the verification status for each credential before publishing.",
          ],
        ]
      : []),
    ...(me.account_type === "COMPANY_REPRESENTATIVE"
      ? [
          [
            "team",
            "team",
            "Set up your team",
            "Select a company to review its members.",
          ],
        ]
      : []),
    [
      "portfolio",
      "portfolio",
      "Check your authority",
      "Open a mandate to review its source and permissions. Refresh stale assignments before making changes.",
    ],
    [
      "work",
      "work",
      "Find your next visit",
      "Open a task to review the schedule, evidence and next step.",
    ],
    [
      "inbox",
      "inbox",
      "Check your receipts",
      "Review pending decisions and unresolved commands.",
    ],
  ];
  const visible =
    guide || (!closed && g?.status === "ACTIVE" && area === "home");
  useEffect(() => {
    const esc = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        show(false);
        close(true);
      }
    };
    window.addEventListener("keydown", esc);
    return () => window.removeEventListener("keydown", esc);
  }, [show]);
  const highlight =
    visible && g ? (steps.find((s) => s[0] === g.position) || steps[0])[1] : "";
  useEffect(() => {
    if (!highlight) return;
    const elements = document.querySelectorAll(
      '[data-area="' + highlight + '"]',
    );
    elements.forEach((el) => el.classList.add("hint-target"));
    return () => elements.forEach((el) => el.classList.remove("hint-target"));
  }, [highlight, area]);
  if (!visible) return null;
  if (!g) return <Loading {...state} />;
  const i = Math.max(
      0,
      steps.findIndex((s) => s[0] === g.position),
    ),
    step = steps[i];
  async function move(
    next: number,
    status: Operations["P270"]["body"]["status"],
    skip = false,
  ) {
    if (!g || busy) return;
    wait(true);
    fail("");
    try {
      const position = steps[next]?.[0] || "welcome";
      const result = await call("P270", {
        query,
        key: crypto.randomUUID(),
        body: {
          version: g.version,
          revision: g.revision,
          hints: g.hints,
          position,
          status,
          skipped: [
            ...new Set([...(g.skipped || []), ...(skip ? [step[0]] : [])]),
          ],
          completed: g.completed || [],
          modules: g.modules || [],
        },
      });
      save(result);
      show(status === "ACTIVE");
      close(status !== "ACTIVE");
      if (status === "ACTIVE") go(steps[next][1]);
    } catch (e) {
      fail(message(e));
      state.retry();
    } finally {
      wait(false);
    }
  }
  return (
    <section
      className="guide"
      aria-label="Getting started"
      onKeyDown={(e) => {
        if (e.key === "Escape") close(true);
      }}
    >
      <small>
        Getting started · {i + 1} of {steps.length}
      </small>
      <h2>{step[2]}</h2>
      <p>{step[3]}</p>
      {error && <p role="alert">{error}</p>}
      <div className="actions">
        <button
          disabled={busy || i === 0}
          onClick={() => move(i - 1, "ACTIVE")}
        >
          Back
        </button>
        <button
          className="primary"
          disabled={busy}
          onClick={() =>
            step[1] !== area
              ? go(step[1])
              : move(i + 1, i + 1 === steps.length ? "COMPLETE" : "ACTIVE")
          }
        >
          {step[1] !== area
            ? "Open " + step[1]
            : i + 1 === steps.length
              ? "Finish tour"
              : "Next"}
        </button>
        <button onClick={() => move(i, "DEFERRED")}>Remind me later</button>
        <button onClick={() => move(i, "EXITED", true)}>Skip tour</button>
      </div>
    </section>
  );
}
function Home({
  epoch,
  go,
  me,
  workspace,
  finance,
}: {
  epoch: number;
  go: Go;
  me: Me;
  workspace: string;
  finance: boolean;
}) {
  const [day, pick] = useState(""),
    [view, set] = useState("Agenda");
  const start = day ? new Date(day + "T00:00:00") : new Date();
  start.setHours(0, 0, 0, 0);
  const end = new Date(start);
  end.setDate(end.getDate() + (view === "Day" ? 1 : 7));
  const d = useRead(
    "P056",
    { query: { from: start.toISOString(), to: end.toISOString() } },
    epoch,
  );
  const portfolio = useRead("P167", { query: { limit: 1 } }, epoch);
  const performance = useRead(
    "P166",
    { query: { firm_id: workspace || undefined } },
    epoch,
    finance,
  );
  const earnings = useRead(
    "P068",
    { query: { firm_id: workspace || undefined } },
    epoch,
    finance,
  );
  const a = d.data;
  if (!a) return <Loading {...d} />;
  const metrics = [
    ["Mandates", a.mandates.total, "portfolio", Building2],
    ["Overdue", a.tasks.overdue, "work?overdue", Clock3],
    ["Approvals", a.approvals.pending, "inbox?approvals", ShieldCheck],
    ["Sync issues", a.reconciliation.open, "inbox?sync", RefreshCw],
  ] as const;
  const alerts = a.commands.unknown_outcome;
  const today = [
    start.getFullYear(),
    String(start.getMonth() + 1).padStart(2, "0"),
    String(start.getDate()).padStart(2, "0"),
  ].join("-");
  return (
    <>
      <div className="heading">
        <div>
          <small>All visible work</small>
          <h1>Today, {me.display_name.split(" ")[0]}</h1>
        </div>
        <span>Updated {date(a.generated_at)}</span>
      </div>
      {alerts > 0 && (
        <button className="warning" onClick={() => go("inbox?pending")}>
          <TriangleAlert />
          {alerts} awaiting confirmation <span>View progress →</span>
        </button>
      )}
      {a.mandates.stale > 0 && (
        <button className="warning" onClick={() => go("portfolio?STALE")}>
          {a.mandates.stale}{" "}
          {a.mandates.stale === 1 ? "mandate needs" : "mandates need"} an
          authority refresh <ArrowRight />
        </button>
      )}
      <div className="kpis">
        {metrics.map(([name, value, path, Icon]) => (
          <button key={name} onClick={() => go(path)}>
            <Icon />
            <span>{name}</span>
            <strong>{value}</strong>
            <ChevronRight />
          </button>
        ))}
      </div>
      <div className="grid">
        <section>
          <div className="row">
            <h2>
              <CalendarDays />
              Schedule
            </h2>
            <div className="actions">
              <input
                type="date"
                aria-label="Starting date"
                value={day || today}
                onChange={(e) => pick(e.target.value)}
              />
              <select
                aria-label="Schedule view"
                value={view}
                onChange={(e) => set(e.target.value)}
              >
                <option>Agenda</option>
                <option>Day</option>
                <option>Week</option>
              </select>
            </div>
          </div>
          {view === "Week" && (
            <div className="week" aria-label="Daily visit counts">
              {Array.from({ length: 7 }, (_, i) => {
                const d = new Date(start);
                d.setDate(start.getDate() + i);
                const count = a.calendar.filter(
                  (t) =>
                    new Date(t.scheduled_start).toDateString() ===
                    d.toDateString(),
                ).length;
                return (
                  <button
                    key={i}
                    onClick={() => {
                      pick(
                        [
                          d.getFullYear(),
                          String(d.getMonth() + 1).padStart(2, "0"),
                          String(d.getDate()).padStart(2, "0"),
                        ].join("-"),
                      );
                      set("Day");
                    }}
                    aria-label={
                      d.toLocaleDateString() + " · " + count + " scheduled"
                    }
                  >
                    <span>
                      {d.toLocaleDateString(undefined, { weekday: "short" })}
                    </span>
                    <b>{d.getDate()}</b>
                    <span>{count}</span>
                  </button>
                );
              })}
            </div>
          )}
          {!a.calendar.length && <p>No scheduled visits in this period.</p>}
          {a.calendar.map((t) => (
            <button
              className="line"
              key={t.task_id}
              onClick={() => go("work/" + t.task_id)}
            >
              <time>
                {new Date(t.scheduled_start).toLocaleString(undefined, {
                  weekday: "short",
                  hour: "2-digit",
                  minute: "2-digit",
                })}
              </time>
              <div>
                <b>{t.title}</b>
                <span>
                  {label(t.kind)} · {t.timezone}
                </span>
              </div>
              <em>{label(t.state)}</em>
              <ChevronRight />
            </button>
          ))}
          <button className="link" onClick={() => go("work")}>
            Open work queue <ArrowRight />
          </button>
        </section>
        <section>
          <h2>
            <Building2 />
            Mandate health
          </h2>
          {portfolio.error ? (
            <Loading {...portfolio} />
          ) : (
            <Bars
              items={{
                Fresh: a.mandates.fresh,
                Stale: a.mandates.stale,
                "Not live": a.mandates.not_live,
              }}
              go={(s) => go("portfolio?" + s.toUpperCase().replace(" ", "_"))}
            />
          )}
          <p>
            Freshness reflects the last source check. Permission is checked
            again for each action.
          </p>
        </section>
        <section>
          <h2>Tasks by state</h2>
          <Bars items={a.tasks.by_state} go={(s) => go("work?" + s)} />
        </section>
        <section>
          <h2>Open work by assignee</h2>
          <Bars
            items={a.workload}
            go={(s) => go("work?" + s)}
            names={(id) => (id === me.id ? "You" : "Member · " + id.slice(-6))}
          />
        </section>
      </div>
      {finance && (
        <>
          <h2 className="sub">{workspace ? "Firm" : "Personal"} performance</h2>
          <div className="grid">
            <section>
              {performance.data ? (
                <>
                  <small>
                    {date(performance.data.period.from)} –{" "}
                    {date(performance.data.period.to)}
                  </small>
                  {performance.data.metrics.map((m) => (
                    <details key={m.key}>
                      <summary>
                        {label(m.key)}{" "}
                        <b>
                          {m.value == null || m.status !== "MEASURED"
                            ? "—"
                            : m.unit.toLowerCase() === "ratio"
                              ? new Intl.NumberFormat(undefined, {
                                  style: "percent",
                                  maximumFractionDigits: 2,
                                }).format(m.value)
                              : m.value + " " + m.unit}
                        </b>
                      </summary>
                      <p>
                        {m.definition} · {m.source} · {m.sample_size}{" "}
                        observations. {m.note}
                      </p>
                    </details>
                  ))}
                </>
              ) : (
                <Loading {...performance} />
              )}
            </section>
            <section>
              <h2>Net earnings</h2>
              {earnings.data ? (
                <>
                  {!earnings.data.fees.length && <p>No collected fees yet.</p>}
                  {earnings.data.fees.map((f) => (
                    <button
                      className="line"
                      key={f.currency + f.state}
                      onClick={() => go("finance?" + f.state)}
                    >
                      {label(f.state)} <b>{money(f.net_minor, f.currency)}</b>
                    </button>
                  ))}
                  <button onClick={() => go("finance")}>
                    Review fees <ArrowRight />
                  </button>
                </>
              ) : (
                <Loading {...earnings} />
              )}
            </section>
          </div>
        </>
      )}
    </>
  );
}
function Bars({
  items,
  go,
  names = label,
}: {
  items: Record<string, number>;
  go: Go;
  names?: (key: string) => string;
}) {
  const max = Math.max(1, ...Object.values(items));
  return (
    <div className="bars">
      {Object.keys(items).length === 0 ? (
        <p>No recorded work.</p>
      ) : (
        Object.entries(items)
          .sort((a, b) => b[1] - a[1])
          .map(([k, v]) => (
            <button key={k} onClick={() => go(k)}>
              <span>{names(k)}</span>
              <meter aria-label={names(k)} min={0} max={max} value={v} />
              <b>{v}</b>
            </button>
          ))
      )}
    </div>
  );
}
root.render(
  <Boundary>
    <App />
  </Boundary>,
);
