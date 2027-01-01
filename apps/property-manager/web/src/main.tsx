import {
  focusLesson,
  useSpotlight,
  verifyVisit,
  verifyReport,
  verifyPortfolio,
  verifyReturn,
} from "./tour";
import { Recovery } from "./security";
import { HelpCentre } from "./help";
import { ActivityPanel } from "./activity";
import { Preferences, normalize, defaults } from "./layout";
import { VisitQueue } from "./field";
import { lazy, Suspense } from "react";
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
import {
  call,
  useRead,
  label,
  message,
  date,
  money,
  Problem,
  bindAccount,
} from "./api";
import type { Operations, Result } from "./models";
import { Action, Loading } from "./ui";
import "./styles.css";
function readInvitation() {
  const params = new URLSearchParams(location.search);
  if (!params.has("invitation_id") && !params.has("token")) return;
  const id = params.get("invitation_id") || "",
    token = params.get("token") || "";
  history.replaceState(null, "", "/manager/home");
  if (
    /^[a-f0-9]{8}-[a-f0-9]{4}-7[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/i.test(
      id,
    ) &&
    /^[a-zA-Z0-9_-]{20,128}$/.test(token)
  )
    return { id, token };
}
let invitation = readInvitation();
const root = createRoot(document.getElementById("root")!);
const Desk = lazy(() =>
  import("./desk").then(({ Desk }) => ({ default: Desk })),
);
const pending = (
  <div role="status" className="skeleton">
    Loading…
  </div>
);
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
const signOutKey = "pm.pending-sign-out";
const pendingSignOut = "Workspace locked. Reconnect to finish signing out.";
async function endSession() {
  const close = async () => {
    const marker = localStorage.getItem(signOutKey);
    if (!marker) return true;
    if (!navigator.onLine) return false;
    try {
      await call("P032");
    } catch (e) {
      if (!(e instanceof Problem && e.status === 401)) return false;
    }
    if (localStorage.getItem(signOutKey) === marker)
      localStorage.removeItem(signOutKey);
    return !localStorage.getItem(signOutKey);
  };
  if (!navigator.onLine) return false;
  return navigator.locks ? navigator.locks.request(signOutKey, close) : close();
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
    if (localStorage.getItem(signOutKey)) {
      save(null);
      fail(pendingSignOut);
      try {
        if (!(await endSession())) return;
        window.dispatchEvent(new Event("expired"));
        fail("");
      } catch {
        fail(pendingSignOut);
      }
      return;
    }
    fail("");
    try {
      const user = await call("P142");
      if (id === counter.current) {
        if (user.status !== "ACTIVE") throw new Error();
        bindAccount(user.id);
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
      bindAccount();
      save(null);
      history.replaceState(null, "", "/manager/home");
    };
    const sync = () => {
      off(!navigator.onLine);
      if (navigator.onLine && localStorage.getItem(signOutKey)) void restore();
    };
    const storage = (e: StorageEvent) => {
      if (e.key !== signOutKey) return;
      expired();
      fail(e.newValue ? pendingSignOut : "");
    };
    window.addEventListener("storage", storage);
    window.addEventListener("expired", expired);
    window.addEventListener("online", sync);
    window.addEventListener("offline", sync);
    void restore();
    return () => {
      window.removeEventListener("storage", storage);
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
    invitation = undefined;
    if (!all) {
      localStorage.setItem(signOutKey, crypto.randomUUID());
      await restore();
      return;
    }
    try {
      await call("P033");
      localStorage.setItem(signOutKey, crypto.randomUUID());
      localStorage.removeItem(signOutKey);
      window.dispatchEvent(new Event("expired"));
    } catch (e) {
      fail(message(e));
    }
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
  const [recover, openRecovery] = useState(false);
  const [register, mode] = useState(!!invitation),
    [type, choose] = useState<Operations["P039"]["body"]["account_type"]>(
      invitation ? "STAFF" : "INDEPENDENT_MANAGER",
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
                invitation_token: type === "STAFF" ? v("invite") : undefined,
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
  if (recover)
    return (
      <main className="entry">
        <div className="cover">
          <Brand />
          <h1>Recover your account</h1>
        </div>
        <section className="login">
          <Boundary>
            <Recovery close={() => openRecovery(false)} />
          </Boundary>
        </section>
      </main>
    );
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
                  <input
                    name="invite"
                    type="password"
                    defaultValue={invitation?.token}
                    required
                    autoComplete="off"
                  />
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
        {!register && !challenge && (
          <button onClick={() => openRecovery(true)}>
            Lost access to your contact details?
          </button>
        )}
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
      if (!document.hidden && navigator.onLine) refresh();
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
  // Detect revocation and role changes without remounting an unchanged form.
  useEffect(() => {
    if (!member || !workspace) return;
    const controller = new AbortController();
    const end = member.effective_to
      ? Date.parse(member.effective_to)
      : Infinity;
    let pending = false;
    const check = async () => {
      if (Date.now() >= end) {
        refresh();
        return;
      }
      if (pending || document.hidden || !navigator.onLine) return;
      pending = true;
      try {
        const { items } = await call(
          "P144",
          { actor: me.id },
          controller.signal,
        );
        const live = items.find(
          (row) => row.id === member.id && row.firm_id === workspace,
        );
        if (
          !controller.signal.aborted &&
          (!live ||
            live.state !== "ACTIVE" ||
            live.role_id !== member.role_id ||
            live.scope_revision !== member.scope_revision ||
            live.version !== member.version)
        )
          refresh();
      } catch (e) {
        if (
          !controller.signal.aborted &&
          e instanceof Problem &&
          [401, 403, 404].includes(e.status)
        )
          refresh();
      } finally {
        pending = false;
      }
    };
    const timer = window.setInterval(check, 12000);
    return () => {
      controller.abort();
      window.clearInterval(timer);
    };
  }, [member, workspace, me.id]);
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
          (!!workspace &&
            [
              "staff.manage",
              "firm.manage",
              "shifts.manage",
              "roles.manage",
            ].some(can)) ||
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
            data-guide="workspace"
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
        <main
          id="content"
          tabIndex={-1}
          key={workspace + ":" + (member?.scope_revision ?? "")}
        >
          {(!workspace || !!member) && (
            <VisitQueue
              actor={me.id}
              workspace={workspace}
              visible={area === "work"}
              refresh={refresh}
            />
          )}
          {invitation && (
            <section>
              <h2>Join the management company</h2>
              <p>
                You are signed in as {me.email}. Review your invitation email
                and accept only if you recognise the company and role.
              </p>
              <Action
                name="Accept staff invitation"
                confirm
                run={(_, key) =>
                  call("P257", {
                    path: { invitation_id: invitation!.id },
                    key,
                    body: { token: invitation!.token },
                  })
                }
                done={() => {
                  invitation = undefined;
                  refresh();
                  go("home");
                }}
              />
              <button
                onClick={() => {
                  invitation = undefined;
                  refresh();
                }}
              >
                Dismiss invitation
              </button>
            </section>
          )}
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
                key={me.id + ":" + workspace}
                allowed={allowed}
                can={can}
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
                    key={workspace}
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
                  <Suspense fallback={pending}>
                    <Desk
                      manageFirm={can("firm.manage")}
                      capabilities={caps}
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
                  </Suspense>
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
function Guide({
  can,
  allowed,
  guide,
  show,
  me,
  workspace,
  epoch,
  go,
  area,
  staff,
}: {
  can: (cap: string) => boolean;
  allowed: Area[];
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
  const firm = { firm_id: workspace || undefined };
  type Lesson = [string, Area, string, string, (() => Promise<boolean>)?];
  const lessons: Lesson[] = [
    [
      "welcome",
      "home",
      "Welcome, " + me.display_name.split(" ")[0],
      "Use the workspace selector to switch between personal and company work. Check a step after doing the work, or move on and return later.",
    ],
    [
      "registration",
      "account",
      "Review your sign-in details",
      "Check that the name and verified contact on this account are yours. Use your permanent Ownesto ID only to identify your account.",
      async () => {
        const r = await call("P142");
        return (
          r.status === "ACTIVE" &&
          !!(r.email_verified_at || r.phone_verified_at)
        );
      },
    ],
    [
      "dashboard",
      "home",
      "Read your day",
      "Select a date to change the visit schedule. Current overdue tasks, approvals and unconfirmed commands still refer to the present.",
    ],
  ];
  if (!staff && !workspace)
    lessons.push([
      "verification",
      "setup",
      "Verify your identity",
      "Open a verification case and attach your evidence. Submit when ready and check back for a verified decision.",
      async () =>
        (await call("P262")).items.some(
          (v) =>
            !v.firm_id &&
            v.verification_type === "IDENTITY" &&
            v.status === "VERIFIED",
        ),
    ]);
  if (me.account_type === "COMPANY_REPRESENTATIVE" && !workspace)
    lessons.push([
      "firm",
      "team",
      "Create your company",
      "Enter the registered details and select your new workspace. Company and personal progress are kept separately.",
      async () =>
        (await call("P144")).items.some(
          (m) => m.state === "ACTIVE" && !!m.firm_id,
        ),
    ]);
  if (workspace)
    lessons.push(
      [
        "kyb",
        "setup",
        "Confirm your business",
        "Check your company verification case and the requested registration evidence.",
        async () =>
          (await call("P262")).items.some(
            (v) =>
              v.firm_id === workspace &&
              v.verification_type === "BUSINESS" &&
              v.status === "VERIFIED",
          ),
      ],
      [
        "team",
        "team",
        "Check team access",
        "Check the member, role and dates before assigning any work. A link between accounts does not assign a company role.",
        async () =>
          (await call("P095", { path: { firm_id: workspace } })).items.some(
            (m) => m.account_id !== me.id && m.state === "ACTIVE",
          ),
      ],
    );
  lessons.push(
    [
      "profile",
      "setup",
      "Describe your practice",
      "Save your professional details, experience and languages in the selected workspace.",
      async () => !!(await call("P228", { query: firm })).id,
    ],
    [
      "services",
      "setup",
      "Publish a service",
      "Set a service region and capacity, then describe what your package includes and excludes. Review the terms before publication.",
      async () =>
        (await call("P155", { query: firm })).items.some(
          (p) => p.state === "PUBLISHED",
        ),
    ],
    [
      "pricing",
      "setup",
      "Price a package",
      "Open a published service, choose a region, billing interval and currency, then review and publish a price.",
      async () => {
        for (const p of (await call("P155", { query: firm })).items.filter(
          (p) => p.state === "PUBLISHED",
        )) {
          if (
            (await call("P171", { query: { package_id: p.id } })).items.some(
              (book) => book.state === "PUBLISHED",
            )
          )
            return true;
        }
        return false;
      },
    ],
    [
      "publication",
      "setup",
      "Go public",
      "Review the information shared with potential clients. You choose whether to publish or pause your profile.",
      async () => (await call("P228", { query: firm })).state === "PUBLISHED",
    ],
    [
      "appointment",
      "contracts",
      "Review an appointment",
      "Compare the property scope, quote and dates. You can decline or ask for a change before accepting.",
      async () =>
        (
          await call("P013", {
            query: {
              manager_owner_id: workspace || me.id,
              limit: 1,
              view: "WITH_AGREEMENT",
            },
          })
        ).items.some(
          (a) =>
            a.manager_owner_id === (workspace || me.id) && !!a.agreement_id,
        ),
    ],
    [
      "agreement",
      "contracts",
      "Review an agreement",
      "Open the current terms and check all fees and obligations. Accepting is a separate, explicit decision.",
      async () =>
        (
          await call("P002", {
            query: {
              manager_owner_id: workspace || me.id,
              limit: 1,
              view: "ACTIVE",
            },
          })
        ).items.some(
          (a) => (a.firm_id || "") === workspace && a.state === "ACTIVE",
        ),
    ],
    [
      "mandate",
      "portfolio",
      "Confirm authority",
      "An agreement alone does not grant access. Wait for a live mandate from the owner or business.",
      () => verifyPortfolio(workspace, true, staff),
    ],
    [
      "portfolio",
      "portfolio",
      "Check your portfolio",
      "Open an assignment to see its source and permissions. If you have no property yet, return after the first appointment.",
      () => verifyPortfolio(workspace, false, staff),
    ],
    [
      "work",
      "work",
      "Prepare for a visit",
      "Review the assignee, due date and checklist before travelling. On mobile, download permitted work before going offline.",
      () => verifyVisit(workspace, me.id, false),
    ],
    [
      "inspection",
      "work",
      "Record an inspection",
      "Start an assigned visit, record each checklist result and provide required evidence. Submit only when ready for review.",
      () => verifyVisit(workspace, me.id, true),
    ],
    [
      "maintenance",
      "portfolio",
      "Request maintenance",
      "Open a live property and choose Request maintenance if authorised. Check the command receipt before trying again.",
      async () =>
        (
          await call("P058", {
            query: {
              ...(workspace
                ? { firm_id: workspace }
                : { workspace: "PERSONAL" }),
              action: "MAINTENANCE_CREATE",
              outcome: "COMMITTED",
              view: "SUMMARY",
              limit: 1,
            },
          })
        ).items.some(
          (c) =>
            (c.firm_id || "") === workspace &&
            c.actor_account_id === me.id &&
            c.action === "MAINTENANCE_CREATE" &&
            c.state === "COMMITTED",
        ),
    ],
    [
      "report",
      "reports",
      "Check a submitted report",
      "Review report dates and freshness. A draft is not proof of submission.",
      () => verifyReport(workspace, me.id),
    ],
    [
      "earnings",
      "finance",
      "Understand your earnings",
      "Open Earnings and compare gross fees with commission and net earnings. Check the status for each currency.",
      async () => (await call("P068", { query: firm })).fees.length > 0,
    ],
    [
      "payout",
      "finance",
      "Request eligible earnings",
      "Check your verified wallet. Open a settled fee, refresh Payment and review the released amount and destination. A request still needs approval.",
      async () => (await call("P164", { query: firm })).items.length > 0,
    ],
    [
      "inbox",
      "inbox",
      "Check your receipts",
      "Review unconfirmed commands and synchronisation conflicts. Check for an existing outcome before trying again.",
    ],
    [
      "handover",
      "contracts",
      "Return access",
      "Review each handover item, resolve outstanding work and balances and return all keys before completion.",
      () => verifyReturn(workspace),
    ],
  );
  const requires: Record<string, string> = {
    team: "staff.manage",
    kyb: "firm.manage",
    inspection: "inspection.perform",
    maintenance: "maintenance.coordinate",
    payout: "firm.manage",
    profile: "firm.manage",
    pricing: "firm.manage",
    services: "firm.manage",
    publication: "firm.manage",
  };
  const steps = lessons.filter(
    ([key, area]) =>
      allowed.includes(area) && (!requires[key] || can(requires[key])),
  );
  const [feedback, note] = useState("");
  const [checking, check] = useState(false);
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
    visible && g?.hints
      ? (steps.find((s) => s[0] === g.position) || steps[0])[1]
      : "";
  useEffect(() => {
    if (!highlight) return;
    const elements = document.querySelectorAll(
      '[data-area="' + highlight + '"]',
    );
    elements.forEach((el) => el.classList.add("hint-target"));
    return () => elements.forEach((el) => el.classList.remove("hint-target"));
  }, [highlight, area]);
  const currentLesson = steps.find((s) => s[0] === g?.position) || steps[0];
  const canFocus = useSpotlight(
    visible && g?.hints && currentLesson[1] === area ? currentLesson[0] : "",
  );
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
    verified = false,
    reset = false,
    hints?: boolean,
  ) {
    if (!g || busy) return;
    note("");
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
          hints: hints ?? g.hints,
          position,
          status,
          skipped: reset
            ? []
            : [
                ...new Set([...(g.skipped || []), ...(skip ? [step[0]] : [])]),
              ].filter((v) => !verified || v !== step[0]),
          completed: reset
            ? []
            : [
                ...new Set([
                  ...(g.completed || []),
                  ...(verified ? [step[0]] : []),
                ]),
              ].filter((v) => !skip || v !== step[0]),
          modules: reset
            ? []
            : [
                ...new Set([
                  ...(g.modules || []),
                  ...(verified ? [step[0]] : []),
                ]),
              ].filter((v) => !skip || v !== step[0]),
        },
      });
      save(result);
      show(status === "ACTIVE");
      close(status !== "ACTIVE");
      if (status === "ACTIVE" && !verified && hints === undefined)
        go(steps[next][1]);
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
      <p id="guide-instruction">{step[3]}</p>
      <div className="actions">
        {step[1] === area && g.hints && canFocus && (
          <button
            type="button"
            className="secondary"
            onClick={() => {
              note("");
              if (!focusLesson(step[0]))
                note(
                  "Return to the module overview or open the related record to see this step.",
                );
            }}
          >
            Show me where
          </button>
        )}
        <HelpCentre
          disabled={busy || checking}
          lessons={steps.map(([key, target, title, body]) => ({
            key,
            title,
            body,
            current: target === area,
          }))}
          select={(n) => move(n, "ACTIVE")}
        />
        <label className="hintPreference">
          <input
            type="checkbox"
            checked={g.hints}
            disabled={busy || checking}
            onChange={(e) =>
              move(i, "ACTIVE", false, false, false, e.target.checked)
            }
          />{" "}
          Highlight controls
        </label>
      </div>
      {feedback && <p role="status">{feedback}</p>}
      <details>
        <summary>
          Guide checklist ·{" "}
          {steps.filter((s) => g.completed?.includes(s[0])).length} verified
        </summary>
        {steps.map(([k, , title, , verify], n) => (
          <button
            className="line"
            key={k}
            disabled={busy || checking}
            onClick={() => move(n, "ACTIVE")}
          >
            {title}
            <em>
              {g.completed?.includes(k)
                ? "Verified"
                : g.skipped?.includes(k)
                  ? "Skipped"
                  : verify
                    ? "Check progress"
                    : "Guide"}
            </em>
          </button>
        ))}
        <button
          disabled={busy}
          onClick={() => {
            if (
              confirm("Clear this workspace’s guide history and start again?")
            )
              move(0, "ACTIVE", false, false, true);
          }}
        >
          Reset walkthrough
        </button>
      </details>
      {step[4] && step[1] === area && (
        <button
          disabled={checking || busy}
          onClick={async () => {
            const verify = step[4];
            if (!verify) return;
            check(true);
            note("");
            try {
              if (await verify()) await move(i, "ACTIVE", false, true);
              else
                note(
                  "This step isn’t confirmed yet. You can continue and check back later.",
                );
            } catch (e) {
              note(
                e instanceof Problem && e.status === 404
                  ? "No completed record yet."
                  : message(e),
              );
            } finally {
              check(false);
            }
          }}
        >
          {checking ? "Checking…" : "Check my progress"}
        </button>
      )}
      {error && <p role="alert">{error}</p>}
      <div className="actions">
        <button
          disabled={busy || checking || i === 0}
          onClick={() => move(i - 1, "ACTIVE")}
        >
          Back
        </button>
        <button
          className="primary"
          disabled={busy || checking}
          onClick={() =>
            step[1] !== area
              ? go(step[1])
              : move(i + 1, i + 1 === steps.length ? "COMPLETE" : "ACTIVE")
          }
        >
          {step[1] !== area
            ? "Open " + nav[step[1]][0]
            : i + 1 === steps.length
              ? "Finish tour"
              : "Next"}
        </button>
        <button
          disabled={busy || checking}
          onClick={() => move((i + 1) % steps.length, "ACTIVE", true)}
        >
          Skip step
        </button>
        <button disabled={busy || checking} onClick={() => move(i, "DEFERRED")}>
          Remind me later
        </button>
        <button
          disabled={busy || checking}
          onClick={() => move(i, "EXITED", true)}
        >
          Skip tour
        </button>
      </div>
    </section>
  );
}
type HomeProps = {
  epoch: number;
  go: Go;
  me: Me;
  workspace: string;
  finance: boolean;
};
function Home(props: HomeProps) {
  const pref = useRead(
    "P288",
    { query: { firm_id: props.workspace || undefined } },
    props.epoch,
  );
  const [saved, set] = useState<typeof defaults>();
  if (!pref.data && !pref.error) return <Loading {...pref} />;
  const layout = saved ?? normalize(pref.data);
  return (
    <>
      {pref.error && (
        <p role="status">
          Dashboard settings are unavailable.{" "}
          <button onClick={pref.retry}>Reload settings</button>
        </p>
      )}
      {saved && <p role="status">Dashboard saved for this workspace.</p>}
      <Dashboard
        key={props.workspace}
        {...props}
        layout={layout}
        change={pref.data ? set : undefined}
      />
    </>
  );
}
function Dashboard({
  epoch,
  go,
  me,
  workspace,
  finance,
  layout,
  change,
}: HomeProps & {
  layout: typeof defaults;
  change?: (v: typeof defaults) => void;
}) {
  const [day, pick] = useState(""),
    [view, set] = useState("Agenda"),
    [schedule, move] = useState<{ scope: string; history: string[] }>({
      scope: "",
      history: [],
    });
  const start = day ? new Date(day + "T00:00:00") : new Date();
  start.setHours(0, 0, 0, 0);
  const end = new Date(start);
  end.setDate(end.getDate() + (view === "Day" ? 1 : 7));
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  const scopeKey = [
    epoch,
    workspace,
    start.getTime(),
    end.getTime(),
    view,
    zone,
  ].join("/");
  const history = scopeKey === schedule.scope ? schedule.history : [];
  const d = useRead(
    "P056",
    {
      query: {
        firm_id: workspace || undefined,
        from: start.toISOString(),
        to: end.toISOString(),
        calendar_zone: zone,
        calendar_limit: 20,
        calendar_after: history.at(-1),
      },
    },
    epoch,
  );

  const [days, range] = useState(layout.days),
    [compare, comparison] = useState(!!layout.compare);
  const [windowEnd, stamp] = useState(Date.now);
  const span = days * 86400000;
  const periodQuery = (end: number) => ({
    query: {
      firm_id: workspace || undefined,
      from: new Date(end - span + 1).toISOString(),
      to: new Date(end).toISOString(),
    },
  });
  const performance = useRead("P166", periodQuery(windowEnd), epoch, finance);
  const previous = useRead(
    "P166",
    periodQuery(windowEnd - span),
    epoch,
    finance && compare,
  );
  const display = (m: {
    unit: string;
    value: number | null;
    status: string;
  }) =>
    m.status !== "MEASURED" || m.value == null
      ? "Unavailable"
      : m.unit === "ratio"
        ? new Intl.NumberFormat(undefined, {
            style: "percent",
            maximumFractionDigits: 2,
          }).format(m.value)
        : new Intl.NumberFormat(undefined, { maximumFractionDigits: 2 }).format(
            m.value,
          ) +
          " " +
          m.unit;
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
  const sections: Record<string, ReactNode> = {
    SCHEDULE: (
      <section key="SCHEDULE">
        <div className="row">
          <h2>
            <CalendarDays />
            Schedule
          </h2>
          <div className="actions">
            <input
              type="date"
              data-guide="schedule"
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
              const key = [
                d.getFullYear(),
                String(d.getMonth() + 1).padStart(2, "0"),
                String(d.getDate()).padStart(2, "0"),
              ].join("-");
              const count = a.calendar_days
                ? (a.calendar_days[key] ?? 0)
                : a.calendar.filter(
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
        {(history.length > 0 || a.calendar_next) && (
          <nav aria-label="Schedule pages" className="actions">
            <button
              disabled={!history.length}
              onClick={() =>
                move({ scope: scopeKey, history: history.slice(0, -1) })
              }
            >
              Earlier visits
            </button>
            <span aria-live="polite">
              Page {history.length + 1} ·{" "}
              {Object.values(a.calendar_days ?? {}).reduce(
                (sum, n) => sum + n,
                0,
              )}{" "}
              scheduled
            </span>
            <button
              disabled={!a.calendar_next}
              onClick={() => {
                if (a.calendar_next)
                  move({
                    scope: scopeKey,
                    history: [...history, a.calendar_next],
                  });
              }}
            >
              Later visits
            </button>
          </nav>
        )}
        <button className="link" onClick={() => go("work")}>
          Open work queue <ArrowRight />
        </button>
      </section>
    ),
    MANDATES: (
      <section key="MANDATES">
        <h2>
          <Building2 />
          Mandate health
        </h2>
        <Bars
          items={{
            Fresh: a.mandates.fresh,
            Stale: a.mandates.stale,
            "Not live": a.mandates.not_live,
          }}
          go={(s) => go("portfolio?" + s.toUpperCase().replace(" ", "_"))}
        />
        <p>
          Freshness reflects the last source check. Permission is checked again
          for each action.
        </p>
      </section>
    ),
    TASKS: (
      <ActivityPanel key="TASKS" data={a.activity} go={go}>
        <h2>Tasks by state</h2>
        <Bars items={a.tasks.by_state} go={(s) => go("work?" + s)} />
      </ActivityPanel>
    ),
    WORKLOAD: (
      <section key="WORKLOAD">
        <h2>Open work by assignee</h2>
        <Bars
          items={{
            ...a.workload,
            ...(a.unassigned_open > 0 ? { unassigned: a.unassigned_open } : {}),
          }}
          go={(s) => go("work?" + s)}
          names={(id) =>
            id === "unassigned"
              ? "Unassigned"
              : id === me.id
                ? "You"
                : a.workload_labels?.[id] || "Member · " + id.slice(-6)
          }
        />
      </section>
    ),
    PERFORMANCE: finance && (
      <section key="PERFORMANCE">
        <h2>{workspace ? "Firm" : "Personal"} performance</h2>
        <div className="actions">
          <label>
            Performance period
            <select
              value={days}
              onChange={(e) => {
                range(Number(e.target.value));
                stamp(Date.now());
              }}
            >
              {[7, 30, 90, 365].map((n) => (
                <option key={n} value={n}>
                  Last {n} days
                </option>
              ))}
            </select>
          </label>
          <label>
            <input
              type="checkbox"
              checked={compare}
              onChange={(e) => comparison(e.target.checked)}
            />
            Compare previous period
          </label>
        </div>
        {performance.data ? (
          <>
            <small>
              {date(performance.data.period.from)} –{" "}
              {date(performance.data.period.to)}
            </small>
            {compare &&
              (previous.data ? (
                <p>
                  Previous · {date(previous.data.period.from)} –{" "}
                  {date(previous.data.period.to)}
                </p>
              ) : (
                <Loading {...previous} />
              ))}
            {performance.data.metrics.map((m) => {
              const current = m.key === "capacity";
              const prior =
                !current && compare
                  ? previous.data?.metrics.find(
                      (v) => v.key === m.key && v.unit === m.unit,
                    )
                  : undefined;
              return (
                <details key={m.key}>
                  <summary>
                    {label(m.key)}
                    {current ? " · Now" : ""} <b>{display(m)}</b>
                    {m.unit === "ratio" &&
                      m.status === "MEASURED" &&
                      m.value != null &&
                      m.value >= 0 &&
                      m.value <= 1 && (
                        <meter
                          aria-label={label(m.key)}
                          value={m.value}
                          min={0}
                          max={1}
                        />
                      )}
                    {prior && <small>Previous · {display(prior)}</small>}
                  </summary>
                  <p>
                    {m.definition} · {m.source} · {m.sample_size} observations.{" "}
                    {m.note}
                  </p>
                  {m.numerator != null && m.denominator != null && (
                    <p>
                      {m.numerator} of {m.denominator}
                    </p>
                  )}
                  {prior && <p>Previous sample · {prior.sample_size}</p>}
                  {m.key === "maintenance_resolution" &&
                    Object.entries(m.breakdown || {}).map(([k, v]) => {
                      const entry = v as {
                        median_hours: number;
                        count: number;
                      };
                      return entry &&
                        Number.isFinite(entry.median_hours) &&
                        Number.isSafeInteger(entry.count) ? (
                        <p key={k}>
                          {label(k)} · {entry.median_hours.toFixed(1)} hours ·{" "}
                          {entry.count} completed
                        </p>
                      ) : null;
                    })}
                </details>
              );
            })}
          </>
        ) : (
          <Loading {...performance} />
        )}
      </section>
    ),
    EARNINGS: finance && (
      <section key="EARNINGS">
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
    ),
  };
  return (
    <>
      <div className="heading">
        <div>
          <small>{workspace ? "Company workspace" : "All visible work"}</small>
          <h1>Today, {me.display_name.split(" ")[0]}</h1>
        </div>
        <span>Updated {date(a.generated_at)}</span>
      </div>
      {(alerts > 0 || a.mandates.stale > 0) && (
        <div className="attention" role="group" aria-label="Needs attention">
          {alerts > 0 && (
            <button onClick={() => go("inbox?pending")}>
              <TriangleAlert aria-hidden="true" />
              <span>{alerts} awaiting confirmation</span>
              <ArrowRight aria-hidden="true" />
            </button>
          )}
          {a.mandates.stale > 0 && (
            <button onClick={() => go("portfolio?STALE")}>
              <RefreshCw aria-hidden="true" />
              <span>
                {a.mandates.stale}{" "}
                {a.mandates.stale === 1 ? "mandate needs" : "mandates need"} an
                authority refresh
              </span>
              <ArrowRight aria-hidden="true" />
            </button>
          )}
        </div>
      )}
      {change && (
        <Preferences
          key={layout.revision}
          initial={layout}
          firm={workspace}
          finance={finance}
          saved={(next) => {
            range(next.days);
            comparison(!!next.compare);
            change(next);
          }}
        />
      )}
      <div className="kpis">
        {metrics.map(([name, value, path, Icon]) => (
          <button
            key={name}
            onClick={() => go(path)}
            className={
              path === "work?overdue" && value > 0 ? "late" : undefined
            }
          >
            <Icon aria-hidden="true" />
            <span>{name}</span>
            <strong>{value}</strong>
            <ChevronRight />
          </button>
        ))}
      </div>
      <div className={layout.density === "COMPACT" ? "grid dense" : "grid"}>
        {layout.sections.map((k) => sections[k])}
      </div>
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
