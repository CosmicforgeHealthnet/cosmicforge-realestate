import { useEffect, useRef, useState, type ReactNode } from "react";
import { createRoot } from "react-dom/client";
import {
  House,
  Building2,
  ClipboardList,
  Inbox,
  CalendarDays,
  KeyRound,
  BriefcaseBusiness,
  Users,
  Wallet,
  Files,
  Settings,
  HardHat,
  Hotel,
  Landmark,
  Store,
  ArrowUpRight,
  ArrowRight,
  Plus,
  ChevronRight,
  Check,
  Search,
  Bell,
  Moon,
  Sun,
  PanelLeft,
  Ellipsis,
  Clock3,
  ShieldCheck,
  RefreshCw,
  SlidersHorizontal,
  MapPin,
  CircleHelp,
  LogOut,
  X,
  ChevronDown,
  TriangleAlert,
  CheckCircle2,
  Camera,
  WifiOff,
  Cloud,
  Undo2,
  ArrowLeft,
  Bookmark,
  FileText,
  type LucideIcon,
} from "lucide-react";
import { Facade } from "./Facade";
import data from "../../preview/scenarios.json";
import "./style.css";

const { places, modules } = data;
type Item = (typeof data.records)[number] & {
  history?: string[];
  saved?: boolean;
  notes?: string;
  responses?: Record<string, string>;
};
type Place = (typeof places)[number];
const icons: Record<string, LucideIcon> = {
  home: House,
  portfolio: Building2,
  work: ClipboardList,
  inbox: Inbox,
  appointments: CalendarDays,
  market: Store,
  repair: HardHat,
  experts: Landmark,
  stays: Hotel,
  trust: KeyRound,
  finance: Wallet,
  reports: Files,
  team: Users,
  practice: BriefcaseBusiness,
  settings: Settings,
};
const roles = [
  "Independent",
  "Company lead",
  "Branch manager",
  "Field officer",
  "Getting started",
];
const names = [
  "Ada Okafor",
  "Ada Okafor",
  "Kemi Bello",
  "Tomi Adeyemi",
  "Nora Musa",
];
const visit = (n: number) => new Date(Date.now() + n * 86400000 + 3600000);
const day = (
  n: number,
  options: Intl.DateTimeFormatOptions = {
    weekday: "short",
    day: "numeric",
    month: "short",
  },
) => visit(n).toLocaleDateString("en-GB", { ...options, timeZone: "UTC" });
const cash = (n: number) =>
  new Intl.NumberFormat("en-NG", {
    style: "currency",
    currency: "NGN",
    maximumFractionDigits: 0,
  }).format(n / 100);
const avatar = (name: string) =>
  name
    .split(" ")
    .map((s) => s[0])
    .join("")
    .slice(0, 2);
const step = (r: Item) => r.flow[0];
const tag = (s: string) =>
  /pending|due|invited|draft|stale|open|waiting|needed|review|submitted|offered/i.test(
    s,
  )
    ? "warm"
    : /overdue|conflict|disputed|urgent|unconfirmed|compromised|missing/i.test(
          s,
        )
      ? "red"
      : "";
const offset = (item: Item) => Number(item.detail.match(/^\+(\d+)/)?.[1] || 0);
const drafts: Record<string, string[]> = data.drafts;
const choices: Record<string, Record<string, string[]>> = data.choices;
const flows: Record<string, string> = {
  work: "Create task",
  inbox: "New conversation",
  appointments: "Prepare quote",
  market: "Create listing",
  repair: "Request maintenance",
  experts: "Request professional",
  stays: "New reservation",
  trust: "Log incident",
  finance: "Request extra fee",
  reports: "Create report",
  team: "Invite employee",
  practice: "Create package",
};
const lessonList = [
  ["settings", "Review sign-in details"],
  ["practice", "Verify your identity"],
  ["practice", "Set up your professional profile"],
  ["practice", "Register a company"],
  ["practice", "Verify your business"],
  ["team", "Invite your team"],
  ["practice", "Set up services"],
  ["practice", "Preview pricing"],
  ["practice", "Publish your profile"],
  ["appointments", "Review an appointment"],
  ["appointments", "Check the agreement"],
  ["appointments", "Confirm scope"],
  ["portfolio", "Explore your portfolio"],
  ["work", "Complete an inspection"],
  ["repair", "Arrange a repair"],
  ["reports", "Prepare a report"],
  ["finance", "Review earnings"],
  ["finance", "Check payout eligibility"],
  ["trust", "Complete handover"],
];
const related: Record<string, string[]> = {
  Residential: ["market", "repair", "experts", "trust"],
  Commercial: ["market", "repair", "experts", "trust"],
  Hospitality: ["stays", "repair", "trust"],
  "Short let": ["stays", "repair", "trust"],
  Land: ["market", "experts", "work"],
};
function Dialog({
  title,
  close,
  children,
  wide = false,
}: {
  title: string;
  close: () => void;
  children: ReactNode;
  wide?: boolean;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const el = ref.current!;
    el.showModal();
    return () => el.close();
  }, []);
  return (
    <dialog
      className={wide ? "wide" : ""}
      ref={ref}
      onCancel={(e) => {
        e.preventDefault();
        close();
      }}
      aria-label={title}
    >
      <div className="dialogHead">
        <strong>{title}</strong>
        <button className="icon" aria-label="Close" onClick={close}>
          <X />
        </button>
      </div>
      <div className="dialogBody">{children}</div>
    </dialog>
  );
}
function Status({ text }: { text: string }) {
  return <span className={"badge " + tag(text)}>{text}</span>;
}
function App() {
  const [role, setRole] = useState(0),
    [dark, theme] = useState(
      matchMedia("(prefers-color-scheme: dark)").matches,
    ),
    [compact, shrink] = useState(false);
  const [panel, setPanel] = useState(""),
    [page, setPage] = useState("home"),
    [filter, pick] = useState("All"),
    [at, setAt] = useState(-1),
    [query, search] = useState(""),
    [focus, select] = useState("");
  const [pool, save] = useState<Item[]>(data.records),
    [properties, replace] = useState(places),
    [note, notify] = useState(""),
    [section, change] = useState("Overview"),
    [when, schedule] = useState(0),
    [mode, calendar] = useState("Day");
  const [guide, teach] = useState(-1),
    [done, learn] = useState<number[]>([]),
    [offline, toggleOffline] = useState(false),
    [widgets, show] = useState([
      "Schedule",
      "Next actions",
      "Portfolio health",
      "Task activity",
      "Earnings",
    ]),
    [signed, sign] = useState(true);
  const [collapsed, fold] = useState(false),
    [updated, refresh] = useState(Date.now()),
    [period, range] = useState(7);
  const field = role === 3,
    company = role === 1 || role === 2,
    newUser = role === 4;
  const accessible = modules.filter((m) =>
    field
      ? [
          "home",
          "portfolio",
          "work",
          "inbox",
          "repair",
          "trust",
          "reports",
          "settings",
        ].includes(m.id)
      : newUser
        ? ["home", "practice", "settings", "team", "inbox"].includes(m.id)
        : role === 2
          ? !["finance", "practice"].includes(m.id)
          : company || m.id !== "team",
  );
  const allowed = (key: string) => accessible.some((m) => m.id === key);
  const tasks = pool.filter(
    (x) => !newUser && x.module === "work" && (!field || x.person === "Tomi"),
  );
  const units = properties.filter(
    (p) => !newUser && (!field || tasks.some((t) => t.place === p.index)),
  );
  const items = pool.filter(
    (r) =>
      allowed(r.module) &&
      (!field || r.module === "settings" || r.person === "Tomi") &&
      (!newUser ||
        ["practice", "settings"].includes(r.module) ||
        !data.records.some((x) => x.id === r.id)),
  );
  const profile = items.find(
    (x) => x.module === "practice" && x.category === "Profile",
  );
  const list = items.filter(
    (r) => r.module === page && (at === -1 || r.place === at),
  );
  const categories = Array.from(new Set(list.map((r) => r.category)));
  const searchMatches = (...s: string[]) =>
    s.join(" ").toLowerCase().includes(query.trim().toLowerCase());
  const results = list.filter(
    (r) =>
      (filter === "All" ||
        [r.category, r.status].includes(filter) ||
        (filter === "Saved" && r.saved)) &&
      searchMatches(
        r.title,
        r.detail,
        r.person,
        r.status,
        r.category,
        r.id,
        units.find((p) => p.index === r.place)?.name || "",
      ),
  );
  const chosen = items.find((r) => r.id === focus);
  const prop = units.find((p) => p.index === at);
  const current = modules.find((m) => m.id === page)!;
  const launch = (name: string) => {
    search("");
    setPanel(name);
  };
  const dismiss = () => {
    setPanel("");
    search("");
  };
  function go(target: string, tab = "All", place = -1) {
    setPage(target);
    pick(tab);
    setAt(place);
    dismiss();
    select("");
    change("Overview");
    window.scrollTo(0, 0);
  }
  const detail = (r: Item) => {
    select(r.id);
    setPanel("record");
  };
  const open = (p: Place) => go("portfolio", "All", p.index);
  const lessons = lessonList.filter(
    ([key], i) =>
      allowed(key) && ([3, 4, 5].includes(i) ? company || newUser : true),
  );
  const tell = (text: string) => {
    notify(text);
  };
  useEffect(() => {
    if (!note) return;
    const t = setTimeout(() => notify(""), 3500);
    return () => clearTimeout(t);
  }, [note]);
  useEffect(() => {
    document.documentElement.dataset.theme = dark ? "dark" : "light";
  }, [dark]);
  useEffect(() => {
    document.title = current.name + " · Ownesto preview";
  }, [current]);
  const actions = flows[page];
  const agenda = tasks
    .filter((t) => offset(t) === when)
    .sort((a, b) => a.detail.localeCompare(b.detail));
  const pending = items.filter(
    (r) => r.module === "inbox" && r.status === "Pending",
  );
  const conflicts = items.filter(
    (r) => r.module === "inbox" && r.status === "Conflict",
  );
  const late = tasks.filter((t) => t.status === "Overdue");
  const uncertain = items.filter((r) => r.status === "Unconfirmed");
  const stale = units.filter((p) => p.status === "Stale");
  const user = names[role];
  const row = (r: Item, short = false) => {
    const Icon = icons[r.module];
    return (
      <button key={r.id} className="row" onClick={() => detail(r)}>
        {short && r.module === "work" ? (
          <time>{r.detail.split(" ").at(-1)}</time>
        ) : (
          <i>
            <Icon />
          </i>
        )}
        <span className="grow">
          <b>{r.title}</b>
          <small>
            {r.place >= 0 ? properties[r.place].name + " · " : ""}
            {short ? r.category : r.detail}
          </small>
        </span>
        <Status text={r.status} />
        <ChevronRight className="arrow" />
      </button>
    );
  };
  const tabs = (
    values: string[],
    active: string,
    pick: (v: string) => void,
  ) => (
    <div className="tabs">
      {values.map((v) => (
        <button key={v} aria-pressed={active === v} onClick={() => pick(v)}>
          {v}
        </button>
      ))}
    </div>
  );

  function nav(m: (typeof modules)[number]) {
    const Icon = icons[m.id];
    return (
      <button
        key={m.id}
        title={m.name}
        aria-current={page === m.id ? "page" : undefined}
        onClick={() => go(m.id)}
      >
        <Icon />
        <span>{m.name}</span>
        {m.id === "inbox" && !!pending.length && <em>{pending.length}</em>}
      </button>
    );
  }
  const navigation = accessible.map((m, i) => (
    <div key={m.id}>
      {accessible[i - 1]?.group !== m.group && <small>{m.group}</small>}
      {nav(m)}
    </div>
  ));
  function switchRole(index: number) {
    setRole(index);
    teach(-1);
    learn([]);
    toggleOffline(false);
    save(
      data.records.map((r) =>
        r.module === "settings"
          ? {
              ...r,
              person: names[index].split(" ")[0],
              detail: r.detail
                .replace(names[0], names[index])
                .replace("AD8M3L72", data.accountIds[index])
                .replace("ad••", names[index].slice(0, 2).toLowerCase() + "••"),
            }
          : r,
      ),
    );
    replace(places);
    schedule(0);
    go("home");
    sign(true);
    tell("Opened " + roles[index] + " sample workspace");
  }
  const create = (key = page) => {
    if (offline || !allowed(key) || (field && key !== "work")) return;
    select(key);
    launch("create");
  };
  const guideStart = (i: number) => {
    teach(i);
    go(lessons[i][0]);
  };
  const guideMenu = (
    <>
      <h2>Explore at your pace</h2>
      <p>
        {done.length} of {lessons.length} lessons reviewed in this preview. A
        review does not grant access or verify an account.
      </p>
      <progress value={done.length} max={lessons.length} />
      {lessons.map(([key, title], i) => (
        <button key={title} className="row" onClick={() => guideStart(i)}>
          <i>{done.includes(i) ? <Check /> : i + 1}</i>
          <span className="grow">{title}</span>
          <ChevronRight />
        </button>
      ))}
      <button
        className="link"
        onClick={() => {
          learn([]);
          guideStart(0);
        }}
      >
        Replay from start
      </button>
    </>
  );
  const placeTile = (p: Place) => (
    <button className="place" key={p.name} onClick={() => open(p)}>
      <Facade id={p.index} />
      <div>
        <div className="between">
          <b>{p.name}</b>
          <Status text={p.status} />
        </div>
        <small>{p.address}</small>
        <div className="between">
          <span>{p.units}</span>
          <span>{p.source} mandate</span>
        </div>
      </div>
    </button>
  );
  const summary = (
    name: string,
    value: string | number,
    Icon: LucideIcon,
    fn: () => void,
    emphasis = false,
  ) => (
    <button key={name} onClick={fn} className={emphasis ? "featured" : ""}>
      <div className="between">
        <Icon />
        <ArrowUpRight />
      </div>
      <strong>{value}</strong>
      <span>{name}</span>
    </button>
  );
  const empty = (text: string, action: string, fn: () => void) => (
    <div className="empty">
      <CheckCircle2 />
      <h3>{text}</h3>
      <button className="link" onClick={fn}>
        {action}
        <ArrowRight />
      </button>
    </div>
  );
  const deck = (title: string, content: ReactNode, control?: ReactNode) => (
    <section key={title}>
      <div className="between">
        <h2>{title}</h2>
        {control}
      </div>
      {content}
    </section>
  );
  const week = (
    <div className="week">
      {Array.from({ length: 7 }, (_, i) => (
        <button key={i} aria-pressed={when === i} onClick={() => schedule(i)}>
          <small>{day(i, { weekday: "short" }).slice(0, 2)}</small>
          <b>{day(i, { day: "2-digit" })}</b>
          <span>{tasks.some((t) => offset(t) === i) ? "•" : ""}</span>
        </button>
      ))}
    </div>
  );
  const scheduleBlock = deck(
    "Schedule",
    <>
      {mode !== "Agenda" && week}
      <div className="between">
        <small>
          {mode === "Agenda"
            ? "Next seven days"
            : day(when, {
                weekday: "long",
                day: "numeric",
                month: "long",
              })}{" "}
          · Lagos
        </small>
        {mode === "Week" && <small>{agenda.length} visits</small>}
      </div>
      {(mode === "Agenda" ? tasks : agenda).map((t) => (
        <div key={t.id}>
          {mode === "Agenda" && <small>{day(offset(t))}</small>}
          {row(t, true)}
        </div>
      ))}
      {!agenda.length &&
        mode !== "Agenda" &&
        empty("No visits scheduled", "Back to today", () => schedule(0))}
      <button className="link" onClick={() => go("work")}>
        Open work queue
        <ArrowRight />
      </button>
    </>,
    <select
      aria-label="Schedule view"
      value={mode}
      onChange={(e) => calendar(e.target.value)}
    >
      {["Day", "Week", "Agenda"].map((s) => (
        <option key={s}>{s}</option>
      ))}
    </select>,
  );
  const trend = deck(
    "Task activity",
    <>
      <div className="between">
        <p>Completed visits · {period} days</p>
        <strong>{period === 7 ? 24 : 105}</strong>
      </div>
      <div className="chart">
        {(period === 7 ? [2, 5, 4, 3, 7, 2, 1] : [28, 21, 32, 24]).map(
          (v, i) => (
            <button
              key={i}
              onClick={() => {
                select(String(i));
                launch("trend");
              }}
            >
              <b>{v}</b>
              <i style={{ height: (period === 7 ? 14 : 3) * v + "px" }} />
              <small>
                {period === 7
                  ? day(i - 6, { weekday: "short" })
                  : "W" + (i + 1)}
              </small>
            </button>
          ),
        )}
      </div>
    </>,
    <select
      aria-label="Activity period"
      value={period}
      onChange={(e) => range(+e.target.value)}
    >
      <option value="7">7 days</option>
      <option value="28">28 days</option>
    </select>,
  );
  const health = deck(
    "Portfolio health",
    <>
      <div className="ringWrap">
        <div
          className="ring"
          style={{
            background:
              "conic-gradient(var(--pine) " +
              (units.filter((p) => p.status === "Fresh").length /
                Math.max(units.length, 1)) *
                100 +
              "%,var(--ochre) 0)",
          }}
        >
          <b>{units.length}</b>
        </div>
        <div className="grow">
          {["Fresh", "Stale", "Handover"].map((s) => (
            <button key={s} onClick={() => go("portfolio", s)} className="bar">
              {s}
              <b>{units.filter((p) => p.status === s).length}</b>
              <ChevronRight />
            </button>
          ))}
        </div>
      </div>
      <small>Based on the latest source check</small>
    </>,
  );
  const payoutRequested = items.some(
    (r) => r.module === "finance" && r.history?.includes("Request payout"),
  );
  const released = cash(payoutRequested ? 0 : 54000000);
  const pendingCash = cash(32000000 + (payoutRequested ? 54000000 : 0));
  const earnings = deck(
    "Earnings",
    <>
      <small>Available · NGN</small>
      <h2 className="amount">{released}</h2>
      <div className="bar">
        Pending payout <b>{pendingCash}</b>
      </div>
      <button className="link" onClick={() => go("finance", "Fees")}>
        View fee statements
        <ArrowRight />
      </button>
    </>,
  );
  const panels: Record<string, ReactNode> = {
    Schedule: scheduleBlock,
    "Next actions": deck(
      field ? "My priorities" : "Next actions",
      <>
        {[...pending, ...late, ...tasks.filter((t) => t.status === "Scheduled")]
          .slice(0, 4)
          .map((r) => row(r, true))}
        <button className="link" onClick={() => go("inbox")}>
          Review inbox
          <ArrowRight />
        </button>
      </>,
    ),
    "Portfolio health": health,
    "Task activity": trend,
    Earnings: allowed("finance") ? earnings : null,
  };

  const home = newUser ? (
    <div className="split">
      <section>
        <Facade id={0} />
        <h2>Start your practice</h2>
        <p>
          Choose your profile, confirm your contact details and prepare your
          first service package.
        </p>
        <button className="primary" onClick={() => guideStart(0)}>
          Show me where
          <ArrowRight />
        </button>
      </section>
      {deck(
        "Setup checklist",
        items.filter((i) => i.module === "practice").map((r) => row(r, true)),
      )}
    </div>
  ) : (
    <>
      {(uncertain.length > 0 || stale.length > 0 || conflicts.length > 0) && (
        <div className="alert">
          {uncertain.map((r) => (
            <button key={r.id} onClick={() => detail(r)}>
              <TriangleAlert />
              <span>Check a work order receipt</span>
              <ArrowRight />
            </button>
          ))}
          {stale.length > 0 && (
            <button onClick={() => open(stale[0])}>
              <RefreshCw />
              <span>{stale[0].name} needs an authority check</span>
              <ArrowRight />
            </button>
          )}
          {conflicts.length > 0 && (
            <button onClick={() => detail(conflicts[0])}>
              <Cloud />
              <span>Resolve a sync conflict</span>
              <ArrowRight />
            </button>
          )}
        </div>
      )}
      <div className="stats">
        {summary(
          "Mandates",
          units.length,
          Building2,
          () => go("portfolio"),
          true,
        )}
        {summary("Overdue tasks", late.length, Clock3, () =>
          go("work", "Overdue"),
        )}
        {summary("Approvals", pending.length, ShieldCheck, () =>
          go("inbox", "Pending"),
        )}
        {summary("Sync issues", conflicts.length, RefreshCw, () =>
          go("inbox", "Conflict"),
        )}
      </div>
      <div className="strip">
        {["work", "repair", "reports", "team", "experts"]
          .filter((k) => allowed(k) && (!field || k === "work"))
          .map((key) => (
            <button
              key={key}
              disabled={offline || (field && key !== "work")}
              onClick={() => create(key)}
            >
              <Plus />
              {flows[key]}
            </button>
          ))}
      </div>
      <div className="split">{widgets.map((key) => panels[key])}</div>
    </>
  );
  const portfolio = prop ? (
    <>
      <button className="link" onClick={() => go("portfolio")}>
        <ArrowLeft />
        All properties
      </button>
      <section className="hero">
        <Facade id={prop.index} />
        <div>
          <div className="between">
            <span className="eyebrow">{prop.type}</span>
            <Status text={prop.status} />
          </div>
          <h2 className="display">{prop.name}</h2>
          <p>{prop.address}</p>
          <p>
            {prop.owner} · {prop.units}
          </p>
          <b>{prop.scope}</b>
        </div>
      </section>
      {tabs(["Overview", "Mandate", "Documents", "History"], section, change)}
      {section === "Mandate" || prop.status === "Stale" ? (
        deck(
          "Management authority",
          <>
            <p>
              {prop.source} appointment · {prop.owner}
            </p>
            <p>
              {prop.scope} · {prop.status}
            </p>
            <p>
              Review the mandate before committing work. Authority is checked at
              the source.
            </p>
            <button
              disabled={offline}
              className="primary"
              onClick={() => {
                replace(
                  properties.map((p) =>
                    p.index === at && p.status === "Stale"
                      ? { ...p, status: "Fresh" }
                      : p,
                  ),
                );
                tell("Sample source checked");
              }}
            >
              <RefreshCw />
              Refresh authority
            </button>
          </>,
        )
      ) : section === "Documents" ? (
        deck(
          "Property documents",
          [
            "Appointment agreement",
            "Inspection schedule",
            "Access register",
          ].map((title) => (
            <button
              key={title}
              className="row"
              onClick={() => {
                select(title);
                launch("document");
              }}
            >
              <FileText />
              <span className="grow">{title}</span>
              <ChevronRight />
            </button>
          )),
        )
      ) : section === "History" ? (
        deck(
          "Recent activity",
          items.filter((r) => r.place === at).map((r) => row(r)),
        )
      ) : (
        <>
          <div className="strip">
            {(prop.status === "Handover" ? ["trust"] : related[prop.type])
              .filter(allowed)
              .map((k) => (
                <button key={k} onClick={() => go(k, "All", at)}>
                  {modules.find((m) => m.id === k)!.name}
                  <ArrowRight />
                </button>
              ))}
          </div>
          {deck(
            "Property records",
            items.filter((r) => r.place === at).map((r) => row(r)),
          )}
        </>
      )}
    </>
  ) : (
    <>
      {tabs(
        ["All", "Owner", "Business", "Fresh", "Stale", "Handover"],
        filter,
        pick,
      )}
      <div className="places">
        {units
          .filter(
            (p) =>
              (filter === "All" || [p.status, p.source].includes(filter)) &&
              searchMatches(p.name, p.address, p.owner, p.type),
          )
          .map(placeTile)}
      </div>

      {!units.some(
        (p) =>
          (filter === "All" || [p.status, p.source].includes(filter)) &&
          searchMatches(p.name, p.address, p.owner, p.type),
      ) &&
        empty("No matching properties", "Clear filters", () => go("portfolio"))}
    </>
  );
  const body = (
    <>
      {page === "finance" && !prop && (
        <div className="stats">
          {summary(
            "Available · NGN",
            released,
            Wallet,
            () => pick("Earnings"),
            true,
          )}
          {summary("Pending · NGN", pendingCash, Clock3, () => pick("Payouts"))}
          {summary("Due · NGN", cash(7500000), Files, () => pick("Fees"))}
          {summary("Due · USD", "US$240", Wallet, () => pick("Fees"))}
        </div>
      )}
      {page === "work" && !prop && (
        <div className="strip">
          <button onClick={() => setPanel("calendar")}>
            <CalendarDays />
            Schedule
          </button>
          <button onClick={() => toggleOffline(!offline)}>
            {offline ? <Cloud /> : <WifiOff />}
            {offline ? "Reconnect" : "Work offline"}
          </button>
          <button onClick={() => pick("Saved")}>
            <Bookmark />
            Saved visits
          </button>
        </div>
      )}
      {page === "reports" && trend}
      {page === "team" && !newUser && (
        <section>
          <h2>Assigned workload</h2>
          {["Ada", "Kemi", "Tomi"].map((person) => (
            <button
              key={person}
              className="bar"
              onClick={() => {
                go("work");
                search(person);
              }}
            >
              {person}
              <b>{tasks.filter((t) => t.person === person).length} visits</b>
              <ChevronRight />
            </button>
          ))}
        </section>
      )}
      {page === "practice" && (
        <section className="identity">
          <i>{avatar(user)}</i>
          <div className="grow">
            <h2>{user}</h2>
            <small>Residential management · Lagos</small>
          </div>
          {profile && (
            <button onClick={() => detail(profile)}>
              View profile
              <ChevronRight />
            </button>
          )}
        </section>
      )}
      {page === "settings" && (
        <section className="identity">
          <i>{avatar(user)}</i>
          <div className="grow">
            <h2>{user}</h2>
            <small>Ownesto ID · {data.accountIds[role]}</small>
          </div>
          <button onClick={() => theme(!dark)}>
            {dark ? <Sun /> : <Moon />}Appearance
          </button>
          <button onClick={() => sign(false)}>
            <LogOut />
            Sign out
          </button>
        </section>
      )}
      {prop && (
        <button className="link" onClick={() => open(prop)}>
          <ArrowLeft />
          {prop.name}
        </button>
      )}
      {tabs(
        [
          ...new Set([
            "All",
            ...categories,
            ...(!["All", ...categories].includes(filter) ? [filter] : []),
          ]),
        ],
        filter,
        pick,
      )}
      <section>
        <div className="between">
          <h2>{filter === "All" ? current.name : filter}</h2>
          <small>
            {results.length} {results.length === 1 ? "record" : "records"}
          </small>
        </div>
        {results.map((r) => row(r))}
        {!results.length &&
          empty(
            "No records in this view",
            "View all " + current.name.toLowerCase(),
            () => go(page),
          )}
      </section>
    </>
  );
  const searchBox = (
    <label className="find">
      <Search />
      <input
        autoComplete="off"
        aria-label="Search"
        value={query}
        onChange={(e) => search(e.target.value)}
        placeholder={
          panel === "search"
            ? "Find a property, visit or page"
            : "Search " + current.name.toLowerCase()
        }
      />
    </label>
  );
  const [dirty, edit] = useState(false),
    [confirm, ask] = useState(false);
  const exit = () => {
    if (dirty && !window.confirm("Discard your changes?")) return;
    edit(false);
    ask(false);
    dismiss();
  };
  function update(r: Item) {
    save((old) => [r, ...old.filter((x) => x.id !== r.id)]);
  }
  function finish(
    r: Item,
    action: { label: string; to: string },
    notes: string,
    responses: Record<string, string>,
  ) {
    const status = offline ? "Saved offline" : action.to;
    update({
      ...r,
      status,
      category: action.label === "Request payout" ? "Payouts" : r.category,
      title:
        action.label === "Request payout"
          ? "Transfer request · " + r.id
          : r.title,
      notes: notes || r.notes,
      responses: { ...r.responses, ...responses },
      history: [action.label, ...(r.history ?? [])],
      flow: offline
        ? [{ label: "Sync visit", to: action.to }, ...r.flow.slice(1)]
        : action.to === "Declined"
          ? []
          : action.to === "Rework requested"
            ? [{ label: "Submit visit", to: "In review" }, ...r.flow]
            : r.flow.slice(1),
    });
    edit(false);
    ask(false);
    setPanel("record");
    tell("Preview · " + status);
  }
  const detailView = (r: Item) => {
    const action = step(r),
      p = properties[r.place],
      inspection = r.module === "work";
    const locked =
      p?.status === "Stale" ||
      (p?.status === "Handover" &&
        !["trust", "inbox", "work"].includes(r.module));
    const denied =
      field &&
      !!action &&
      /approve|revoke|transfer|sign|grant/i.test(action.label);
    return (
      <>
        <div className="between">
          <small>
            {r.id} · {r.category}
          </small>
          <Status text={r.status} />
        </div>
        <h2 className="display">{r.title}</h2>
        {p && (
          <button className="row" onClick={() => open(p)}>
            <i>
              <MapPin />
            </i>
            <span className="grow">
              <b>{p.name}</b>
              <small>{p.address}</small>
            </span>
            <ChevronRight />
          </button>
        )}
        <dl>
          <dt>{inspection ? "Visit · Lagos" : "Details"}</dt>
          <dd>{r.detail}</dd>
          <dt>Assigned to</dt>
          <dd>{r.person}</dd>
          {p && (
            <>
              <dt>Authority</dt>
              <dd>
                {p.source} · {p.status}
              </dd>
            </>
          )}
        </dl>
        {r.notes && r.category !== "Messages" && <p>{r.notes}</p>}
        {r.responses && (
          <dl>
            {Object.entries(r.responses).map(([label, value]) => (
              <div key={label}>
                <dt>{label}</dt>
                <dd>{value}</dd>
              </div>
            ))}
          </dl>
        )}
        {r.category === "Sync" && (
          <section>
            <b>Saved by Ada</b>
            <p>Two boundary photos with location consent.</p>
            <b>On this device</b>
            <p>Three photos and a note on the damaged marker.</p>
          </section>
        )}
        {r.module === "reports" && (
          <section>
            <h3>Report preview</h3>
            <p>
              Prepared by {user} · {day(0)}
            </p>
            <p>{r.checks.join(" · ")}</p>
            <b>
              {
                tasks.filter((t) => t.place === r.place || r.place === -1)
                  .length
              }{" "}
              related visits
            </b>
          </section>
        )}
        {r.category === "Pricing" && (
          <section>
            <h3>Monthly breakdown</h3>
            <div className="bar">
              12 homes × ₦50,000<b>{cash(60000000)}</b>
            </div>
            <small>Extras and taxes excluded</small>
          </section>
        )}
        {r.category === "Quotes" && (
          <section>
            <h3>Compare quotes</h3>
            <div className="bar">
              Coastline · 12 months cover<b>₦185,000</b>
            </div>
            <div className="bar">
              Dawn · 18 months cover<b>₦214,000</b>
            </div>
          </section>
        )}
        {r.category === "Messages" && (
          <section>
            <h3>Conversation</h3>
            <p>
              {p?.owner || r.person} · Can we confirm a convenient time for the
              visit?
            </p>
            {r.notes && <p>You · {r.notes}</p>}
          </section>
        )}
        <h3>{inspection ? "Visit checklist" : "Review points"}</h3>
        {r.checks.map((text) => (
          <div key={text} className="line">
            <CheckCircle2 />
            {text}
          </div>
        ))}
        {!!r.history?.length && (
          <>
            <h3>Timeline</h3>
            {r.history.map((s, i) => (
              <div key={i} className="line">
                <Clock3 />
                {s}
              </div>
            ))}
          </>
        )}
        {inspection && (
          <button
            className="link"
            onClick={() => {
              update({ ...r, saved: !r.saved });
              tell(
                r.saved
                  ? "Removed from saved visits"
                  : "Visit saved on this device for this preview",
              );
            }}
          >
            <Bookmark />
            {r.saved ? "Remove saved visit" : "Save for offline"}
          </button>
        )}
        {locked ? (
          <p className="warning">
            Open the property to check your authority before acting.
          </p>
        ) : denied ? (
          <p className="warning">Requires supervisor access.</p>
        ) : offline &&
          (!inspection || !r.saved || action?.label === "Sync visit") ? (
          <p className="warning">
            Reconnect to continue or open a saved visit.
          </p>
        ) : (
          action && (
            <button
              className="primary stretch"
              onClick={() => setPanel("action")}
            >
              {action.label}
              <ArrowRight />
            </button>
          )
        )}
        {[
          "Offered",
          "Invited",
          "Pending",
          "Under review",
          "In review",
        ].includes(r.status) &&
          !field &&
          !locked &&
          !offline && (
            <button className="link" onClick={() => setPanel("decline")}>
              {inspection ? "Request rework" : "Decline"}
            </button>
          )}
      </>
    );
  };
  const input = (name: string, values?: string[], required = true) => (
    <label key={name}>
      {name}
      {values ? (
        <select name={name} required={required}>
          {values.map((v) => (
            <option key={v}>{v}</option>
          ))}
        </select>
      ) : (
        <input
          name={name}
          required={required}
          maxLength={130}
          placeholder="Sample details"
          autoComplete="off"
        />
      )}
    </label>
  );
  function form(r: Item | undefined) {
    const key = r?.module || focus;
    const action =
      panel === "decline"
        ? {
            label: key === "work" ? "Request rework" : "Decline",
            to: key === "work" ? "Rework requested" : "Declined",
          }
        : r
          ? step(r)
          : { label: flows[key], to: "Draft" };
    const start = !r;
    const options = choices[action.label] ?? {};
    const template = drafts[key];
    const scoped = !["team", "practice"].includes(key);
    const categories = ["work", "reports"].includes(key)
      ? Array.from(
          new Set(
            data.records.filter((x) => x.module === key).map((x) => x.category),
          ),
        )
      : [];
    const needsEvidence =
      /inspection|incident|evidence|photo|verification/i.test(
        action.label + " " + r?.category,
      );
    return (
      <form
        onChange={() => edit(true)}
        onSubmit={(e) => {
          e.preventDefault();
          const f = new FormData(e.currentTarget);
          if (!confirm) {
            ask(true);
            return;
          }
          const notes = String(f.get("notes") || "");
          const responses = Object.fromEntries(
            Array.from(f.entries())
              .filter(
                ([k]) =>
                  ![
                    "notes",
                    "Title",
                    "Category",
                    "Assignee",
                    "time",
                    "Property",
                  ].includes(k),
              )
              .map(([k, v]) => [k, String(v)]),
          );
          if (r) {
            finish(r, action, notes, responses);
            return;
          }
          const category = String(f.get("Category") || template[0]);
          const source = data.records.find(
            (x) => x.module === key && x.category === category,
          );
          const delta = options.Day?.indexOf(String(f.get("Day"))) ?? 0;
          const record: Item = {
            id: "PM-" + (2101 + pool.length),
            title: String(f.get("Title")),
            category,
            responses,
            module: key,
            status: key === "work" ? "Scheduled" : "Draft",
            place: units.find((u) => u.name === f.get("Property"))?.index ?? -1,
            person: String(f.get("Assignee") || user.split(" ")[0]),
            detail:
              key === "work"
                ? (delta > 0 ? "+" + delta + " " : "") + String(f.get("time"))
                : category,
            notes,
            flow: Array.from({ length: (template.length - 1) / 2 }, (_, i) => ({
              label: template[2 * i + 1],
              to: template[2 * i + 2],
            })),
            checks: source?.checks ?? ["Confirm scope", "Check details"],
          };
          update(record);
          go(key);
          detail(record);
          edit(false);
          ask(false);
        }}
      >
        <h2>{r?.title || action.label}</h2>
        <p className="muted">{r?.detail || "Use sample information only."}</p>
        <div className="fields" hidden={confirm}>
          {start && (
            <>
              {input("Title")}
              {scoped &&
                units.length > 0 &&
                input(
                  "Property",
                  units.filter((u) => u.status === "Fresh").map((u) => u.name),
                )}
              {categories.length > 0 && input("Category", categories)}
            </>
          )}
          {key === "work" && start && (
            <>
              {!field && input("Assignee", ["Ada", "Kemi", "Tomi"])}
              <label>
                Time in Lagos
                <input type="time" name="time" required defaultValue="09:30" />
              </label>
            </>
          )}
          {Object.entries(options).map(([key, values]) => input(key, values))}
          {r &&
            r.checks.map((text) => (
              <label key={text} className="box">
                <input
                  type="checkbox"
                  name={text}
                  value="Checked"
                  required={
                    r.module === "work" && action.label.startsWith("Submit")
                  }
                />
                {text}
              </label>
            ))}
          {needsEvidence && (
            <label className="box">
              <Camera />
              <input type="checkbox" name="Evidence" value="Sample photo" />
              Include sample evidence
            </label>
          )}
          <label>
            {panel === "decline" ? "Reason" : "Notes"}
            <textarea
              name="notes"
              placeholder="Add a note for the team"
              required={panel === "decline" || r?.category === "Messages"}
              maxLength={420}
            />
          </label>
        </div>
        {confirm && (
          <>
            <p className="warning">
              Review this sample action. No record, message or payment will
              leave the preview.
            </p>
            <Review />
            <button className="link" type="button" onClick={() => ask(false)}>
              Back to edit
            </button>
          </>
        )}
        <button type="submit" className="primary stretch">
          {confirm ? action.label : "Review details"}
          <ArrowRight />
        </button>
      </form>
    );
  }

  if (!signed) return <Login enter={switchRole} />;
  const controls: Record<string, string> = {
    search: "Search",
    more: "All sections",
    profile: "Switch workspace",
    guide: "Interactive guide",
    layout: "Dashboard preferences",
    calendar: "Visit calendar",
    document: "Property records",
    record: chosen?.category || "Details",
    action: "Preview action",
    create: "New record",
    decline: "Review decision",
    trend: "Activity breakdown",
  };
  return (
    <div
      className={
        "shell " + (collapsed ? "fold " : "") + (compact ? "dense" : "")
      }
    >
      <aside>
        <div className="brand">
          <img
            src={collapsed ? "./mark.png" : "./wordmark.png"}
            alt="Ownesto"
          />
          <small>Property Manager</small>
        </div>
        <nav>{navigation}</nav>
        <button className="person" onClick={() => launch("profile")}>
          <i>{avatar(user)}</i>
          <span className="grow">
            {user}
            <small>{roles[role]}</small>
          </span>
          <ChevronDown />
        </button>
      </aside>
      <div className="canvas">
        <header>
          <button
            className="icon foldBtn"
            aria-label="Toggle navigation"
            onClick={() => fold(!collapsed)}
          >
            <PanelLeft />
          </button>
          <button className="workspace" onClick={() => launch("profile")}>
            <span>{company ? "Cedar Living" : roles[role]}</span>
            <ChevronDown />
          </button>
          <em className="flag">Preview</em>
          <div className="grow" />
          <button
            className="topfind"
            aria-label="Search workspace"
            onClick={() => launch("search")}
          >
            <Search />
            <span>Search workspace</span>
          </button>
          <button
            className="icon help"
            aria-label="Open guide"
            onClick={() => launch("guide")}
          >
            <CircleHelp />
          </button>
          <button
            className="icon night"
            aria-label="Toggle theme"
            onClick={() => theme(!dark)}
          >
            {dark ? <Sun /> : <Moon />}
          </button>
          <button
            className="icon mail"
            aria-label="Notifications"
            onClick={() => go("inbox")}
          >
            <Bell />
            {!!pending.length && <span />}
          </button>
          <button
            aria-label={avatar(user) + " · Account and workspace"}
            className="avatar"
            onClick={() => launch("profile")}
          >
            {avatar(user)}
          </button>
        </header>
        <main>
          {offline && (
            <div className="alert">
              <button onClick={() => toggleOffline(false)}>
                <WifiOff />
                Offline preview · Reconnect
                <ArrowRight />
              </button>
            </div>
          )}
          {guide >= 0 && (
            <section className="lesson">
              <div className="between">
                <b>
                  Guide · {guide + 1} of {lessons.length}
                </b>
                <button aria-label="Pause guide" onClick={() => teach(-1)}>
                  <X />
                </button>
              </div>
              <h2>{lessons[guide][1]}</h2>
              <p>
                Open {modules.find((m) => m.id === lessons[guide][0])?.name} and
                review the sample records. No submission is needed.
              </p>
              <div className="strip">
                <button
                  onClick={() => {
                    guideStart(guide);
                    requestAnimationFrame(() =>
                      document
                        .querySelector<HTMLElement>(".row,.place")
                        ?.focus(),
                    );
                  }}
                >
                  Show me where
                </button>
                <button
                  onClick={() => {
                    learn([...new Set([...done, guide])]);
                    guide + 1 === lessons.length
                      ? teach(-1)
                      : guideStart(guide + 1);
                  }}
                >
                  Mark reviewed
                  <Check />
                </button>
                <button onClick={() => launch("guide")}>All steps</button>
              </div>
            </section>
          )}
          <div className="title">
            <div>
              <span className="eyebrow">
                {page === "home"
                  ? day(0, { weekday: "long", day: "numeric", month: "long" })
                  : current.group}
              </span>
              <h1>
                {page === "home"
                  ? (newUser ? "Welcome, " : "Today, ") + user.split(" ")[0]
                  : current.name}
              </h1>
              <small>
                {page === "home"
                  ? roles[role] +
                    " · Lagos · Updated " +
                    new Date(updated).toLocaleTimeString("en-GB", {
                      hour: "2-digit",
                      minute: "2-digit",
                      timeZone: "Africa/Lagos",
                    })
                  : current.sub}
              </small>
            </div>
            {page === "home" ? (
              <div className="tools">
                <button
                  className="icon"
                  aria-label="Refresh sample overview"
                  onClick={() => {
                    refresh(Date.now());
                    tell("Sample overview refreshed");
                  }}
                >
                  <RefreshCw />
                </button>
                <button
                  className="border"
                  onClick={() => launch("layout")}
                  aria-label="Customise dashboard"
                >
                  <SlidersHorizontal />
                  <span>Customise</span>
                </button>
                <button
                  className="primary"
                  disabled={!newUser && offline}
                  onClick={() => (newUser ? launch("guide") : create("work"))}
                >
                  {newUser ? <CircleHelp /> : <Plus />}
                  {newUser ? "Guide" : "New task"}
                </button>
              </div>
            ) : (
              (!prop || page !== "portfolio") && (
                <div className="tools">
                  {actions && (!field || page === "work") && (
                    <button
                      className="primary"
                      disabled={offline}
                      onClick={() => create()}
                    >
                      <Plus />
                      {actions}
                    </button>
                  )}
                </div>
              )
            )}
          </div>
          {page !== "home" && !(prop && page === "portfolio") && searchBox}
          {page === "home" ? home : page === "portfolio" ? portfolio : body}
          <footer>
            Interactive preview · Sample data only · Changes reset when you
            switch roles or reload
          </footer>
        </main>
      </div>
      <nav className="bottom">
        {accessible.slice(0, 4).map(nav)}
        <button
          aria-current={
            accessible.findIndex((m) => m.id === page) > 3 ? "page" : undefined
          }
          onClick={() => launch("more")}
        >
          <Ellipsis />
          More
        </button>
      </nav>
      {panel && (
        <Dialog key={panel + focus} title={controls[panel]} close={exit}>
          {panel === "search" && (
            <>
              {searchBox}
              {accessible.filter((m) => searchMatches(m.name, m.sub)).map(nav)}
              {units
                .filter((p) => searchMatches(p.name, p.address))
                .map((p) => (
                  <button key={p.name} className="row" onClick={() => open(p)}>
                    <Building2 />
                    {p.name}
                  </button>
                ))}
              {items
                .filter((r) => searchMatches(r.title, r.detail, r.id))
                .map((r) => row(r))}
              {query &&
                !accessible.some((m) => searchMatches(m.name, m.sub)) &&
                !units.some((p) => searchMatches(p.name, p.address)) &&
                !items.some((r) => searchMatches(r.title, r.detail, r.id)) && (
                  <p>No results in this workspace.</p>
                )}
            </>
          )}
          {panel === "more" && (
            <nav>
              {navigation}
              <button onClick={() => launch("guide")}>
                <CircleHelp />
                Interactive guide
              </button>
              <button onClick={() => theme(!dark)}>
                <Moon />
                Toggle appearance
              </button>
            </nav>
          )}
          {panel === "guide" && guideMenu}
          {panel === "profile" && (
            <>
              <h2>{user}</h2>
              <p>Sample workspace · Switching roles resets preview changes.</p>
              {roles.map((name, i) => (
                <button
                  className="row"
                  key={name}
                  onClick={() => switchRole(i)}
                >
                  <i>{avatar(names[i])}</i>
                  <span className="grow">
                    {name}
                    <small>{names[i]}</small>
                  </span>
                  {i === role && <Check />}
                </button>
              ))}
              <button className="row" onClick={() => launch("guide")}>
                <CircleHelp />
                Interactive guide
              </button>
              <button className="row" onClick={() => theme(!dark)}>
                <Moon />
                Toggle appearance
              </button>
              <button className="row" onClick={() => switchRole(role)}>
                <Undo2 />
                Reset preview
              </button>
              <button
                className="row"
                onClick={() => {
                  dismiss();
                  sign(false);
                }}
              >
                <LogOut />
                Sign out
              </button>
            </>
          )}
          {panel === "layout" && (
            <>
              <h2>Arrange your day</h2>
              <label className="box">
                <input
                  type="checkbox"
                  checked={compact}
                  onChange={() => shrink(!compact)}
                />
                Compact display
              </label>
              {Object.keys(panels)
                .filter((k) => panels[k])
                .map((k) => {
                  const i = widgets.indexOf(k);
                  return (
                    <div className="bar" key={k}>
                      <label className="box">
                        <input
                          type="checkbox"
                          checked={i !== -1}
                          onChange={() =>
                            show(
                              i !== -1
                                ? widgets.filter((x) => x !== k)
                                : [...widgets, k],
                            )
                          }
                        />
                        {k}
                      </label>
                      <button
                        aria-label={"Move " + k + " first"}
                        disabled={i <= 0}
                        onClick={() =>
                          show([k, ...widgets.filter((x) => x !== k)])
                        }
                      >
                        Move first
                      </button>
                    </div>
                  );
                })}
              <p>
                Current order · {widgets.filter((k) => panels[k]).join(" → ")}
              </p>
              <button
                className="link"
                onClick={() => {
                  shrink(false);
                  show(Object.keys(panels));
                }}
              >
                Restore defaults
              </button>
              <button className="primary stretch" onClick={dismiss}>
                Done
              </button>
            </>
          )}
          {panel === "calendar" && scheduleBlock}
          {panel === "document" && prop && (
            <>
              <FileText />
              <h2>{focus}</h2>
              <p>
                {prop.name} · {prop.address}
              </p>
              <p>
                {prop.scope} · {prop.owner}
              </p>
              <h3>Sample terms</h3>
              <p>
                Conduct monthly site inspections, keep the access register
                current and send the principal a written summary. Spending
                requires separate approval.
              </p>
            </>
          )}
          {panel === "trend" && (
            <>
              <h2>{period === 7 ? day(+focus - 6) : "Week " + (+focus + 1)}</h2>
              <p>
                {
                  (period === 7 ? [2, 5, 4, 3, 7, 2, 1] : [28, 21, 32, 24])[
                    +focus
                  ]
                }{" "}
                completed visits in the sample history.
              </p>
              <button className="link" onClick={() => go("reports")}>
                Open reports
                <ArrowRight />
              </button>
            </>
          )}
          {panel === "record" && chosen && detailView(chosen)}
          {["action", "decline", "create"].includes(panel) &&
            form(panel === "create" ? undefined : chosen)}
        </Dialog>
      )}
      {note && (
        <div className="toast" role="status">
          {note}
        </div>
      )}
    </div>
  );
}
function Review() {
  const el = useRef<HTMLDListElement>(null);
  const [lines, set] = useState<[string, string][]>([]);
  useEffect(() => {
    set(
      Array.from(new FormData(el.current!.closest("form")!).entries())
        .map(([k, v]) => [k, String(v)] as [string, string])
        .filter(([, v]) => v.length > 0),
    );
  }, []);

  return (
    <dl ref={el}>
      {lines.map(([k, v]) => (
        <div key={k}>
          <dt>{k}</dt>
          <dd>{v}</dd>
        </div>
      ))}
    </dl>
  );
}
function Login({ enter }: { enter: (role: number) => void }) {
  const [mode, pick] = useState("Sign in"),
    [code, send] = useState(false),
    [role, choose] = useState(0);
  return (
    <div className="login">
      <div className="heroBrand">
        <img src="./wordmark.png" alt="Ownesto" />
        <h1>Property Manager</h1>
        <Facade id={0} />
      </div>
      <section>
        <span className="eyebrow">Preview · Sample credentials only</span>
        <h2 className="display">{code ? "Check your messages" : mode}</h2>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            if (!code) {
              send(true);
              return;
            }
            enter(mode === "Register" && role === 0 ? 4 : role);
          }}
        >
          {!code ? (
            <>
              <label>
                Workspace
                <select value={role} onChange={(e) => choose(+e.target.value)}>
                  {roles.map((r, i) => (
                    <option value={i} key={r}>
                      {r}
                    </option>
                  ))}
                </select>
              </label>
              <label>
                Sample contact
                <input readOnly value="ada@example.test" />
              </label>
              {mode === "Register" && (
                <label className="box">
                  <input required type="checkbox" />
                  Review sample terms
                </label>
              )}
              {mode === "Recovery" && (
                <p>Preview a recovery check for this sample address.</p>
              )}
            </>
          ) : (
            <>
              <p>No message was sent. Use preview code 123456.</p>
              <label>
                Six-digit code
                <input
                  required
                  inputMode="numeric"
                  pattern="123456"
                  title="Enter 123456 for the preview"
                  maxLength={6}
                />
              </label>
            </>
          )}
          <button type="submit" className="primary stretch">
            {code ? "Verify code" : "Show sample code"}
            <ArrowRight />
          </button>
        </form>
        {code ? (
          <button className="link" onClick={() => send(false)}>
            Change details
          </button>
        ) : (
          ["Sign in", "Register", "Recovery"]
            .filter((k) => k !== mode)
            .map((k) => (
              <button className="link" key={k} onClick={() => pick(k)}>
                {k}
              </button>
            ))
        )}
      </section>
    </div>
  );
}
createRoot(document.getElementById("root")!).render(<App />);
